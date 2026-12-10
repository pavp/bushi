package claude

// Regression tests for finding a task document without slices in another worktree.

import (
	"os"
	"os/exec"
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

func TestASlicelessLookupPrefersTheDocumentWhoseBranchIsCheckedOut(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/q")
	stale := putDoc(t, repo, "stale", "---\ntask: stale\nbranch: feat/x\nbase: main\nslices:\n---\n")
	w2 := filepath.Join(t.TempDir(), "w2")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/x", w2, "main")
	doc := putDoc(t, w2, "x", "---\ntask: x\nbranch: feat/x\nbase: main\nslices:\n---\n")
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/x-2-two", wt, "feat/x")
	if got := branchDocuments(wt, "feat/x-2-two"); !slices.Equal(got, []string{realPath(doc)}) {
		t.Errorf("docs %v, want only the document of the worktree on feat/x", got)
	}
	got := runSessionStart(t, map[string]any{"cwd": wt, "session_id": "s", "source": "startup"})
	if strings.Count(got, "Active task document") != 1 || !strings.Contains(got, realPath(doc)) || !strings.Contains(got, "ignored: "+realPath(stale)) {
		t.Errorf("announcement:\n%s", got)
	}
}

func TestASlicelessLookupSkipsTheDefaultBranchAndADocumentsBase(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/q")
	w2 := filepath.Join(t.TempDir(), "w2")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/w", w2, "main")
	putDoc(t, w2, "m", "---\ntask: m\nbranch: main\nbase: main\nbase-commit: abc1234\nslices:\n---\n")
	putDoc(t, w2, "x", "---\ntask: x\nbranch: feat/x\nbase: feat/x-2-two\nslices:\n---\n")
	gitIn(t, repo, "switch", "-q", "main")
	if got := branchDocuments(repo, "main"); len(got) != 0 {
		t.Errorf("the default branch got %v", got)
	}
	if got := runSessionStart(t, map[string]any{"cwd": repo, "session_id": "s", "source": "startup"}); strings.Contains(got, "Active task document") {
		t.Errorf("the default branch announced a document:\n%s", got)
	}
	if got := taskBase(repo); got == "abc1234" {
		t.Errorf("the default branch took a stray document's base-commit")
	}
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/x-2-two", wt, "main")
	if got := branchDocuments(wt, "feat/x-2-two"); len(got) != 0 {
		t.Errorf("a document whose base is the branch got %v", got)
	}
}

func TestASlicelessDocumentInAnotherWorktreeGivesTheBranchItsBaseAndBudget(t *testing.T) {
	repo, _ := slicelessRepo(t)
	base := shortRef(t, repo, "HEAD")
	putDoc(t, repo, "x", "---\ntask: x\nbranch: feat/x\nbase: main\nbase-commit: "+base+"\nbudget: 5\nslices:\n---\n")
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/x-2-two", wt, "feat/x")
	if got := taskBase(wt); got != base {
		t.Errorf("base %q, want the document's base-commit %q", got, base)
	}
	stage(t, wt, "a.go", strings.Repeat("x\n", 10))
	if got := runPreToolUseBash(t, wt, `echo "Risk: none" && git commit -m "feat: a"`, ""); !strings.Contains(got, "budget of 5") {
		t.Errorf("commit over the document's budget: %q", got)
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

// repoWithDefault is a repository whose default branch is def, checked out on branch.
func repoWithDefault(t *testing.T, def, branch string) string {
	t.Helper()
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "-q", "-b", def}, {"-c", "user.email=t@e", "-c", "user.name=t", "commit", "-q", "--allow-empty", "-m", "a"}, {"switch", "-q", "-c", branch}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	return dir
}

// Default branch alone (base differs) must not take another worktree's document.
func TestALookupDefaultBranchMainAloneGetsNone(t *testing.T) {
	withBushiConfig(t)
	repo := repoWithDefault(t, "main", "feat/q")
	w2 := filepath.Join(t.TempDir(), "w2")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/w", w2, "main")
	putDoc(t, w2, "m", "---\ntask: m\nbranch: main\nbase: develop\nslices:\n---\n")
	gitIn(t, repo, "switch", "-q", "main")
	if got := branchDocuments(repo, "main"); len(got) != 0 {
		t.Errorf("main got %v", got)
	}
}

// Default branch resolved by the master fallback.
func TestALookupDefaultBranchMasterGetsNone(t *testing.T) {
	withBushiConfig(t)
	repo := repoWithDefault(t, "master", "feat/q")
	w2 := filepath.Join(t.TempDir(), "w2")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/w", w2, "master")
	putDoc(t, w2, "m", "---\ntask: m\nbranch: master\nbase: develop\nslices:\n---\n")
	gitIn(t, repo, "switch", "-q", "master")
	if got := branchDocuments(repo, "master"); len(got) != 0 {
		t.Errorf("master got %v", got)
	}
}

// Base rule alone on a non-default branch.
func TestALookupBaseEqualsBranchSkipped(t *testing.T) {
	withBushiConfig(t)
	repo := repoWithDefault(t, "main", "feat/q")
	putDoc(t, repo, "x", "---\ntask: x\nbranch: feat/x\nbase: feat/x-3-c\nslices:\n---\n")
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/x-3-c", wt, "main")
	if got := branchDocuments(wt, "feat/x-3-c"); len(got) != 0 {
		t.Errorf("base==branch got %v", got)
	}
	w4 := filepath.Join(t.TempDir(), "w4")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/x-4-d", w4, "main")
	if got := branchDocuments(w4, "feat/x-4-d"); len(got) != 1 {
		t.Errorf("other slice branch should still find it, got %v", got)
	}
}

// Neither checkout has feat/x: the first in porcelain order (main checkout) wins, exactly one doc.
func TestALookupFirstInPorcelainOrder(t *testing.T) {
	withBushiConfig(t)
	repo := repoWithDefault(t, "main", "feat/q")
	a := putDoc(t, repo, "a", "---\ntask: a\nbranch: feat/x\nbase: main\nslices:\n---\n")
	w2 := filepath.Join(t.TempDir(), "w2")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/r", w2, "main")
	putDoc(t, w2, "b", "---\ntask: b\nbranch: feat/x\nbase: main\nslices:\n---\n")
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/x-2-two", wt, "main")
	got := branchDocuments(wt, "feat/x-2-two")
	if len(got) != 1 || got[0] != realPath(a) {
		t.Errorf("want only %s, got %v", realPath(a), got)
	}
}

// Own document wins over other worktrees' documents.
func TestALookupOwnWinsOverOthers(t *testing.T) {
	withBushiConfig(t)
	repo := repoWithDefault(t, "main", "feat/q")
	putDoc(t, repo, "a", "---\ntask: a\nbranch: feat/x\nbase: main\nslices:\n---\n")
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/x-2-two", wt, "main")
	own := putDoc(t, wt, "own", "---\ntask: own\nbranch: feat/x\nbase: main\nslices:\n---\n")
	got := branchDocuments(wt, "feat/x-2-two")
	if len(got) != 1 || realPath(got[0]) != realPath(own) {
		t.Errorf("want own, got %v", got)
	}
}

func TestALookupIgnoredWarningNamesAllOthers(t *testing.T) {
	withBushiConfig(t)
	repo := repoWithDefault(t, "main", "feat/q")
	a := putDoc(t, repo, "a", "---\ntask: a\nbranch: feat/x\nbase: main\nslices:\n---\n")
	w2 := filepath.Join(t.TempDir(), "w2")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/r", w2, "main")
	b := putDoc(t, w2, "b", "---\ntask: b\nbranch: feat/x\nbase: main\nslices:\n---\n")
	c := putDoc(t, w2, "c", "---\ntask: c\nbranch: feat/x\nbase: main\nslices:\n---\n")
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/x-2-two", wt, "main")
	got := runSessionStart(t, map[string]any{"cwd": wt, "session_id": "s", "source": "startup"})
	if strings.Count(got, "Active task document") != 1 || !strings.Contains(got, realPath(a)) ||
		!strings.Contains(got, "ignored: "+realPath(b)+", "+realPath(c)) || strings.Count(got, "ignored:") != 1 {
		t.Errorf("announcement:\n%s", got)
	}
}

func TestALookupNoIgnoredWarningWhenOwnWins(t *testing.T) {
	withBushiConfig(t)
	repo := repoWithDefault(t, "main", "feat/q")
	putDoc(t, repo, "a", "---\ntask: a\nbranch: feat/x\nbase: main\nslices:\n---\n")
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/x-2-two", wt, "main")
	putDoc(t, wt, "own", "---\ntask: own\nbranch: feat/x\nbase: main\nslices:\n---\n")
	if got := runSessionStart(t, map[string]any{"cwd": wt, "session_id": "s", "source": "startup"}); strings.Contains(got, "ignored:") {
		t.Errorf("announcement:\n%s", got)
	}
}
