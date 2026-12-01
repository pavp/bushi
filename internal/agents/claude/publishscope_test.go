package claude

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestGhPrMergeIsCheckedLikePublishing(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat(auth): add tokens\n\nRisk: item 2 (auth)")
	short := shortHead(t, repo)
	for _, cmd := range []string{"gh pr merge --merge", "gh pr merge feat/x --squash --delete-branch", "gh -R o/r pr merge -m", "cd internal && gh pr merge --rebase"} {
		if got := runPreToolUseBash(t, repo, cmd, ""); !strings.Contains(got, "1 high-risk work-unit commit") || !strings.Contains(got, short) {
			t.Errorf("%s with an unverified high-risk commit: %q", cmd, got)
		}
	}
	for _, cmd := range []string{"gh pr merge 206 --merge", "gh pr merge https://github.com/o/r/pull/206", "gh pr merge feat/missing"} {
		if got := runPreToolUseBash(t, repo, cmd, ""); !strings.Contains(got, "check out the pull request's branch") {
			t.Errorf("%s names a pull request the hook cannot resolve: %q", cmd, got)
		}
	}
	gitIn(t, repo, "switch", "-q", "main")
	if got := runPreToolUseBash(t, repo, "gh pr merge feat/x --merge", ""); !strings.Contains(got, short) {
		t.Errorf("merging another local branch is not checked on that branch: %q", got)
	}
	if got := runPreToolUseBash(t, repo, "gh pr merge --merge", ""); got != "" {
		t.Errorf("merging from main with nothing unverified: %q", got)
	}
	gitIn(t, repo, "switch", "-q", "feat/x")
	verifierReported(t, repo, "agent_1", "S1: met\n\nVerdict: pass")
	for _, cmd := range []string{"gh pr merge --merge", "gh pr view", "gh pr merge --help"} {
		if got := runPreToolUseBash(t, repo, cmd, ""); got != "" {
			t.Errorf("%s after a passing verdict: %q", cmd, got)
		}
	}
}

func TestDeletingABranchNotMergedIntoTheDefaultBranchIsDenied(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/old")
	commitFile(t, repo, "a.go", "package x\n", "feat: a\n\nRisk: none")
	gitIn(t, repo, "switch", "-q", "-c", "feat/x", "main")
	deletes := []string{"git push origin --delete feat/old", "git push -d origin feat/old", "git push origin :feat/old", "git push origin :refs/heads/feat/old", "git push origin --delete feat/missing"}
	for _, cmd := range deletes {
		if got := runPreToolUseBash(t, repo, cmd, ""); !strings.Contains(got, "is not merged into main") {
			t.Errorf("%s: %q", cmd, got)
		}
	}
	gitIn(t, repo, "switch", "-q", "main")
	gitIn(t, repo, "merge", "-q", "--no-edit", "feat/old")
	gitIn(t, repo, "switch", "-q", "feat/x")
	for _, cmd := range deletes[:4] {
		if got := runPreToolUseBash(t, repo, cmd, ""); got != "" {
			t.Errorf("%s after the merge: %q", cmd, got)
		}
	}
}

func TestForcePushingTheDefaultBranchIsDenied(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	for _, cmd := range []string{"git push -f origin feat/x:main", "git push --force origin refs/heads/main", "git push origin +feat/x:main", "git push --force-with-lease origin HEAD:main"} {
		if got := runPreToolUseBash(t, repo, cmd, ""); !strings.Contains(got, "force-pushes the default branch main") {
			t.Errorf("%s: %q", cmd, got)
		}
	}
	for _, cmd := range []string{"git push -f origin feat/x", "git push --force-with-lease", "git push origin feat/x:main"} {
		if got := runPreToolUseBash(t, repo, cmd, ""); got != "" {
			t.Errorf("%s: %q", cmd, got)
		}
	}
	gitIn(t, repo, "switch", "-q", "main")
	for _, cmd := range []string{"git push -f", "git push --force origin", "git push origin +main", "git push -f origin HEAD"} {
		if got := runPreToolUseBash(t, repo, cmd, ""); !strings.Contains(got, "force-pushes the default branch main") {
			t.Errorf("on main, %s: %q", cmd, got)
		}
	}
}

func TestDeletingTheDefaultBranchIsDenied(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	for _, cmd := range []string{"git push origin --delete main", "git push origin :main", "git push -d origin refs/heads/main"} {
		if got := runPreToolUseBash(t, repo, cmd, ""); !strings.Contains(got, "deletes the default branch main") {
			t.Errorf("%s deletes the default branch: %q", cmd, got)
		}
	}
	for _, cmd := range []string{"git push --mirror origin", "git push --prune origin"} {
		if got := runPreToolUseBash(t, repo, cmd, ""); !strings.Contains(got, "can delete or overwrite any remote branch") {
			t.Errorf("%s: %q", cmd, got)
		}
	}
}

func TestPublishGuardsSeeWrappedForms(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	for _, cmd := range []string{"git push origin main --force", "git push -fu origin main", "git push --force-with-lease=main:abc origin main", "command git push -f origin main", "bash -c 'git push -f origin main'", `env A=1 git push --force origin "HEAD:refs/heads/main"`} {
		if got := runPreToolUseBash(t, repo, cmd, ""); !strings.Contains(got, "force-pushes the default branch main") {
			t.Errorf("%s: %q", cmd, got)
		}
	}
	gitIn(t, repo, "switch", "-q", "main")
	if got := runPreToolUseBash(t, repo, "git push -f origin @", ""); !strings.Contains(got, "force-pushes the default branch main") {
		t.Errorf("on main, git push -f origin @: %q", got)
	}
	if err := os.MkdirAll(filepath.Join(repo, ".bushi", "tasks"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{"bash -c 'git clean -xfd'", "git clean -f -x", "git clean -fdx -e node_modules", "git clean -fdx -enode_modules"} {
		if got := runPreToolUseBash(t, repo, cmd, ""); !strings.Contains(got, "would delete .bushi/") {
			t.Errorf("%s: %q", cmd, got)
		}
	}
	for _, cmd := range []string{"git clean -fdx -e.bushi", "git clean -fdxe .bushi"} {
		if got := runPreToolUseBash(t, repo, cmd, ""); got != "" {
			t.Errorf("%s keeps .bushi/: %q", cmd, got)
		}
	}
}

func TestOrdinaryPublishCommandsStayAllowed(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	for _, cmd := range []string{"git push", "git push -u origin feat/x", "git push -f origin feat/x", "git clean -fd", "gh pr merge --squash -d", "gh pr merge --auto --merge", `gh pr merge -b "body text" -t subj`, "gh pr merge --help"} {
		if got := runPreToolUseBash(t, repo, cmd, ""); got != "" {
			t.Errorf("%s: %q", cmd, got)
		}
	}
}

func TestGitCleanOfIgnoredFilesIsDeniedWhileBushiHoldsTaskDocuments(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	for _, cmd := range []string{"git clean -fdx", "git clean -xf", "git clean -f -X", "git -C . clean -fdX"} {
		if got := runPreToolUseBash(t, repo, cmd, ""); got != "" {
			t.Errorf("%s without .bushi/: %q", cmd, got)
		}
	}
	if err := os.MkdirAll(filepath.Join(repo, ".bushi", "tasks"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{"git clean -fdx", "git clean -xf", "git clean -f -X", "git -C . clean -fdX"} {
		if got := runPreToolUseBash(t, repo, cmd, ""); !strings.Contains(got, "would delete .bushi/") {
			t.Errorf("%s with .bushi/: %q", cmd, got)
		}
	}
	for _, cmd := range []string{"git clean -fd", "git clean -ndx", "git clean --dry-run -x", "git clean -fdx -e .bushi", "git clean -fdx --exclude=.bushi/"} {
		if got := runPreToolUseBash(t, repo, cmd, ""); got != "" {
			t.Errorf("%s with .bushi/: %q", cmd, got)
		}
	}
}

func TestGhPrMergeWithANumberIsCheckedOnThePullRequestHead(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat(auth): add tokens\n\nRisk: item 2 (auth)")
	short := shortHead(t, repo)
	full, err := exec.Command("git", "-C", repo, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	saved := prHead
	t.Cleanup(func() { prHead = saved })
	var asked []string
	prHead = func(dir, target, repoFlag string) (string, error) {
		asked = append(asked, target+" "+repoFlag)
		return strings.TrimSpace(string(full)), nil
	}
	if got := runPreToolUseBash(t, repo, "gh pr merge 206 --merge -R o/r", ""); !strings.Contains(got, "1 high-risk work-unit commit") || !strings.Contains(got, short) {
		t.Errorf("a number resolving to an unverified head: %q", got)
	}
	if len(asked) != 1 || asked[0] != "206 o/r" {
		t.Errorf("asked gh for %q, want the number with its -R repository", asked)
	}
	verifierReported(t, repo, "agent_1", "S1: met\n\nVerdict: pass")
	if got := runPreToolUseBash(t, repo, "gh pr merge https://github.com/o/r/pull/206 --merge", ""); got != "" {
		t.Errorf("a pull request whose head was verified: %q", got)
	}
	for name, fake := range map[string]func(string, string, string) (string, error){
		"gh fails":         func(string, string, string) (string, error) { return "", errors.New("offline") },
		"head not fetched": func(string, string, string) (string, error) { return strings.Repeat("a", 40), nil },
	} {
		prHead = fake
		if got := runPreToolUseBash(t, repo, "gh pr merge 206 --merge", ""); !strings.Contains(got, "check out the pull request's branch") {
			t.Errorf("%s: %q", name, got)
		}
	}
}
