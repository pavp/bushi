package claude

import (
	"strings"
	"testing"
)

// rebaseOntoNewMain adds a commit to main and rebases feat/x onto it, so every commit of feat/x gets a new SHA.
func rebaseOntoNewMain(t *testing.T, repo string) {
	t.Helper()
	gitIn(t, repo, "switch", "-q", "main")
	commitFile(t, repo, "README.md", "x\n", "docs: add the readme")
	gitIn(t, repo, "switch", "-q", "feat/x")
	gitIn(t, repo, "rebase", "-q", "main")
}

func TestABlockerSurvivesARebase(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	gitIn(t, repo, "branch", "base-mark")
	base := shortRef(t, repo, "base-mark")
	commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat(auth): add tokens\n\nRisk: item 2 (auth)")
	verifierReported(t, repo, "agent_1", "Verified: "+base+".."+shortHead(t, repo)+"\nVerdict: blocked")
	rebaseOntoNewMain(t, repo)
	want := "blocker found at " + shortHead(t, repo) + " and no passing verdict covers a fix yet"
	if got := unverifiedProblem(repo, "HEAD"); !strings.Contains(got, want) {
		t.Errorf("after the rebase: problem = %q, want it to contain %q", got, want)
	}
}

func TestABlockerOverLowRiskCommitsSurvivesARebase(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	gitIn(t, repo, "branch", "base-mark")
	base := shortRef(t, repo, "base-mark")
	commitFile(t, repo, "docs/guide.md", "guide\n", "docs: add the guide")
	verifierReported(t, repo, "agent_1", "Verified: "+base+".."+shortHead(t, repo)+"\nVerdict: blocked")
	rebaseOntoNewMain(t, repo)
	want := "blocker found at " + shortHead(t, repo)
	if got := unverifiedProblem(repo, "HEAD"); !strings.Contains(got, want) {
		t.Errorf("after the rebase: problem = %q, want it to contain %q", got, want)
	}
}

// blockedThenFixed builds below, blocked (refused by a verifier), fix (passed over blocked..fix) and tip (passed
// over the whole range), rebases them onto a new main and returns their new short SHAs.
func blockedThenFixed(t *testing.T, repo string) (below, blocked, fix, tip string) {
	t.Helper()
	gitIn(t, repo, "branch", "base-mark")
	base := shortRef(t, repo, "base-mark")
	commitFile(t, repo, "go.mod", "module x\n", "feat: add the module")
	commitFile(t, repo, "internal/evidence/prune.go", "package evidence\n", "feat(evidence): prune\n\nRisk: item 1 (deletes media)")
	old := shortHead(t, repo)
	verifierReported(t, repo, "agent_1", "Verified: "+shortRef(t, repo, "HEAD~1")+".."+old+"\nVerdict: blocked")
	commitFile(t, repo, "internal/evidence/prune.go", "package evidence\n// fixed\n", "fix(evidence): keep branches with no commits\n\nRisk: item 1 (deletes media)")
	verifierReported(t, repo, "agent_2", "Verified: "+old+".."+shortHead(t, repo)+"\nVerdict: pass")
	commitFile(t, repo, "go.sum", "x\n", "chore: add the sums")
	verifierReported(t, repo, "agent_3", "Verified: "+base+".."+shortHead(t, repo)+"\nVerdict: pass")
	rebaseOntoNewMain(t, repo)
	return shortRef(t, repo, "HEAD~3"), shortRef(t, repo, "HEAD~2"), shortRef(t, repo, "HEAD~1"), shortHead(t, repo)
}

func TestARebasedSliceBelowItsFixIsRefused(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	_, blocked, fix, _ := blockedThenFixed(t, repo)
	want := "blocker found at " + blocked + ", fixed by " + fix + ": merge through the slice containing " + fix
	if got := unverifiedProblem(repo, blocked); !strings.Contains(got, want) {
		t.Errorf("publishing the rebased blocked slice: problem = %q, want it to contain %q", got, want)
	}
}

func TestARebasedFixStillResolvesItsBlocker(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	below, _, fix, tip := blockedThenFixed(t, repo)
	for _, ref := range []string{below, fix, tip} {
		if got := unverifiedProblem(repo, ref); strings.Contains(got, "blocker found") {
			t.Errorf("publishing %s after the rebase: problem = %q", ref, got)
		}
	}
}

func TestAFixVerifiedAfterARebaseResolvesTheBlocker(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	gitIn(t, repo, "branch", "base-mark")
	base := shortRef(t, repo, "base-mark")
	commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat(auth): add tokens\n\nRisk: item 2 (auth)")
	verifierReported(t, repo, "agent_1", "Verified: "+base+".."+shortHead(t, repo)+"\nVerdict: blocked")
	rebaseOntoNewMain(t, repo)
	commitFile(t, repo, "internal/auth/a.go", "package auth\n// fixed\n", "fix(auth): check expiry\n\nRisk: item 2 (auth)")
	verifierReported(t, repo, "agent_2", "Verified: "+shortRef(t, repo, "main")+".."+shortHead(t, repo)+"\nVerdict: pass")
	if got := unverifiedProblem(repo, "HEAD"); got != "" {
		t.Errorf("a fix verified after the rebase: problem = %q", got)
	}
}

func TestAPassOnAFixSurvivesASecondRebase(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	gitIn(t, repo, "branch", "base-mark")
	base := shortRef(t, repo, "base-mark")
	commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat(auth): add tokens\n\nRisk: item 2 (auth)")
	verifierReported(t, repo, "agent_1", "Verified: "+base+".."+shortHead(t, repo)+"\nVerdict: blocked")
	rebaseOntoNewMain(t, repo)
	commitFile(t, repo, "internal/auth/a.go", "package auth\n// fixed\n", "fix(auth): check expiry\n\nRisk: item 2 (auth)")
	verifierReported(t, repo, "agent_2", "Verified: "+shortRef(t, repo, "main")+".."+shortHead(t, repo)+"\nVerdict: pass")
	gitIn(t, repo, "switch", "-q", "main")
	commitFile(t, repo, "CHANGELOG.md", "x\n", "docs: add the changelog")
	gitIn(t, repo, "switch", "-q", "feat/x")
	gitIn(t, repo, "rebase", "-q", "main")
	if got := unverifiedProblem(repo, "HEAD"); got != "" {
		t.Errorf("after the second rebase: problem = %q", got)
	}
	commitFile(t, repo, "docs/x.md", "x\n", "docs: x")
	gitIn(t, repo, "rebase", "-q", "--onto", "HEAD~2", "HEAD~1")
	want := "blocker found at " + shortRef(t, repo, "HEAD~1") + ", and the passing verdict on its fix no longer applies after a rewrite: launch a bushi-verifier with baseline " + shortRef(t, repo, "HEAD~2") + ", HEAD " + shortHead(t, repo)
	if got := unverifiedProblem(repo, "HEAD"); !strings.Contains(got, want) {
		t.Errorf("without the fix: problem = %q, want it to contain %q", got, want)
	}
}

func TestDroppingTheFixCommitKeepsTheBlocker(t *testing.T) {
	for _, blocked := range [][2]string{
		{"docs/guide.md", "docs: add the guide"},
		{"internal/evidence/prune.go", "feat(evidence): prune\n\nRisk: item 1 (deletes media)"},
	} {
		t.Run(blocked[0], func(t *testing.T) {
			withBushiConfig(t)
			repo := repoOnBranch(t, "feat/x")
			gitIn(t, repo, "branch", "base-mark")
			base := shortRef(t, repo, "base-mark")
			commitFile(t, repo, blocked[0], "first\n", blocked[1])
			old := shortHead(t, repo)
			verifierReported(t, repo, "agent_1", "Verified: "+base+".."+old+"\nVerdict: blocked")
			commitFile(t, repo, blocked[0], "fixed\n", "fix: the blocked change")
			verifierReported(t, repo, "agent_2", "Verified: "+old+".."+shortHead(t, repo)+"\nVerdict: pass")
			commitFile(t, repo, "go.sum", "x\n", "chore: add the sums")
			verifierReported(t, repo, "agent_3", "Verified: "+base+".."+shortHead(t, repo)+"\nVerdict: pass")
			gitIn(t, repo, "rebase", "-q", "--onto", "HEAD~2", "HEAD~1")
			if got := unverifiedProblem(repo, "HEAD"); !strings.Contains(got, "blocker found at "+shortRef(t, repo, "HEAD~1")) {
				t.Errorf("after dropping the fix: problem = %q", got)
			}
		})
	}
}

func TestARewordedBlockedCommitStaysBlocked(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	gitIn(t, repo, "branch", "base-mark")
	base := shortRef(t, repo, "base-mark")
	commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat(auth): add tokens\n\nRisk: item 2 (auth)")
	verifierReported(t, repo, "agent_1", "Verified: "+base+".."+shortHead(t, repo)+"\nVerdict: blocked")
	gitIn(t, repo, "commit", "-q", "--amend", "-m", "feat(auth): add tokens v2\n\nRisk: item 2 (auth)")
	if got := unverifiedProblem(repo, "HEAD"); !strings.Contains(got, "blocker found at "+shortHead(t, repo)) {
		t.Errorf("after rewording: problem = %q", got)
	}
}
