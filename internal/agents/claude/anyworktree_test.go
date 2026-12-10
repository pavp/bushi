package claude

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/taskdoc"
)

// linkedWorktreeWithoutDocument is an approved plan in the main checkout and a linked worktree on its slice
// branch that never received the task document.
func linkedWorktreeWithoutDocument(t *testing.T) (repo, doc, wt string) {
	t.Helper()
	repo, doc = gateRepo(t, "")
	approve(t, repo, doc, "stacked", approvedReply)
	wt = filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/x-2-two", wt, "feat/x")
	return repo, doc, wt
}

func TestSessionStartInALinkedWorktreeAnnouncesTheMainCheckoutsDocument(t *testing.T) {
	repo, doc, wt := linkedWorktreeWithoutDocument(t)
	src, err := os.ReadFile(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := taskdoc.Backup(repo, doc, src); err != nil {
		t.Fatal(err)
	}
	got := runSessionStart(t, map[string]any{"cwd": wt, "session_id": "s2", "source": "startup"})
	if !strings.Contains(got, "Active task document for branch feat/x-2-two: "+realPath(doc)) {
		t.Errorf("announcement lacks the main checkout's document:\n%s", got)
	}
	if strings.Contains(got, "is missing") {
		t.Errorf("a document living in another worktree is reported missing:\n%s", got)
	}
}

func TestSessionStartInALinkedWorktreeWithItsOwnCopyAnnouncesOnlyThatCopy(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", approvedReply)
	commitGateDoc(t, repo)
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/x-2-two", wt, "feat/x")
	got := runSessionStart(t, map[string]any{"cwd": wt, "session_id": "s2", "source": "startup"})
	if strings.Count(got, "Active task document") != 1 || !strings.Contains(got, filepath.Join(wt, ".bushi", "tasks", "x.md")) {
		t.Errorf("want only the worktree's own copy:\n%s", got)
	}
}

func TestSessionStartOnABranchBornFromTheTaskBranchAnnouncesItsDocument(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", approvedReply)
	gitIn(t, repo, "switch", "-q", "-c", "other")
	got := runSessionStart(t, map[string]any{"cwd": repo, "session_id": "s2", "source": "startup"})
	if !strings.Contains(got, "Active task document for branch other: "+realPath(doc)) {
		t.Errorf("born branch:\n%s", got)
	}
	gitIn(t, repo, "switch", "-q", "--detach", "HEAD")
	if got := runSessionStart(t, map[string]any{"cwd": repo, "session_id": "s3", "source": "startup"}); strings.Contains(got, "Active task document") {
		t.Errorf("detached HEAD announced a document:\n%s", got)
	}
}

func TestPreCompactInALinkedWorktreeKeepsTheMainCheckoutsDocument(t *testing.T) {
	_, doc, wt := linkedWorktreeWithoutDocument(t)
	got := runPreCompact(t, map[string]any{"cwd": wt, "session_id": "s2", "trigger": "auto"})
	if !strings.Contains(got, "the task document "+realPath(doc)) || !strings.Contains(got, "T1") {
		t.Errorf("PreCompact in a linked worktree:\n%s", got)
	}
}

func TestTheCommitHookMeasuresASliceInALinkedWorktreeAgainstTheMainCheckoutsDocument(t *testing.T) {
	_, doc, wt := linkedWorktreeWithoutDocument(t)
	stage(t, wt, "a.go", strings.Repeat("x\n", 410))
	got := runPreToolUseBash(t, wt, `echo "Risk: none" && git commit -m "feat: a"`, "")
	for _, want := range []string{"410 changed lines", "budget of 400", realPath(doc), "bushi-slice-diff"} {
		if !strings.Contains(got, want) {
			t.Errorf("reason lacks %q: %q", want, got)
		}
	}
}

func TestTheSizeReportInALinkedWorktreeNamesTheMainCheckoutsDocument(t *testing.T) {
	_, doc, wt := linkedWorktreeWithoutDocument(t)
	stage(t, wt, "a.go", strings.Repeat("x\n", 410))
	recordPreCheck(wt, false)
	gitIn(t, wt, "commit", "-q", "-m", "feat: a")
	got := runSizeHook(t, map[string]any{"cwd": wt, "tool_name": "Bash", "tool_input": map[string]any{"command": "git commit -m a"}})
	for _, want := range []string{"410 changed lines", "budget of 400", realPath(doc)} {
		if !strings.Contains(got, want) {
			t.Errorf("report lacks %q: %q", want, got)
		}
	}
}

// The default-branch check stays with the checkout's own documents: open work held in another worktree
// does not refuse a commit on the default branch.
func TestACommitOnTheDefaultBranchIgnoresOpenWorkInAnotherWorktree(t *testing.T) {
	repo, doc, wt := linkedWorktreeWithoutDocument(t)
	wdoc := filepath.Join(wt, ".bushi", "tasks", "x.md")
	src, err := os.ReadFile(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(wdoc), 0o755); err != nil {
		t.Fatal(err)
	}
	writeGateDocFrom(t, wt, wdoc, string(src))
	if err := os.Remove(doc); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "switch", "-q", "main")
	stage(t, repo, "b.go", "x\n")
	if got := runPreToolUseBash(t, repo, `echo "Risk: none" && git commit -m "feat: b"`, ""); got != "" {
		t.Errorf("commit on main refused for another worktree's work: %q", got)
	}
}

// slicedWorktree is linkedWorktreeWithoutDocument with a CI change committed on the task branch before the
// document's base-commit, which then points past it.
func slicedWorktree(t *testing.T) (wt, base string) {
	t.Helper()
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", approvedReply)
	if err := os.MkdirAll(filepath.Join(repo, ".github", "workflows"), 0o755); err != nil {
		t.Fatal(err)
	}
	stage(t, repo, ".github/workflows/ci.yml", "on: push\n")
	gitIn(t, repo, "commit", "-q", "-m", "ci: add workflow")
	base = shortRef(t, repo, "HEAD")
	src, err := os.ReadFile(doc)
	if err != nil {
		t.Fatal(err)
	}
	moved := regexp.MustCompile(`(?m)^base-commit: .*$`).ReplaceAllString(string(src), "base-commit: "+base)
	if err := os.WriteFile(doc, []byte(moved), 0o644); err != nil {
		t.Fatal(err)
	}
	wt = filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/x-2-two", wt, "feat/x")
	return wt, base
}

func TestStopInALinkedWorktreeMeasuresFromTheTaskDocumentsBaseCommit(t *testing.T) {
	wt, _ := slicedWorktree(t)
	runSessionStart(t, map[string]any{"session_id": "s9", "cwd": wt, "source": "startup"})
	if err := os.WriteFile(filepath.Join(wt, "a.go"), []byte("package a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := runStop(t, map[string]any{"session_id": "s9", "cwd": wt, "last_assistant_message": "Fixed it; Risk: none, nothing shared.", "stop_hook_active": false})
	if got.Decision != "" || got.SystemMessage != "" {
		t.Errorf("work before the task's base-commit was checked: %+v", got)
	}
}

func TestVerifierCoverageInALinkedWorktreeStartsAtTheTaskDocumentsBaseCommit(t *testing.T) {
	wt, base := slicedWorktree(t)
	if boundary, _, _ := unverified(wt, verifierState{}, "HEAD"); boundary != base {
		t.Errorf("boundary %q, want the document's base-commit %q", boundary, base)
	}
}

func TestSessionStartInALinkedWorktreeFindsASlicelessDocumentInTheMainCheckout(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	doc := putDoc(t, repo, "x", "---\ntask: x\nbranch: feat/x\nbase: main\nslices:\n---\n")
	putDoc(t, repo, "y", "---\ntask: y\nbranch: feat/y\nbase: main\nslices:\n---\n")
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/x-2-two", wt, "feat/x")
	got := runSessionStart(t, map[string]any{"cwd": wt, "session_id": "s2", "source": "startup"})
	if !strings.Contains(got, "Active task document for branch feat/x-2-two: "+realPath(doc)) || strings.Contains(got, "y.md") {
		t.Errorf("want only the main checkout's slice-less document for the branch:\n%s", got)
	}
	other := filepath.Join(t.TempDir(), "other")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/z", other, "main")
	if got := runSessionStart(t, map[string]any{"cwd": other, "session_id": "s3", "source": "startup"}); strings.Contains(got, "Active task document") {
		t.Errorf("a branch no document owns announced one:\n%s", got)
	}
}
