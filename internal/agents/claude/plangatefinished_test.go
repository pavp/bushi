package claude

import (
	"strings"
	"testing"
)

func TestAFinishedPlanRefusesNothing(t *testing.T) {
	repo, doc := gateRepo(t, "")
	done := strings.ReplaceAll(withLog(""), "- [ ] T", "- [x] T")
	writeGateDoc(t, repo, doc, done)
	if got := refused(t, repo); got != "" {
		t.Errorf("a plan with every task done: %q", got)
	}
}

func TestAPlanWithATaskLeftStillWaits(t *testing.T) {
	repo, doc := gateRepo(t, "")
	writeGateDoc(t, repo, doc, strings.Replace(withLog(""), "- [ ] T1", "- [x] T1", 1))
	if got := refused(t, repo); !strings.Contains(got, "waits for the user's approval") {
		t.Errorf("a plan with one task left: %q", got)
	}
}

func TestABranchBornFromADeletedTaskBranchInheritsNothing(t *testing.T) {
	repo, _ := gateRepo(t, "")
	gitIn(t, repo, "switch", "-q", "main")
	gitIn(t, repo, "branch", "-q", "-D", "feat/x")
	gitIn(t, repo, "switch", "-q", "-c", "fix/y")
	if got := refused(t, repo); got != "" {
		t.Errorf("a branch born from a deleted task branch: %q", got)
	}
}
