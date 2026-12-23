package atomicfile

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
)

func TestWriteCreatesFileWithMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "new.json")
	changed, err := Write(path, []byte("{}\n"), 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if !changed {
		t.Error("changed = false for a new file")
	}
	assertFile(t, path, "{}\n", 0o600)
}

func TestAProgramOutsideTestsFlushesToTheDisk(t *testing.T) {
	if out, err := exec.Command("go", "run", "./testdata/sync").CombinedOutput(); err != nil {
		t.Errorf("%v: %s", err, out)
	}
}

func TestWriteFlushesTheFileBeforeItsRenameAndTheDirectoryAfterIt(t *testing.T) {
	old := flush
	defer func() { flush = old }()
	path := filepath.Join(t.TempDir(), "new.json")
	var got []string
	flush = func(f *os.File) error {
		what := "file"
		if f.Name() == filepath.Dir(path) {
			what = "directory"
		}
		if _, err := os.Stat(path); err == nil {
			what += " after the rename"
		}
		got = append(got, what)
		return f.Sync()
	}
	if _, err := Write(path, []byte("{}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if want := []string{"file", "directory after the rename"}; !slices.Equal(got, want) {
		t.Errorf("flushed %q, want %q", got, want)
	}
	assertFile(t, path, "{}\n", 0o600)
}

func TestWriteKeepsExistingMode(t *testing.T) {
	path := filepath.Join(t.TempDir(), "settings.json")
	if err := os.WriteFile(path, []byte("old"), 0o640); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(path, 0o640); err != nil {
		t.Fatal(err)
	}
	if _, err := Write(path, []byte("new"), 0o600); err != nil {
		t.Fatal(err)
	}
	assertFile(t, path, "new", 0o640)
}

func TestWriteSkipsEqualBytes(t *testing.T) {
	path := filepath.Join(t.TempDir(), "same.json")
	if err := os.WriteFile(path, []byte("same"), 0o644); err != nil {
		t.Fatal(err)
	}
	before, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	changed, err := Write(path, []byte("same"), 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if changed {
		t.Error("changed = true for identical content")
	}
	after, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !os.SameFile(before, after) {
		t.Error("file was replaced although its bytes were equal")
	}
}

func TestWriteThroughSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "real.json")
	link := filepath.Join(dir, "link.json")
	if err := os.WriteFile(target, []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if _, err := Write(link, []byte("new"), 0o644); err != nil {
		t.Fatal(err)
	}
	info, err := os.Lstat(link)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode()&os.ModeSymlink == 0 {
		t.Error("symlink was replaced by a regular file")
	}
	assertFile(t, target, "new", 0o600)
}

func TestWriteLeavesNoTempFiles(t *testing.T) {
	dir := t.TempDir()
	if _, err := Write(filepath.Join(dir, "a.json"), []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("directory holds %d entries, want only the written file", len(entries))
	}
}

func TestWriteFailsWhenParentIsMissing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing", "a.json")
	if _, err := Write(path, []byte("x"), 0o600); err == nil {
		t.Fatal("expected an error for a missing parent directory")
	}
}

func assertFile(t *testing.T, path, want string, mode os.FileMode) {
	t.Helper()
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Equal(got, []byte(want)) {
		t.Errorf("content = %q, want %q", got, want)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != mode {
		t.Errorf("mode = %o, want %o", info.Mode().Perm(), mode)
	}
}
