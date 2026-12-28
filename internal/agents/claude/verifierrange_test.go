package claude

import (
	"encoding/json"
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

func TestEveryRefBetweenABlockerAndItsFixIsRefusedThroughThePublishGuard(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	base := shortRef(t, repo, "main")
	commitFile(t, repo, "go.mod", "module x\n", "feat: add the module")
	below := shortHead(t, repo)
	gitIn(t, repo, "branch", "s1")
	commitFile(t, repo, "internal/evidence/prune.go", "package evidence\n", "feat(evidence): prune\n\nRisk: item 1 (deletes media)")
	x := shortHead(t, repo)
	gitIn(t, repo, "branch", "s2")
	verifierReported(t, repo, "a1", "Verified: "+below+".."+x+"\nVerdict: blocked")
	commitFile(t, repo, "docs/a.md", "a\n", "docs: between")
	gitIn(t, repo, "branch", "s3")
	commitFile(t, repo, "internal/evidence/prune.go", "package evidence\n// fixed\n", "fix(evidence): fix\n\nRisk: item 1 (deletes media)")
	p := shortHead(t, repo)
	gitIn(t, repo, "branch", "s4")
	verifierReported(t, repo, "a2", "Verified: "+x+".."+p+"\nVerdict: pass")
	commitFile(t, repo, "go.sum", "x\n", "chore: sums")
	tip := shortHead(t, repo)
	verifierReported(t, repo, "a3", "Verified: "+base+".."+tip+"\nVerdict: pass")
	want := "blocker found at " + x + ", fixed by " + p
	for b, refused := range map[string]bool{"s1": false, "s2": true, "s3": true, "s4": false} {
		got := runPreToolUseBash(t, repo, "gh pr merge "+b, "")
		if refused != strings.Contains(got, want) || !refused && got != "" {
			t.Errorf("gh pr merge %s: %q", b, got)
		}
	}
	gitIn(t, repo, "switch", "-q", "s2")
	for _, cmd := range []string{"git push origin HEAD:main", "gh pr merge"} {
		if got := runPreToolUseBash(t, repo, cmd, ""); !strings.Contains(got, want) {
			t.Errorf("%s on the blocked slice: %q", cmd, got)
		}
	}
}

func TestARangeBaseThatIsNotAStrictAncestorCreditsNothing(t *testing.T) {
	for _, kind := range []string{"equal", "unrelated", "nonexistent"} {
		t.Run(kind, func(t *testing.T) {
			withBushiConfig(t)
			repo := repoOnBranch(t, "feat/x")
			gitIn(t, repo, "switch", "-q", "-c", "other", "main")
			commitFile(t, repo, "o.txt", "o\n", "feat: other")
			other := shortHead(t, repo)
			gitIn(t, repo, "switch", "-q", "feat/x")
			commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat(auth): add tokens")
			tip := shortHead(t, repo)
			b := map[string]string{"equal": tip, "unrelated": other, "nonexistent": "deadbeef"}[kind]
			verifierReported(t, repo, "a1", "Verified: "+b+".."+tip+"\nVerdict: pass")
			if got := unverifiedProblem(repo, "HEAD"); !strings.Contains(got, "add tokens") || !strings.Contains(got, "not a strict ancestor") {
				t.Errorf("problem = %q", got)
			}
		})
	}
}

func TestARangeBaseBelowTheMergeBaseIsClampedToIt(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	root := shortRef(t, repo, "main")
	gitIn(t, repo, "switch", "-q", "main")
	commitFile(t, repo, "m.txt", "m\n", "feat: main 2")
	mb, _ := gitOutput(repo, "rev-parse", "HEAD")
	gitIn(t, repo, "switch", "-q", "-C", "feat/x", "main")
	commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat(auth): add tokens")
	verifierReported(t, repo, "a1", "Verified: "+root+".."+shortHead(t, repo)+"\nVerdict: pass")
	file, _ := verifierFile(repo)
	data, _ := os.ReadFile(file)
	var st verifierState
	if err := json.Unmarshal(data, &st); err != nil || len(st.Verdicts) != 1 || st.Verdicts[0].Base != mb {
		t.Errorf("stored verdicts %+v, want base %s", st.Verdicts, mb)
	}
	if got := unverifiedProblem(repo, "HEAD"); got != "" {
		t.Errorf("problem = %q", got)
	}
}

func TestARangeCreditsNothingMadeWhileTheVerifierRan(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	base := shortRef(t, repo, "main")
	commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat(auth): add tokens")
	h1 := shortHead(t, repo)
	run := func(id, made, report string) {
		subagentCall(t, SubagentStart, map[string]any{"cwd": repo, "agent_id": id, "agent_type": "bushi-verifier"})
		commitFile(t, repo, "internal/auth/"+id+".go", "package auth\n", "feat(auth): "+made)
		subagentCall(t, SubagentStop, map[string]any{"cwd": repo, "agent_id": id, "agent_type": "bushi-verifier", "last_assistant_message": strings.ReplaceAll(report, "HEAD", shortHead(t, repo))})
	}
	run("a1", "during run 1", "Verified: "+base+".."+h1+"\nVerdict: pass")
	if got := unverifiedProblem(repo, "HEAD"); strings.Contains(got, "add tokens") || !strings.Contains(got, "during run 1") {
		t.Errorf("range on the start HEAD: %q", got)
	}
	run("a2", "during run 2", "Verified: "+base+"..HEAD\nVerdict: pass")
	if got := unverifiedProblem(repo, "HEAD"); !strings.Contains(got, "during run 2") || !strings.Contains(got, "no worktree's HEAD") {
		t.Errorf("range naming a commit made during the run: %q", got)
	}
}

func TestABlockedVerdictAfterAPassOnTheSameHeadRefusesUntilTheNextPass(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	base := shortRef(t, repo, "main")
	commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat(auth): add tokens")
	h := shortHead(t, repo)
	verifierReported(t, repo, "a1", "Verified: "+base+".."+h+"\nVerdict: pass")
	verifierReported(t, repo, "a2", "Verified: "+base+".."+h+"\nVerdict: blocked")
	if got := unverifiedProblem(repo, "HEAD"); !strings.Contains(got, "blocker found at "+h) {
		t.Errorf("after the blocked verdict: %q", got)
	}
	verifierReported(t, repo, "a3", "Verified: "+base+".."+h+"\nVerdict: pass")
	if got := unverifiedProblem(repo, "HEAD"); got != "" {
		t.Errorf("after the next pass: %q", got)
	}
}

func TestPassesRecordedBeforeRangesSurviveNewVerdicts(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	threeHighRiskCommits(t, repo)
	head, _ := gitOutput(repo, "rev-parse", "HEAD")
	file, _ := verifierFile(repo)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(`{"passed":["`+head+`"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	commitFile(t, repo, "README.md", "x\n", "docs: readme")
	verifierReported(t, repo, "a1", "Verified: "+head[:7]+".."+shortHead(t, repo)+"\nVerdict: pass")
	data, _ := os.ReadFile(file)
	var st verifierState
	if json.Unmarshal(data, &st) != nil || len(st.Verified) != 1 || len(st.Verdicts) != 1 {
		t.Errorf("state after a new verdict: %s", data)
	}
}

func TestABlockerTheDefaultBranchHoldsLeavesOtherBranchesAlone(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/a")
	commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat(auth): add tokens\n\nRisk: item 2 (auth)")
	verifierReported(t, repo, "a1", "Verified: "+shortHead(t, repo)+"\nVerdict: blocked")
	gitIn(t, repo, "switch", "-q", "main")
	gitIn(t, repo, "merge", "-q", "--no-ff", "-m", "Merge feat/a", "feat/a")
	gitIn(t, repo, "switch", "-q", "-c", "feat/b")
	commitFile(t, repo, "README.md", "hi\n", "docs: readme")
	for _, cmd := range []string{"git push origin HEAD:main", "gh pr merge"} {
		if got := runPreToolUseBash(t, repo, cmd, ""); got != "" {
			t.Errorf("%s on an unrelated branch: %q", cmd, got)
		}
	}
}

func TestABlockerOnlyOriginsDefaultBranchHoldsLeavesOtherBranchesAlone(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/a")
	commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat(auth): add tokens\n\nRisk: item 2 (auth)")
	verifierReported(t, repo, "a1", "Verified: "+shortHead(t, repo)+"\nVerdict: blocked")
	gitIn(t, repo, "switch", "-q", "main")
	old, _ := gitOutput(repo, "rev-parse", "HEAD")
	gitIn(t, repo, "merge", "-q", "--no-ff", "-m", "Merge feat/a", "feat/a")
	merged, _ := gitOutput(repo, "rev-parse", "HEAD")
	gitIn(t, repo, "update-ref", "refs/remotes/origin/main", merged)
	gitIn(t, repo, "reset", "-q", "--hard", old)
	gitIn(t, repo, "switch", "-q", "-c", "feat/b", merged)
	commitFile(t, repo, "README.md", "hi\n", "docs: readme")
	if got := runPreToolUseBash(t, repo, "git push origin HEAD:main", ""); got != "" {
		t.Errorf("git push on an unrelated branch: %q", got)
	}
}

func TestABranchStackedOnAnUnmergedBlockerIsRefused(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/a")
	commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat(auth): add tokens\n\nRisk: item 2 (auth)")
	h := shortHead(t, repo)
	verifierReported(t, repo, "a1", "Verified: "+h+"\nVerdict: blocked")
	gitIn(t, repo, "switch", "-q", "-c", "feat/b")
	commitFile(t, repo, "README.md", "hi\n", "docs: readme")
	for _, cmd := range []string{"git push origin HEAD:main", "gh pr merge"} {
		if got := runPreToolUseBash(t, repo, cmd, ""); !strings.Contains(got, "blocker found at "+h+" and no passing verdict covers a fix yet") {
			t.Errorf("%s on a branch stacked on an unmerged blocker: %q", cmd, got)
		}
	}
}
