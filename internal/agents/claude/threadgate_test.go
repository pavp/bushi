package claude

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// threadDoc turns the coordinator's gate document into thread 1's own, holding only slice 2 and its task.
func threadDoc(src, row string) string {
	src = strings.Replace(src, "slices:\n  - 1 one T1\n  - 2 two T2\n", "thread: 1\nslices:\n  - "+row+"\n", 1)
	return strings.Replace(src, "- [ ] T1 S1 one: a. Route: inline.\n", "", 1)
}

// threadWorktree approves the coordinator's plan and writes thread 1's document in its own worktree.
func threadWorktree(t *testing.T, row string, approved bool) (wt, parent, worker string) {
	t.Helper()
	repo, parent := gateRepo(t, "")
	if approved {
		approve(t, repo, parent, "chain", "yes, approved, chain")
	}
	wt = filepath.Join(t.TempDir(), "thread")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/x-2-two", wt)
	src, err := os.ReadFile(parent)
	if err != nil {
		t.Fatal(err)
	}
	worker = filepath.Join(wt, ".bushi", "tasks", "x.md")
	writeGateDoc(t, wt, worker, threadDoc(string(src), row))
	return wt, parent, worker
}

func TestAThreadPlanMatchingItsApprovedParentIsApproved(t *testing.T) {
	wt, parent, worker := threadWorktree(t, "2 two T2", true)
	src := filepath.Join(wt, "main.go")
	if editRefusal(t, wt, "Edit", src) == "" {
		t.Fatal("a thread's plan passed the gate before it was approved from its parent")
	}
	if err := ApproveThread(wt, parent, worker); err != nil {
		t.Fatal(err)
	}
	if got := editRefusal(t, wt, "Edit", src); got != "" {
		t.Fatalf("an approved thread plan refused an edit: %s", got)
	}
}

func TestAThreadPlanIsNotApprovedFromAParentThatWaits(t *testing.T) {
	wt, parent, worker := threadWorktree(t, "2 two T2", false)
	if err := ApproveThread(wt, parent, worker); err == nil || !strings.Contains(err.Error(), "not approved") {
		t.Fatalf("err = %v, want the parent's plan not approved", err)
	}
	if editRefusal(t, wt, "Edit", filepath.Join(wt, "main.go")) == "" {
		t.Fatal("the thread's plan passed the gate")
	}
}

func TestAThreadPlanThatDiffersFromItsParentIsNotApproved(t *testing.T) {
	wt, parent, worker := threadWorktree(t, "2 renamed T2", true)
	if err := ApproveThread(wt, parent, worker); err == nil || !strings.Contains(err.Error(), "slice 2") {
		t.Fatalf("err = %v, want slice 2 named as differing", err)
	}
	if editRefusal(t, wt, "Edit", filepath.Join(wt, "main.go")) == "" {
		t.Fatal("the thread's plan passed the gate")
	}
}

func TestAThreadNeverApprovesAPlanChangedInsideIt(t *testing.T) {
	wt, parent, worker := threadWorktree(t, "2 two T2", true)
	if err := ApproveThread(wt, parent, worker); err != nil {
		t.Fatal(err)
	}
	src, _ := os.ReadFile(worker)
	changed := strings.Replace(string(src), "  - 2 two T2\n", "  - 2 two T2,T3\n", 1)
	changed = strings.Replace(changed, "## Log", "- [ ] T3 S1 three: c. Route: inline.\n\n## Log", 1)
	userSays(t, wt, "yes, add the third task")
	writeGateDoc(t, wt, worker, changed+approval(3, "yes, add the third task")+"\n")
	got := editRefusal(t, wt, "Edit", filepath.Join(wt, "main.go"))
	if !strings.Contains(got, "coordinator") {
		t.Fatalf("refusal %q, want the change sent to the coordinator", got)
	}
	if strings.Contains(got, skipWords) {
		t.Fatalf("refusal %q offers %q inside a thread", got, skipWords)
	}
}

func TestSkipPlanIsRefusedInAThread(t *testing.T) {
	wt, _, _ := threadWorktree(t, "2 two T2", true)
	userSays(t, wt, skipWords)
	if editRefusal(t, wt, "Edit", filepath.Join(wt, "main.go")) == "" {
		t.Fatalf("%q let a thread's plan through", skipWords)
	}
}
