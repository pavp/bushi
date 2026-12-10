package claude

import (
	"strings"
	"testing"
)

// rebaseOntoNewMain adds a commit to main and rebases feat/x onto it, so every commit of feat/x gets a new SHA.
func rebaseOntoNewMain(t *testing.T, repo string) {
	t.Helper()
	gitIn(t, repo, "switch", "-q", "main")
	commitFile(t, repo, "README.md", shortHead(t, repo)+"\n", "docs: update the readme")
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

// rewriteKinds are a low-risk and a high-risk blocked commit.
var rewriteKinds = [][2]string{
	{"docs/guide.md", "docs: add the guide"},
	{"internal/auth/a.go", "feat(auth): add tokens\n\nRisk: item 2 (auth)"},
}

// blockedOnBase commits kind and records a blocked verdict on it.
func blockedOnBase(t *testing.T, repo string, kind [2]string) {
	t.Helper()
	gitIn(t, repo, "branch", "base-mark")
	commitFile(t, repo, kind[0], "first\n", kind[1])
	verifierReported(t, repo, "agent_1", "Verified: "+shortRef(t, repo, "base-mark")+".."+shortHead(t, repo)+"\nVerdict: blocked")
}

// fixVerifiedAfterRebase rebases the blocked commit, then commits a fix that a verifier passes over main..fix.
func fixVerifiedAfterRebase(t *testing.T, repo string, kind [2]string) {
	t.Helper()
	rebaseOntoNewMain(t, repo)
	commitFile(t, repo, kind[0], "fixed\n", "fix: the blocked change")
	verifierReported(t, repo, "agent_2", "Verified: "+shortRef(t, repo, "main")+".."+shortHead(t, repo)+"\nVerdict: pass")
}

func TestRewrittenBlockersAcrossHistories(t *testing.T) {
	for name, c := range map[string]struct {
		rewrite func(t *testing.T, repo string, kind [2]string)
		blocked bool
	}{
		"fix dropped, then rebased": {func(t *testing.T, repo string, kind [2]string) {
			commitFile(t, repo, kind[0], "fixed\n", "fix: the blocked change")
			verifierReported(t, repo, "agent_2", "Verified: "+shortRef(t, repo, "HEAD~1")+".."+shortHead(t, repo)+"\nVerdict: pass")
			commitFile(t, repo, "go.sum", "x\n", "chore: add the sums")
			verifierReported(t, repo, "agent_3", "Verified: "+shortRef(t, repo, "base-mark")+".."+shortHead(t, repo)+"\nVerdict: pass")
			gitIn(t, repo, "rebase", "-q", "--onto", "HEAD~2", "HEAD~1")
			rebaseOntoNewMain(t, repo)
		}, true},
		"fix squashed into another commit": {func(t *testing.T, repo string, kind [2]string) {
			commitFile(t, repo, kind[0], "fixed\n", "fix: the blocked change")
			verifierReported(t, repo, "agent_2", "Verified: "+shortRef(t, repo, "HEAD~1")+".."+shortHead(t, repo)+"\nVerdict: pass")
			commitFile(t, repo, "go.sum", "x\n", "chore: add the sums")
			gitIn(t, repo, "reset", "-q", "--soft", "HEAD~2")
			gitIn(t, repo, "commit", "-q", "-m", "chore: fix and sums")
			rebaseOntoNewMain(t, repo)
		}, true},
		"fix verified after a rebase, then dropped": {func(t *testing.T, repo string, kind [2]string) {
			fixVerifiedAfterRebase(t, repo, kind)
			gitIn(t, repo, "reset", "-q", "--hard", "HEAD~1")
			rebaseOntoNewMain(t, repo)
		}, true},
		"fix verified after a rebase": {fixVerifiedAfterRebase, false},
		"fix verified after a rebase, then rebased again": {func(t *testing.T, repo string, kind [2]string) {
			fixVerifiedAfterRebase(t, repo, kind)
			rebaseOntoNewMain(t, repo)
		}, false},
	} {
		for _, kind := range rewriteKinds {
			t.Run(name+"/"+kind[0], func(t *testing.T) {
				withBushiConfig(t)
				repo := repoOnBranch(t, "feat/x")
				blockedOnBase(t, repo, kind)
				c.rewrite(t, repo, kind)
				blocked := shortRef(t, repo, "base-mark")
				if out, err := gitOutput(repo, "rev-list", "--reverse", "main..HEAD"); err == nil && out != "" {
					blocked = shortRef(t, repo, strings.Fields(out)[0])
				}
				got := unverifiedProblem(repo, "HEAD")
				if found := strings.Contains(got, "blocker found at "+blocked); found != c.blocked {
					t.Errorf("blocker at %s reported %v, want %v: problem = %q", blocked, found, c.blocked, got)
				}
			})
		}
	}
}
