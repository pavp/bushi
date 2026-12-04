package claude

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const parentAfter = "after: 2:1\nslices:\n"

const parentSlices = "## Slices\n\n- 1 1-2: a.go\n- 2 3-4: b/**\n\n## Log\n"

// withPlanKeys adds after: 2:1 and a ## Slices section to a gate document.
func withPlanKeys(src string) string {
	return strings.Replace(strings.Replace(src, "slices:\n", parentAfter, 1), "## Log\n", parentSlices, 1)
}

// keysWorktree writes the coordinator's plan with after: and ## Slices, approves it, and writes thread 1's
// document, holding slice 2, with edit applied, in its own worktree.
func keysWorktree(t *testing.T, edit func(string) string) (wt, parent, worker string) {
	t.Helper()
	repo, parent := gateRepo(t, "")
	writeGateDoc(t, repo, parent, withPlanKeys(strings.Replace(gateDoc, "DELIVERY", "", 1)))
	userSays(t, repo, "yes, approved, chain")
	writeGateDoc(t, repo, parent, withPlanKeys(withLog("chain", approval(2, "yes, approved, chain"))))
	wt = filepath.Join(t.TempDir(), "thread")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/x-2-two", wt)
	src, err := os.ReadFile(parent)
	if err != nil {
		t.Fatal(err)
	}
	doc := strings.Replace(threadDoc(strings.Replace(string(src), parentAfter, "slices:\n", 1), "2 two T2"), "thread: 1\n", "after: 2:1\nthread: 1\n", 1)
	doc = strings.Replace(doc, "- 1 1-2: a.go\n", "", 1)
	if edit != nil {
		doc = edit(doc)
	}
	worker = filepath.Join(wt, ".bushi", "tasks", "x.md")
	writeGateDoc(t, wt, worker, doc)
	return wt, parent, worker
}

func TestAThreadPlanWithItsParentsDependenciesAndFilesIsApproved(t *testing.T) {
	wt, parent, worker := keysWorktree(t, nil)
	if err := ApproveThread(wt, parent, worker); err != nil {
		t.Fatal(err)
	}
	if got := editRefusal(t, wt, "Edit", filepath.Join(wt, "b", "main.go")); got != "" {
		t.Fatalf("an approved thread plan refused an edit: %s", got)
	}
}

func TestAThreadPlanWhoseFilesDifferIsNotApproved(t *testing.T) {
	for name, edit := range map[string]func(string) string{
		"other files":    func(s string) string { return strings.Replace(s, "- 2 3-4: b/**", "- 2 3-4: c/**", 1) },
		"other forecast": func(s string) string { return strings.Replace(s, "- 2 3-4: b/**", "- 2 3-9: b/**", 1) },
		"no line":        func(s string) string { return strings.Replace(s, "- 2 3-4: b/**\n", "", 1) },
	} {
		wt, parent, worker := keysWorktree(t, edit)
		if err := ApproveThread(wt, parent, worker); err == nil || !strings.Contains(err.Error(), "slice 2") || !strings.Contains(err.Error(), "## Slices") {
			t.Errorf("%s: err = %v, want slice 2's ## Slices line named as differing", name, err)
		}
	}
}

func TestAThreadPlanWhoseDependenciesDifferIsNotApproved(t *testing.T) {
	wt, parent, worker := keysWorktree(t, func(s string) string { return strings.Replace(s, "after: 2:1\n", "", 1) })
	if err := ApproveThread(wt, parent, worker); err == nil || !strings.Contains(err.Error(), "slice 2") || !strings.Contains(err.Error(), "after") {
		t.Fatalf("err = %v, want slice 2's after entry named as differing", err)
	}
}

func TestAThreadPlanHoldingAnotherSlicesFilesIsNotApproved(t *testing.T) {
	wt, parent, worker := keysWorktree(t, func(s string) string {
		return strings.Replace(s, "- 2 3-4: b/**\n", "- 1 1-2: a.go\n- 2 3-4: b/**\n", 1)
	})
	if err := ApproveThread(wt, parent, worker); err == nil || !strings.Contains(err.Error(), "slice 1") {
		t.Fatalf("err = %v, want slice 1 named as outside the thread", err)
	}
}

func TestAPlanWithoutTheNewKeysKeepsItsFingerprint(t *testing.T) {
	doc := strings.Replace(gateDoc, "DELIVERY", "chain", 1)
	const pinned = "0ffede6229c1a55540cb35de929ce74ae6168c62e74214ab208ebd14669b9241"
	if got := planFingerprint([]byte(doc)); got != pinned {
		t.Fatalf("fingerprint = %s, want %s as before after:, threads: and ## Slices existed", got, pinned)
	}
	empty := strings.Replace(doc, "slices:\n", "after:\nthreads:\nslices:\n", 1)
	if got := planFingerprint([]byte(empty)); got != pinned {
		t.Fatalf("fingerprint with empty after: and threads: = %s, want %s", got, pinned)
	}
}

func TestEachNewPlanKeyChangesTheFingerprint(t *testing.T) {
	doc := strings.Replace(gateDoc, "DELIVERY", "chain", 1)
	base := planFingerprint([]byte(doc))
	for name, changed := range map[string]string{
		"after":   strings.Replace(doc, "slices:\n", "after: 2:1\nslices:\n", 1),
		"threads": strings.Replace(doc, "slices:\n", "threads: 1 2\nslices:\n", 1),
		"slices":  strings.Replace(doc, "## Log\n", "## Slices\n\n- 2 3-4: b/**\n\n## Log\n", 1),
	} {
		if planFingerprint([]byte(changed)) == base {
			t.Errorf("adding %s kept the fingerprint", name)
		}
	}
}

func TestAnApprovedPlanThatGainsSliceFilesAsksAgain(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "chain", "yes, approved, chain")
	src, err := os.ReadFile(doc)
	if err != nil {
		t.Fatal(err)
	}
	writeGateDoc(t, repo, doc, strings.Replace(string(src), "## Log\n", "## Slices\n\n- 2 3-4: b/**\n\n## Log\n", 1))
	if editRefusal(t, repo, "Edit", filepath.Join(repo, "main.go")) == "" {
		t.Fatal("a plan that gained ## Slices lines passed the gate without a new approval")
	}
}
