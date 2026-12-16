package claude

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestTheSuggestedBaselineIsWhereTheBranchStartsAfterAVerifiedBranchLandsByMerge(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/a")
	commitFile(t, repo, "internal/auth/a.go", "package x\n", "feat(auth): a")
	verifierRan(t, repo, "v1")
	gitIn(t, repo, "switch", "-q", "main")
	gitIn(t, repo, "merge", "-q", "--no-ff", "-m", "Merge feat/a", "feat/a")
	start := shortHead(t, repo)
	gitIn(t, repo, "switch", "-q", "-c", "feat/b")
	commitFile(t, repo, "internal/auth/b.go", "package x\n", "feat(auth): b")
	got := verifierNote(commitHook(t, repo))
	if !strings.Contains(got, "baseline "+start) {
		t.Errorf("the note suggests a baseline below where feat/b starts (%s): %q", start, got)
	}
}

func TestTheBaselineOnTheDefaultBranchStaysTheLastPass(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/a")
	commitFile(t, repo, "internal/auth/a.go", "package x\n", "feat(auth): a")
	verifierRan(t, repo, "v1")
	pass, _ := gitOutput(repo, "rev-parse", "HEAD")
	gitIn(t, repo, "switch", "-q", "main")
	gitIn(t, repo, "merge", "-q", "--no-ff", "-m", "Merge feat/a", "feat/a")
	_, st := verifierStateOf(t, repo)
	if boundary, _, _ := unverified(repo, st, "HEAD"); boundary != pass {
		t.Errorf("on main the boundary = %s; want the last pass %s", boundary, pass)
	}
}

func TestTheBaselineIsTheForkPointOfABranchMadeFromAnUnmergedSlice(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "slice1")
	commitFile(t, repo, "internal/auth/a.go", "package x\n", "feat(auth): a")
	verifierRan(t, repo, "v1")
	commitFile(t, repo, "internal/auth/b.go", "package x\n", "feat(auth): b")
	fork, _ := gitOutput(repo, "rev-parse", "HEAD")
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/b", wt, "slice1")
	commitFile(t, wt, "internal/auth/c.go", "package x\n", "feat(auth): c")
	_, st := verifierStateOf(t, wt)
	if boundary, _, _ := unverified(wt, st, "HEAD"); boundary != fork {
		t.Errorf("boundary = %s; want the fork point %s", boundary, fork)
	}
}
