package risk

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestBaseIsTheEmptyTreeOnlyWhileHEADIsUnborn(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	if got := Base(dir); got != EmptyTree {
		t.Errorf("Base on an unborn HEAD = %q, want the empty tree", got)
	}
	git(t, dir, "commit", "-q", "--allow-empty", "-m", "a")
	out, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	if got := Base(dir); got != strings.TrimSpace(string(out)) {
		t.Errorf("Base after the root commit = %q, want the root commit", got)
	}
}

func TestBaseIsMeasuredFromADefaultBranchOnlyOriginHolds(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "feat/x")
	git(t, dir, "commit", "-q", "--allow-empty", "-m", "a")
	git(t, dir, "update-ref", "refs/remotes/origin/main", "HEAD")
	git(t, dir, "commit", "-q", "--allow-empty", "-m", "b")
	out, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD^").Output()
	if err != nil {
		t.Fatal(err)
	}
	if got := Base(dir); got != strings.TrimSpace(string(out)) {
		t.Errorf("Base = %q, want origin/main's commit", got)
	}
}

func TestBaseReadsTheBranchDocumentUnlessDocumentsAreGiven(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	git(t, dir, "commit", "-q", "--allow-empty", "-m", "a")
	git(t, dir, "switch", "-q", "-c", "feat/x")
	put := func(path, base string) string {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte("---\ntask: x\nbranch: feat/x\nbase: main\nbase-commit: "+base+"\n---\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	put(filepath.Join(dir, ".bushi", "tasks", "x.md"), "abc1234")
	if got := Base(dir); got != "abc1234" {
		t.Errorf("Base without documents = %q, want the branch document's base-commit", got)
	}
	other := put(filepath.Join(t.TempDir(), "x.md"), "def5678")
	if got := Base(dir, other); got != "def5678" {
		t.Errorf("Base with a given document = %q, want its base-commit", got)
	}
	if err := os.RemoveAll(filepath.Join(dir, ".bushi")); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("git", "-C", dir, "rev-parse", "main").Output()
	if err != nil {
		t.Fatal(err)
	}
	if got := Base(dir); got != strings.TrimSpace(string(out)) {
		t.Errorf("Base without any document = %q, want the merge-base with main", got)
	}
}
