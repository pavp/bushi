package claude

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pavp/bushi/internal/taskdoc"
)

// slowScan makes the branch check of a push slow: git takes delay to answer rev-list, only the first time when once.
func slowScan(t *testing.T, delay string, once bool) {
	t.Helper()
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	wait := "sleep " + delay
	if once {
		wait = "mkdir '" + filepath.Join(dir, "slept") + "' 2>/dev/null && " + wait
	}
	script := "#!/bin/sh\ncase \" $* \" in *\" rev-list \"*) " + wait + ";; esac\nexec '" + real + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	// macOS can take seconds to check a new executable the first time it runs.
	if err := exec.Command("git", "--version").Run(); err != nil {
		t.Fatal(err)
	}
}

func setPushTimes(t *testing.T, hook, push, secret time.Duration) {
	t.Helper()
	h, p, s := hookBudget, pushBudget, secretBudget
	t.Cleanup(func() { hookBudget, pushBudget, secretBudget = h, p, s })
	hookBudget, pushBudget, secretBudget = hook, push, secret
}

func TestASlowBranchCheckDoesNotSpendTheTimeToReadSecrets(t *testing.T) {
	for _, cmd := range []string{"git push origin feat/x feat/y", "git push origin feat/x && git push origin feat/y", "git push origin feat/y && git push origin SHA:refs/heads/feat/z"} {
		t.Run(cmd, func(t *testing.T) {
			withBushiConfig(t)
			withDefaultLevels(t)
			repo := staleHeadRepo(t)
			commitFile(t, repo, "auth/b.go", "package auth\n", "feat(auth): b")
			gitIn(t, repo, "switch", "-q", "-c", "feat/y")
			commitFile(t, repo, "auth/c.go", "package auth\n", "feat(auth): c")
			originAnswers(t, "main", nil)
			setPushTimes(t, time.Minute, time.Minute, 2*time.Second)
			slowScan(t, "2.2", true)
			if out := bashAs(t, repo, "s1", strings.ReplaceAll(cmd, "SHA", shortRef(t, repo, "feat/x"))); refusedCall(out) || !strings.Contains(out, "feat(auth): c") {
				t.Errorf("%s; want a notice", out)
			}
		})
	}
}

func TestAPushNamesItsSecretWhenTheBranchCheckRunsOutOfTime(t *testing.T) {
	repo, dir := secretRepo(t)
	originAnswers(t, "main", nil)
	gitIn(t, repo, "add", "creds.txt")
	gitIn(t, repo, "commit", "-qm", "feat: creds")
	setPushTimes(t, 5*time.Second, time.Minute, 4*time.Second)
	slowScan(t, "8", false)
	out, got := pushRules(t, repo, dir, "git push origin feat/x")
	if !strings.Contains(got, "refused commit-secrets") || !strings.Contains(out, "creds.txt:1") || strings.Contains(out, secretValue) {
		t.Errorf("logged %q\n%s", got, out)
	}
}

func TestSeveralPushesInOneCommandReadTheirCommitsOnce(t *testing.T) {
	withBushiConfig(t)
	withDefaultLevels(t)
	repo := staleHeadRepo(t)
	commitFile(t, repo, "auth/b.go", "package auth\n", "feat(auth): b")
	gitIn(t, repo, "switch", "-q", "-c", "feat/y")
	commitFile(t, repo, "auth/c.go", "package auth\n", "feat(auth): c")
	saved, budget := taskdoc.RemoteDefaultBranch, secretBudget
	t.Cleanup(func() { taskdoc.RemoteDefaultBranch, secretBudget = saved, budget })
	taskdoc.RemoteDefaultBranch = func(string, time.Duration) (string, error) {
		secretBudget = 0 // the second push would find no time left to read
		return "main", nil
	}
	for _, cmd := range []string{"git push origin feat/x && git push origin feat/y", "git push origin feat/x && git push"} {
		secretBudget = budget
		if out := bashAs(t, repo, "s1", cmd); secretBudget != 0 || refusedCall(out) || !strings.Contains(out, "feat(auth): c") {
			t.Errorf("%s: %s; want a notice", cmd, out)
		}
	}
	secretBudget = budget
	originAnswers(t, "main", nil)
	gitIn(t, repo, "switch", "-q", "--detach")
	commitFile(t, repo, "creds.txt", secretValue+"\n", "feat: creds")
	if out := bashAs(t, repo, "s1", "git push origin feat/x && git push origin "+shortHead(t, repo)+":refs/heads/feat/z"); !refusedCall(out) || !strings.Contains(out, "creds.txt:1") {
		t.Errorf("a secret no branch holds: %s; want a refusal", out)
	}
}

func TestAPushOfTooManyBranchesReadsTheOnesItDoesNotNameToo(t *testing.T) {
	repo, dir := secretRepo(t)
	originAnswers(t, "main", nil)
	gitIn(t, repo, "add", "creds.txt")
	gitIn(t, repo, "commit", "-qm", "feat: creds")
	push := "git push origin"
	for i := range maxPushedRefs + 1 {
		name := fmt.Sprintf("x%d", i)
		gitIn(t, repo, "branch", name, "main")
		push += " " + name
	}
	if out, got := pushRules(t, repo, dir, push); !strings.Contains(got, "refused commit-secrets") || !strings.Contains(out, "creds.txt:1") {
		t.Errorf("logged %q\n%s", got, out)
	}
}

func TestAPushTheHookStillStartsHasTimeToReadItsCommits(t *testing.T) {
	setPushTimes(t, recheckTime, pushBudget, secretBudget)
	defer memoGit()()
	if left := gitMemo.readingLeft(secretBudget); left <= recheckTime/2 {
		t.Errorf("%v to read with %v of the hook left", left, recheckTime)
	}
}
