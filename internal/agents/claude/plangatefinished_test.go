package claude

import (
	"strings"
	"testing"
)

func allDone(src string) string { return strings.ReplaceAll(src, "- [ ] T", "- [x] T") }

// gateOutcomes is what the edit gate, the writer launch guard and the commit hook say on repo's branch.
func gateOutcomes(t *testing.T, repo string) (edit, launch, commit string) {
	t.Helper()
	stage(t, repo, "a.go", "package a\n")
	return refused(t, repo), launchDecision(t, repo, "bushi-writer", writerPrompt), runPreToolUseBash(t, repo, commitA, "")
}

func TestAFinishedPlanLetsEditsLaunchesAndCommitsThrough(t *testing.T) {
	repo, doc := gateRepo(t, "")
	writeGateDoc(t, repo, doc, allDone(withLog("")))
	if edit, launch, commit := gateOutcomes(t, repo); edit != "" || launch != "" || commit != "" {
		t.Errorf("a plan with every task done: edit %q, launch %q, commit %q", edit, launch, commit)
	}
}

func TestAPlanWithATaskLeftOrParkedStillWaits(t *testing.T) {
	for _, mark := range []string{"- [ ] T2", "- [?] T2"} {
		t.Run(mark, func(t *testing.T) {
			repo, doc := gateRepo(t, "")
			writeGateDoc(t, repo, doc, strings.Replace(allDone(withLog("")), "- [x] T2", mark, 1))
			edit, launch, commit := gateOutcomes(t, repo)
			for name, got := range map[string]string{"edit": edit, "launch": launch, "commit": commit} {
				if !strings.Contains(got, "waits for the user's approval") {
					t.Errorf("%s: %q", name, got)
				}
			}
		})
	}
}

func TestAFinishedApprovedPlanThatGainsASliceWaits(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", approvedReply)
	done := allDone(withLog("stacked", approval(2, approvedReply)))
	writeGateDoc(t, repo, doc, done)
	if got := refused(t, repo); got != "" {
		t.Fatalf("the finished approved plan: %q", got)
	}
	gained := strings.Replace(done, "  - 2 two T2\n", "  - 2 two T2\n  - 3 three T3\n", 1)
	for name, src := range map[string]string{
		"a slice":                        gained,
		"a slice and a task marked done": strings.Replace(gained, "- [x] T2", "- [x] T3 S1 three: c. Route: inline.\n- [x] T2", 1),
	} {
		writeGateDoc(t, repo, doc, src)
		edit, launch, commit := gateOutcomes(t, repo)
		for what, got := range map[string]string{"edit": edit, "launch": launch, "commit": commit} {
			if !strings.Contains(got, "changed since the user approved it") {
				t.Errorf("after gaining %s, %s: %q", name, what, got)
			}
		}
		writeGateDoc(t, repo, doc, done)
	}
}

func TestABranchCutFromMainAfterAMergedTaskBranchIsDeletedInheritsNothing(t *testing.T) {
	repo, _ := gateRepo(t, "")
	commitGateDoc(t, repo)
	gitIn(t, repo, "switch", "-q", "main")
	gitIn(t, repo, "merge", "-q", "--ff-only", "feat/x")
	gitIn(t, repo, "branch", "-q", "-d", "feat/x")
	gitIn(t, repo, "switch", "-q", "-c", "fix/doctor-identical-seed")
	if edit, launch, commit := gateOutcomes(t, repo); edit != "" || launch != "" || commit != "" {
		t.Errorf("edit %q, launch %q, commit %q", edit, launch, commit)
	}
}

func TestABranchCreatedFromADeletedTaskBranchInheritsNothing(t *testing.T) {
	repo, _ := gateRepo(t, "")
	gitIn(t, repo, "branch", "fix/y", "feat/x")
	gitIn(t, repo, "switch", "-q", "main")
	gitIn(t, repo, "branch", "-q", "-D", "feat/x")
	gitIn(t, repo, "switch", "-q", "fix/y")
	if got := refused(t, repo); got != "" {
		t.Errorf("a branch created from a deleted task branch: %q", got)
	}
}

func TestABranchCutFromMainWhileTheTaskBranchExistsStillInheritsEverywhere(t *testing.T) {
	repo, _ := gateRepo(t, "")
	gitIn(t, repo, "switch", "-q", "main")
	gitIn(t, repo, "switch", "-q", "-c", "fix/y")
	edit, launch, commit := gateOutcomes(t, repo)
	for name, got := range map[string]string{"edit": edit, "launch": launch, "commit": commit} {
		if !strings.Contains(got, "waits for the user's approval") {
			t.Errorf("%s: %q", name, got)
		}
	}
}
