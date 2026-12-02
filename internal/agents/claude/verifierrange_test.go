package claude

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAPassingRangeCreditsTheLowerSlicesItContains(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	gitIn(t, repo, "branch", "base-mark")
	base := shortRef(t, repo, "base-mark")
	commitFile(t, repo, "go.mod", "module x\n", "feat: add the module")
	first := shortHead(t, repo)
	commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat(auth): add tokens")
	second := shortHead(t, repo)
	commitFile(t, repo, "go.sum", "x\n", "chore: add the sums")
	tip := shortHead(t, repo)
	verifierReported(t, repo, "agent_1", "S1: met\n\nVerified: "+base+".."+tip+"\nVerdict: pass")
	for _, ref := range []string{first, second, tip} {
		if got := unverifiedProblem(repo, ref); got != "" {
			t.Errorf("publishing %s under a passing range %s..%s: problem = %q", ref, base, tip, got)
		}
	}
}

func TestARangeCreditsNothingBelowItsBase(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	commitFile(t, repo, "go.mod", "module x\n", "feat: add the module")
	first := shortHead(t, repo)
	commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat(auth): add tokens")
	tip := shortHead(t, repo)
	verifierReported(t, repo, "agent_1", "Verified: "+first+".."+tip+"\nVerdict: pass")
	if got := unverifiedProblem(repo, first); !strings.Contains(got, first+" feat: add the module (item 5)") {
		t.Errorf("the range's base was credited: problem = %q", got)
	}
	if got := unverifiedProblem(repo, tip); !strings.Contains(got, first+" feat: add the module") || strings.Contains(got, "add tokens") {
		t.Errorf("publishing the tip: problem = %q", got)
	}
}

func TestABlockerBelowItsFixRefusesTheSliceThatHoldsIt(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	gitIn(t, repo, "branch", "base-mark")
	base := shortRef(t, repo, "base-mark")
	commitFile(t, repo, "go.mod", "module x\n", "feat: add the module")
	below := shortHead(t, repo)
	commitFile(t, repo, "internal/evidence/prune.go", "package evidence\n", "feat(evidence): prune\n\nRisk: item 1 (deletes media)")
	blocked := shortHead(t, repo)
	verifierReported(t, repo, "agent_1", "Verified: "+below+".."+blocked+"\nVerdict: blocked")
	commitFile(t, repo, "internal/evidence/prune.go", "package evidence\n// fixed\n", "fix(evidence): keep branches with no commits\n\nRisk: item 1 (deletes media)")
	fix := shortHead(t, repo)
	verifierReported(t, repo, "agent_2", "Verified: "+blocked+".."+fix+"\nVerdict: pass")
	commitFile(t, repo, "go.sum", "x\n", "chore: add the sums")
	tip := shortHead(t, repo)
	verifierReported(t, repo, "agent_3", "Verified: "+base+".."+tip+"\nVerdict: pass")

	want := "blocker found at " + blocked + ", fixed by " + fix + ": merge through the slice containing " + fix
	if got := unverifiedProblem(repo, blocked); !strings.Contains(got, want) {
		t.Errorf("publishing the blocked slice: problem = %q, want it to contain %q", got, want)
	}
	for _, ref := range []string{below, fix, tip} {
		if got := unverifiedProblem(repo, ref); got != "" {
			t.Errorf("publishing %s: problem = %q", ref, got)
		}
	}
}

func TestABlockerWithoutAFixNamesTheNextStep(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat(auth): add tokens")
	blocked := shortHead(t, repo)
	verifierReported(t, repo, "agent_1", "Verified: "+blocked+"\nVerdict: blocked")
	if got := unverifiedProblem(repo, "HEAD"); !strings.Contains(got, "blocker found at "+blocked+" and no passing verdict covers a fix yet") {
		t.Errorf("problem = %q", got)
	}
}

func TestARangeWhoseBaseIsNoAncestorCreditsNothing(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	commitFile(t, repo, "go.mod", "module x\n", "feat: add the module")
	commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat(auth): add tokens")
	tip := shortHead(t, repo)
	verifierReported(t, repo, "agent_1", "Verified: "+tip+".."+tip+"\nVerdict: pass")
	if got := unverifiedProblem(repo, "HEAD"); !strings.Contains(got, "add tokens") || !strings.Contains(got, "is not a strict ancestor of its head") {
		t.Errorf("problem = %q", got)
	}
}

func shortRef(t *testing.T, repo, ref string) string {
	t.Helper()
	out, err := gitOutput(repo, "rev-parse", "--short", ref)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestAPassRecordedBeforeRangesStillCreditsItsHistory(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	threeHighRiskCommits(t, repo)
	head, err := gitOutput(repo, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	file, _ := verifierFile(repo)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(`{"passed":["`+head+`"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := unverifiedProblem(repo, "HEAD"); got != "" {
		t.Errorf("a pass recorded before ranges: problem = %q", got)
	}
}
