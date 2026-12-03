package claude

import (
	"os"
	"path/filepath"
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
