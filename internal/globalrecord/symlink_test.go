package globalrecord

import (
	"os"
	"path/filepath"
	"testing"
)

func TestADirectoryReachedThroughASymlinkIsRecordedOnce(t *testing.T) {
	real := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(link, "config")
	r := New()
	if !r.Add(dir, "claude-code") {
		t.Fatal("first Add reported no change")
	}
	if err := os.Mkdir(filepath.Join(real, "config"), 0o700); err != nil {
		t.Fatal(err)
	}
	resolvedDir, err := filepath.EvalSymlinks(filepath.Join(real, "config"))
	if err != nil {
		t.Fatal(err)
	}
	r.Add(filepath.Join(real, "config"), "claude-code")
	if len(r.Installs) != 1 || r.Installs[0].ConfigDir != resolvedDir {
		t.Errorf("installs = %+v, want only %s", r.Installs, resolvedDir)
	}
	if r.Add(dir, "claude-code") {
		t.Error("the symlinked path changed the record again")
	}
	if !r.Has(dir) || !r.Remove(filepath.Join(real, "config")) || len(r.Installs) != 0 {
		t.Errorf("Has/Remove across the symlink failed: %+v", r.Installs)
	}
}
