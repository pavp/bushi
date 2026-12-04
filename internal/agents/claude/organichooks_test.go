package claude

import (
	"path/filepath"
	"strings"
	"testing"
)

func commitHook(t *testing.T, cwd string) string {
	t.Helper()
	return runSizeHook(t, map[string]any{"session_id": "s1", "cwd": cwd, "tool_name": "Bash", "tool_input": map[string]any{"command": "git commit -m x"}})
}

func verifierNote(context string) string {
	for _, line := range strings.Split(context, "\n") {
		if strings.Contains(line, "bushi-verifier") {
			return line
		}
	}
	return ""
}

func TestACommitNamingItemOneOrTwoSaysTheVerifierIsDueAtTheSliceClose(t *testing.T) {
	for _, c := range []struct{ name, subject, item string }{
		{"internal/auth/token.go", "feat(auth): add tokens", "item 2"},
		{"a.go", "feat: drop the column\n\nRisk: item 1 (drops stored data)", "item 1"},
	} {
		withBushiConfig(t)
		repo := repoOnBranch(t, "feat/x")
		base := shortHead(t, repo)
		commitFile(t, repo, c.name, "package x\n", c.subject)
		head := shortHead(t, repo)
		got := verifierNote(commitHook(t, repo))
		if !strings.Contains(got, head+" names "+c.item) || !strings.Contains(got, "a bushi-verifier is due at this slice's close") ||
			!strings.Contains(got, "baseline "+base) || !strings.Contains(got, "HEAD "+head) {
			t.Errorf("%s: note = %q", c.name, got)
		}
		if strings.Contains(got, "git ") || strings.Contains(got, "remove") || strings.Contains(got, "clean") {
			t.Errorf("%s: the note names git commands or cleanup: %q", c.name, got)
		}
	}
}

func TestACommitNamingNoItemOneOrTwoSaysNothingAboutTheVerifier(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	commitFile(t, repo, "go.mod", "module x\n", "feat: add the module")
	if got := verifierNote(commitHook(t, repo)); got != "" {
		t.Errorf("an item 5 commit: note = %q", got)
	}
}

func TestAVerifierPromptMayListWorktrees(t *testing.T) {
	repo, _, _ := launchRepo(t, "")
	if got := launchDecision(t, repo, "bushi-verifier", "Verify T4 against 7fa1b32; find the worktree path with git worktree list."); got != "" {
		t.Errorf("git worktree list denied: %s", got)
	}
	if got := launchDecision(t, repo, "bushi-verifier", "Verify T4: run git worktree list, then git worktree add ../wt main."); !strings.Contains(got, "\"git worktree\"") {
		t.Errorf("git worktree add after a list allowed: %q", got)
	}
}

func TestAVerifiedCommitBelowAStartHeadIsCredited(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	commitFile(t, repo, "go.mod", "module x\n", "feat: add the module")
	commitFile(t, repo, "go.sum", "x\n", "feat: add the sums")
	verified := shortHead(t, repo)
	commitFile(t, repo, "package.json", "{}\n", "feat: add the package")
	verifierStartedIn(t, repo, "agent_1")
	verifierStoppedIn(t, repo, "agent_1", "Verified: "+verified+"\nVerdict: pass")
	got := runPreToolUseBash(t, repo, "git push", "")
	if !strings.Contains(got, "1 high-risk work-unit commit since") || !strings.Contains(got, "feat: add the package") || strings.Contains(got, "add the sums") || strings.Contains(got, "credited no commit") {
		t.Errorf("a Verified line naming an ancestor of the start HEAD: %q", got)
	}
}

func TestABranchMadeFromAnotherWorktreesBranchOwesNotItsCommits(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/a")
	commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat(auth): a")
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/b", wt, "feat/a")
	commitFile(t, wt, "b.go", "package x\n", "feat: b")
	if got := stopReason(t, wt); got != "" {
		t.Errorf("feat/b asked to verify feat/a's commit: %q", got)
	}
	if got := stopReason(t, repo); !strings.Contains(got, "feat(auth): a (item 2)") {
		t.Errorf("feat/a lost its own commit: %q", got)
	}
}

func TestABranchKeepsTheCommitsItInheritedOnceNoWorktreeHoldsThem(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/a")
	commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat(auth): a")
	gitIn(t, repo, "switch", "-q", "-c", "feat/b")
	gitIn(t, repo, "branch", "-q", "-D", "feat/a")
	commitFile(t, repo, "b.go", "package x\n", "feat: b")
	if got := stopReason(t, repo); !strings.Contains(got, "feat(auth): a (item 2)") {
		t.Errorf("an inherited commit no worktree holds went unowned: %q", got)
	}
}
