package claude

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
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
}

func setPushTimes(t *testing.T, hook, push, secret time.Duration) {
	t.Helper()
	h, p, s := hookBudget, pushBudget, secretBudget
	t.Cleanup(func() { hookBudget, pushBudget, secretBudget = h, p, s })
	hookBudget, pushBudget, secretBudget = hook, push, secret
}

func TestASlowBranchCheckDoesNotSpendTheTimeToReadSecrets(t *testing.T) {
	for _, cmd := range []string{"git push origin feat/x feat/y", "git push origin feat/x && git push origin feat/y"} {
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
			if out := bashAs(t, repo, "s1", cmd); refusedCall(out) || !strings.Contains(out, "feat(auth): c") {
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
	setPushTimes(t, 3*time.Second, time.Minute, 2*time.Second)
	slowScan(t, "5", false)
	out, got := pushRules(t, repo, dir, "git push origin feat/x")
	if !strings.Contains(got, "refused commit-secrets") || !strings.Contains(out, "creds.txt:1") || strings.Contains(out, secretValue) {
		t.Errorf("logged %q\n%s", got, out)
	}
}
