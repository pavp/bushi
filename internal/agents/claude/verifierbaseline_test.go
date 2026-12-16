package claude

import (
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
