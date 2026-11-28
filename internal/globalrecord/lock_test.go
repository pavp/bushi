package globalrecord

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestLockIsExclusiveAndReleased(t *testing.T) {
	dir := filepath.Join(t.TempDir(), ".bushi")
	release, err := Lock(dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(filepath.Join(dir, "lock"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("lock file = %v, %v; want mode 600", info, err)
	}
	if _, err := Lock(dir, 0); !errors.Is(err, ErrLocked) {
		t.Errorf("second lock err = %v, want ErrLocked", err)
	}
	release()
	again, err := Lock(dir, 0)
	if err != nil {
		t.Fatalf("lock after release: %v", err)
	}
	again()
}

func TestLockWaitsForARelease(t *testing.T) {
	dir := t.TempDir()
	release, err := Lock(dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	time.AfterFunc(100*time.Millisecond, release)
	second, err := Lock(dir, 2*time.Second)
	if err != nil {
		t.Fatalf("waiting lock: %v", err)
	}
	second()
}

func TestSaveLeavesTheLockFileInPlace(t *testing.T) {
	dir := t.TempDir()
	release, err := Lock(dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	before, _ := os.Stat(filepath.Join(dir, "lock"))
	if err := Save(dir, New()); err != nil {
		t.Fatal(err)
	}
	after, _ := os.Stat(filepath.Join(dir, "lock"))
	if !os.SameFile(before, after) {
		t.Error("Save replaced the lock file")
	}
	if _, err := Lock(dir, 0); !errors.Is(err, ErrLocked) {
		t.Errorf("lock lost after Save: %v", err)
	}
}

func TestPruneDropsInstallsWithoutAManifest(t *testing.T) {
	r := New()
	r.Add("/c/live", "claude-code")
	r.Add("/c/gone", "claude-code")
	r.Add("/c/also-gone", "claude-code")
	dropped := r.Prune(func(dir string) bool { return dir == "/c/live" })
	if len(dropped) != 2 || dropped[0].ConfigDir != "/c/gone" || dropped[1].ConfigDir != "/c/also-gone" {
		t.Errorf("dropped = %+v", dropped)
	}
	if len(r.Installs) != 1 || r.Installs[0].ConfigDir != "/c/live" {
		t.Errorf("installs = %+v", r.Installs)
	}
	if len(r.Prune(func(string) bool { return true })) != 0 {
		t.Error("prune of live installs dropped something")
	}
}
