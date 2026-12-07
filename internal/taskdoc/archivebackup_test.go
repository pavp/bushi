package taskdoc

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func backedUpDoc(t *testing.T, repo, name, branch string) (doc, copyPath string) {
	t.Helper()
	doc = filepath.Join(repo, Dir, name+".md")
	src := []byte("---\ntask: " + name + "\nbranch: " + branch + "\n---\n")
	if err := Backup(repo, doc, src); err != nil {
		t.Fatal(err)
	}
	copyPath, _ = BackupPath(repo, doc)
	return doc, copyPath
}

func TestArchiveBackupMovesTheCopyIntoTheArchiveFolder(t *testing.T) {
	repo := repoOnFeature(t, "feat/x")
	doc, copyPath := backedUpDoc(t, repo, "x", "feat/x")
	want, _ := os.ReadFile(copyPath)
	moved, err := ArchiveBackup(repo, doc)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasSuffix(moved, filepath.Join(".git", "bushi", "tasks", "archive", "x", "task.md")) {
		t.Errorf("moved to %s, want under the git common dir's archive folder", moved)
	}
	if got, _ := os.ReadFile(moved); string(got) != string(want) {
		t.Errorf("archived copy = %q, want %q", got, want)
	}
	if _, err := os.Stat(copyPath); !os.IsNotExist(err) {
		t.Errorf("the live copy is still there: %v", err)
	}
	if m := MissingWithCopy(repo, "feat/x"); len(m) != 0 {
		t.Errorf("MissingWithCopy still reports the archived copy: %+v", m)
	}
}

func TestArchiveBackupLeavesOtherCopiesAlone(t *testing.T) {
	repo := repoOnFeature(t, "feat/y")
	_, _ = backedUpDoc(t, repo, "x", "feat/x")
	doc, copyPath := backedUpDoc(t, repo, "y", "feat/y")
	if _, err := ArchiveBackup(repo, doc); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(filepath.Dir(copyPath), "x.md")
	if _, err := os.Stat(other); err != nil {
		t.Errorf("another document's copy was touched: %v", err)
	}
	if m := MissingWithCopy(repo, "feat/x"); len(m) != 1 || m[0].Copy != other {
		t.Errorf("MissingWithCopy for the other document = %+v", m)
	}
}

func TestArchiveBackupWithoutACopyIsNotAnError(t *testing.T) {
	repo := repoOnFeature(t, "feat/x")
	moved, err := ArchiveBackup(repo, filepath.Join(repo, Dir, "x.md"))
	if err != nil || moved != "" {
		t.Errorf("ArchiveBackup = %q, %v", moved, err)
	}
}
