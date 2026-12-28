package claude

import (
	"strings"
	"testing"
)

// blockedDocsCommit commits one low-risk change on feat/x and records a blocked verdict over it; it returns the
// blocked commit's short SHA.
func blockedDocsCommit(t *testing.T, repo string) string {
	t.Helper()
	commitFile(t, repo, "docs/guide.md", "guide\n", "docs: add the guide")
	blocked := shortHead(t, repo)
	verifierReported(t, repo, "agent_1", "Verified: "+shortRef(t, repo, "main")+".."+blocked+"\nVerdict: blocked")
	return blocked
}

func TestAnAmendThatChangesABlockedCommitKeepsTheBlocker(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	blocked := blockedDocsCommit(t, repo)
	writeAndAdd(t, repo, "docs/guide.md", "guide, fixed\n")
	gitIn(t, repo, "commit", "-q", "--amend", "--no-edit")
	want := "blocker found at " + blocked + ", rewritten since on feat/x, and no passing verdict on feat/x covers the new version"
	if got := unverifiedProblem(repo, "HEAD"); !strings.Contains(got, want) {
		t.Errorf("after the amend: problem = %q, want it to contain %q", got, want)
	}
	if push := runPreToolUseBash(t, repo, "git push origin HEAD:main", ""); !strings.Contains(push, want) {
		t.Errorf("push = %q", push)
	}
}

func TestAPassAfterAmendingABlockedCommitClearsTheBlocker(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	blockedDocsCommit(t, repo)
	writeAndAdd(t, repo, "docs/guide.md", "guide, fixed\n")
	gitIn(t, repo, "commit", "-q", "--amend", "--no-edit")
	verifierReported(t, repo, "agent_2", "Verified: "+shortRef(t, repo, "main")+".."+shortHead(t, repo)+"\nVerdict: pass")
	if got := unverifiedProblem(repo, "HEAD"); got != "" {
		t.Errorf("problem = %q", got)
	}
}

func TestABranchRecreatedUnderTheSameNameDropsTheOldBlocker(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	blockedDocsCommit(t, repo)
	gitIn(t, repo, "switch", "-q", "main")
	gitIn(t, repo, "branch", "-q", "-D", "feat/x")
	gitIn(t, repo, "switch", "-q", "-c", "feat/x")
	commitFile(t, repo, "docs/other.md", "other\n", "docs: add another guide")
	if got := unverifiedProblem(repo, "HEAD"); got != "" {
		t.Errorf("a new branch with the old name: problem = %q", got)
	}
}
