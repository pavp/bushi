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
	src = strings.Replace(src, "- 1 100-200: one.go\n", "", 1)
	return strings.Replace(src, "- [ ] T1 S1 one: a. Route: inline.\n", "", 1)
}

// threadWorktree approves the coordinator's plan and writes thread 1's document in its own worktree.
func threadWorktree(t *testing.T, row string, approved bool) (wt, parent, worker string) {
	t.Helper()
	return threadWorktreeWith(t, row, approved, nil)
}

// threadSlices lists the files of each slice of the gate document: slice 1 holds one.go, slice 2 main.go
// and internal/x/**.
const threadSlices = "## Slices\n\n- 1 100-200: one.go\n- 2 300-400: main.go, internal/x/**\n\n"

func withSlices(src, section string) string {
	return strings.Replace(src, "## Log", section+"## Log", 1)
}

// threadWorktreeWith is threadWorktree with edit applied to thread 1's document before it is written.
func threadWorktreeWith(t *testing.T, row string, approved bool, edit func(string) string) (wt, parent, worker string) {
	t.Helper()
	return threadWorktreeFrom(t, threadSlices, row, approved, edit)
}

// threadWorktreeFrom is threadWorktreeWith for a coordinator's plan whose ## Slices section is slices.
func threadWorktreeFrom(t *testing.T, slices, row string, approved bool, edit func(string) string) (wt, parent, worker string) {
	t.Helper()
	repo, parent := gateRepo(t, "")
	writeGateDoc(t, repo, parent, withSlices(strings.Replace(gateDoc, "DELIVERY", "", 1), slices))
	if approved {
		const reply = "yes, approved, chain"
		userSays(t, repo, reply)
		writeGateDoc(t, repo, parent, withSlices(withLog("chain", approval(2, reply)), slices))
	}
	wt = filepath.Join(t.TempDir(), "thread")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/x-2-two", wt)
	src, err := os.ReadFile(parent)
	if err != nil {
		t.Fatal(err)
	}
	doc := threadDoc(string(src), row)
	if edit != nil {
		doc = edit(doc)
	}
	worker = filepath.Join(wt, ".bushi", "tasks", "x.md")
	writeGateDoc(t, wt, worker, doc)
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

func TestAThreadPlanTheCoordinatorsPlanDoesNotHoldIsNotApproved(t *testing.T) {
	for _, tt := range []struct {
		name, want string
		edit       func(string) string
	}{
		{"a task in no slice", "task T9", func(s string) string {
			return strings.Replace(s, "## Log", "- [ ] T9 S1 nine: not in the coordinator's plan. Route: inline.\n\n## Log", 1)
		}},
		{"a task in no slice with an upper-case box", "task T9", func(s string) string {
			return strings.Replace(s, "## Log", "- [X] T9 S1 nine: x. Route: inline.\n\n## Log", 1)
		}},
		{"a changed task line", "task T2", func(s string) string { return strings.Replace(s, "T2 S1 two: b.", "T2 S1 two: something else.", 1) }},
		{"a slice the coordinator lacks", "slice 3", func(s string) string {
			s = strings.Replace(s, "  - 2 two T2\n", "  - 2 two T2\n  - 3 three T3\n", 1)
			return strings.Replace(s, "## Log", "- [ ] T3 S1 three: c. Route: inline.\n\n## Log", 1)
		}},
		{"no thread line", "no thread", func(s string) string { return strings.Replace(s, "thread: 1\n", "", 1) }},
	} {
		t.Run(tt.name, func(t *testing.T) {
			wt, parent, worker := threadWorktreeFrom(t, "", "2 two T2", true, tt.edit)
			if err := ApproveThread(wt, parent, worker); err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("err = %v, want it to name %q", err, tt.want)
			}
			if editRefusal(t, wt, "Edit", filepath.Join(wt, "main.go")) == "" {
				t.Fatal("the thread's plan passed the gate")
			}
		})
	}
}

func TestAThreadPlanIsNotApprovedFromAParentChangedSinceItsApproval(t *testing.T) {
	for _, tt := range []struct {
		name   string
		change func(t *testing.T, repo, parent string)
	}{
		{"a change the gate saw", func(t *testing.T, repo, parent string) {
			src, _ := os.ReadFile(parent)
			writeGateDoc(t, repo, parent, strings.Replace(string(src), "  - 1 one T1\n", "  - 1 uno T1\n", 1))
		}},
		{"a change on disk", func(t *testing.T, repo, parent string) {
			src, _ := os.ReadFile(parent)
			if err := os.WriteFile(parent, []byte(strings.Replace(string(src), "  - 1 one T1\n", "  - 1 uno T1\n", 1)), 0o644); err != nil {
				t.Fatal(err)
			}
		}},
		{"a delivery changed on disk", func(t *testing.T, repo, parent string) {
			src, _ := os.ReadFile(parent)
			if err := os.WriteFile(parent, []byte(strings.Replace(string(src), "delivery: chain", "delivery: stacked", 1)), 0o644); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			wt, parent, worker := threadWorktree(t, "2 two T2", true)
			tt.change(t, filepath.Dir(filepath.Dir(filepath.Dir(parent))), parent)
			if err := ApproveThread(wt, parent, worker); err == nil {
				t.Fatal("approved from a parent changed since its approval")
			}
		})
	}
}

func TestAThreadPlanIsNotApprovedFromASkippedParent(t *testing.T) {
	repo, parent := gateRepo(t, "")
	userSays(t, repo, skipWords)
	wt := filepath.Join(t.TempDir(), "thread")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/x-2-two", wt)
	src, _ := os.ReadFile(parent)
	worker := filepath.Join(wt, ".bushi", "tasks", "x.md")
	writeGateDoc(t, wt, worker, threadDoc(string(src), "2 two T2"))
	if err := ApproveThread(wt, parent, worker); err == nil {
		t.Fatal("approved from a plan the user only let through")
	}
}

func TestATickedTaskStillMatchesItsParent(t *testing.T) {
	wt, parent, worker := threadWorktreeWith(t, "2 two T2 abc1234", true, func(s string) string { return strings.Replace(s, "- [ ] T2", "- [x] T2", 1) })
	if err := ApproveThread(wt, parent, worker); err != nil {
		t.Fatal(err)
	}
}

func TestAThreadWhoseDeliveryDiffersStillWaits(t *testing.T) {
	wt, parent, worker := threadWorktreeWith(t, "2 two T2", true, func(s string) string { return strings.Replace(s, "delivery: chain", "delivery: stacked", 1) })
	_ = ApproveThread(wt, parent, worker)
	if editRefusal(t, wt, "Edit", filepath.Join(wt, "main.go")) == "" {
		t.Fatal("the gate opened for a thread whose delivery differs from the approved one")
	}
}

func TestAReplyTypedInAThreadNeverApprovesItsPlan(t *testing.T) {
	wt, _, worker := threadWorktree(t, "2 two T2", true)
	src, _ := os.ReadFile(worker)
	userSays(t, wt, "yes, approved, chain")
	writeGateDoc(t, wt, worker, string(src)+approval(3, "yes, approved, chain")+"\n")
	got := editRefusal(t, wt, "Edit", filepath.Join(wt, "main.go"))
	if got == "" || strings.Contains(got, skipWords) || strings.Contains(got, releaseWords) {
		t.Fatalf("refusal %q, want a refusal offering neither %q nor %q", got, skipWords, releaseWords)
	}
}
