package claude

// Regression tests for finding a task document without slices in another worktree.

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func slicelessRepo(t *testing.T) (repo, doc string) {
	t.Helper()
	withBushiConfig(t)
	repo = repoOnBranch(t, "feat/x")
	doc = putDoc(t, repo, "x", "---\ntask: x\nbranch: feat/x\nbase: main\nbase-commit: BASEC\nslices:\n---\n")
	return repo, doc
}

func gateFileExists(t *testing.T, dir string) bool {
	t.Helper()
	f, _ := planGateFile(dir)
	_, err := os.Stat(f)
	return err == nil
}

func TestASlicelessLookupKeepsTheWorktreesOwnDocument(t *testing.T) {
	repo, _ := slicelessRepo(t)
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/x-2-two", wt, "feat/x")
	own := putDoc(t, wt, "x", "---\ntask: x\nbranch: feat/x\nbase: main\nslices:\n---\n")
	got := branchDocuments(wt, "feat/x-2-two")
	if len(got) != 1 || realPath(got[0]) != realPath(own) {
		t.Errorf("want only own %s, got %v", own, got)
	}
}

func TestASlicelessLookupKeepsThePlanGatesDocument(t *testing.T) {
	repo, doc, wt := linkedWorktreeWithoutDocument(t)
	w3 := filepath.Join(t.TempDir(), "w3")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/q", w3, "main")
	putDoc(t, w3, "stale", "---\ntask: stale\nbranch: feat/x\nbase: main\nslices:\n---\n")
	got := branchDocuments(wt, "feat/x-2-two")
	if len(got) != 1 || got[0] != realPath(doc) {
		t.Errorf("want only gate doc %s, got %v", doc, got)
	}
}

func TestASlicelessLookupFindsNothingForDetachedOrUnownedBranches(t *testing.T) {
	repo, _ := slicelessRepo(t)
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", "--detach", wt, "feat/x")
	if got := branchDocuments(wt, "HEAD"); len(got) != 0 {
		t.Errorf("detached got %v", got)
	}
	if got := runSessionStart(t, map[string]any{"cwd": wt, "session_id": "d", "source": "startup"}); strings.Contains(got, "Active task document") {
		t.Errorf("detached announced: %s", got)
	}
	w2 := filepath.Join(t.TempDir(), "w2")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/xy", w2, "main")
	if got := branchDocuments(w2, "feat/xy"); len(got) != 0 {
		t.Errorf("feat/xy (prefix, not slice) got %v", got)
	}
	w3 := filepath.Join(t.TempDir(), "w3")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "fix/other", w3, "main")
	if got := branchDocuments(w3, "fix/other"); len(got) != 0 {
		t.Errorf("unowned got %v", got)
	}
}

func TestASlicelessLookupWritesNoGateState(t *testing.T) {
	repo, doc := slicelessRepo(t)
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/x-2-two", wt, "feat/x")
	before := gateFileExists(t, repo)
	got := branchDocuments(wt, "feat/x-2-two")
	runSessionStart(t, map[string]any{"cwd": wt, "session_id": "s", "source": "startup"})
	runPreCompact(t, map[string]any{"cwd": wt, "session_id": "s", "trigger": "auto"})
	after := gateFileExists(t, repo)
	if before || after || len(got) != 1 || got[0] != realPath(doc) {
		t.Errorf("docs %v, gate file before %v after %v", got, before, after)
	}
}

func TestASlicelessLookupReturnsOtherWorktreesInWorktreeOrder(t *testing.T) {
	repo, doc := slicelessRepo(t)
	w2 := filepath.Join(t.TempDir(), "w2")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/q", w2, "main")
	d2 := putDoc(t, w2, "x2", "---\ntask: x2\nbranch: feat/x\nbase: main\nslices:\n---\n")
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/x-2-two", wt, "feat/x")
	got := branchDocuments(wt, "feat/x-2-two")
	// Both are returned in worktree order, the main checkout first, so its document is the one used.
	if !slices.Equal(got, []string{realPath(doc), realPath(d2)}) {
		t.Errorf("two other worktrees: %v", got)
	}
}

func TestASlicelessLookupWorksWhileTheGateRecordsAnotherPlan(t *testing.T) {
	repo, _ := gateRepo(t, "")
	approve(t, repo, filepath.Join(repo, ".bushi", "tasks", "x.md"), "stacked", approvedReply)
	gitIn(t, repo, "switch", "-q", "-c", "feat/s", "main")
	sdoc := putDoc(t, repo, "s", "---\ntask: s\nbranch: feat/s\nbase: main\nslices:\n---\n")
	f, _ := planGateFile(repo)
	before, err := os.ReadFile(f)
	if err != nil {
		t.Fatal(err)
	}
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/s-2-b", wt, "feat/s")
	got := branchDocuments(wt, "feat/s-2-b")
	runSessionStart(t, map[string]any{"cwd": wt, "session_id": "s", "source": "startup"})
	after, err := os.ReadFile(f)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0] != realPath(sdoc) || string(before) != string(after) {
		t.Errorf("docs %v, gate state unchanged %v", got, string(before) == string(after))
	}
}
