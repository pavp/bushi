package selfupdate

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func installed(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "bushi")
	if err := os.WriteFile(p, []byte("old"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func ok(string) error { return nil }

func TestReplaceWritesANewInodeWithTheNewBytes(t *testing.T) {
	p := installed(t)
	before, _ := os.Stat(p)
	if err := Replace(p, []byte("new"), ok); err != nil {
		t.Fatal(err)
	}
	after, err := os.Stat(p)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(p); string(got) != "new" {
		t.Errorf("content = %q, want new", got)
	}
	if os.SameFile(before, after) {
		t.Error("the binary was modified in place; macOS kills an arm64 binary changed in place")
	}
	if after.Mode().Perm() != 0o755 {
		t.Errorf("mode = %v, want 0755", after.Mode().Perm())
	}
	if _, err := os.Stat(p + ".new"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("staged file left behind: %v", err)
	}
}

func TestReplaceFollowsTheSymlinkAndKeepsIt(t *testing.T) {
	real := installed(t)
	link := filepath.Join(t.TempDir(), "bushi")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	if err := Replace(link, []byte("new"), ok); err != nil {
		t.Fatal(err)
	}
	if info, _ := os.Lstat(link); info.Mode()&os.ModeSymlink == 0 {
		t.Error("the symlink was replaced by a file")
	}
	if got, _ := os.ReadFile(real); string(got) != "new" {
		t.Errorf("target content = %q, want new", got)
	}
}

func TestReplaceCleansAStaleStagedFile(t *testing.T) {
	p := installed(t)
	if err := os.WriteFile(p+".new", []byte("stale"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Replace(p, []byte("new"), ok); err != nil {
		t.Fatal(err)
	}
	if got, _ := os.ReadFile(p); string(got) != "new" {
		t.Errorf("content = %q, want new", got)
	}
}

func TestReplaceKeepsTheOldBinaryWhenTheNewOneFailsItsCheck(t *testing.T) {
	p := installed(t)
	var checked string
	err := Replace(p, []byte("broken"), func(staged string) error {
		checked = staged
		return errors.New("does not run")
	})
	if err == nil {
		t.Fatal("Replace accepted a binary that failed its check")
	}
	if real, _ := filepath.EvalSymlinks(p); checked != real+".new" {
		t.Errorf("checked %q, want the staged file %q", checked, real+".new")
	}
	if got, _ := os.ReadFile(p); string(got) != "old" {
		t.Errorf("content = %q, want old", got)
	}
	if _, err := os.Stat(p + ".new"); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("staged file left behind: %v", err)
	}
}

func TestReplaceFailsWithoutTouchingAnUnwritableDirectory(t *testing.T) {
	p := installed(t)
	dir := filepath.Dir(p)
	os.Chmod(dir, 0o555)
	t.Cleanup(func() { os.Chmod(dir, 0o755) })
	if err := Replace(p, []byte("new"), ok); err == nil {
		t.Fatal("Replace succeeded in a read-only directory")
	}
	if got, _ := os.ReadFile(p); string(got) != "old" {
		t.Errorf("content = %q, want old", got)
	}
}

func TestReplaceFailureDoesNotNameBushi(t *testing.T) {
	err := Replace(installed(t), []byte("broken"), func(string) error { return errors.New("exit 1") })
	if err == nil || err.Error() != "the new binary does not run (exit 1); the current one is kept" {
		t.Errorf("err = %v", err)
	}
}
