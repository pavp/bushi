package globalrecord

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"syscall"
	"testing"
)

func TestInheritableLockSurvivesIntoAChildProcess(t *testing.T) {
	dir := t.TempDir()
	f, release, err := LockHandle(dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if err := Inherit(f); err != nil {
		t.Fatal(err)
	}
	flags, _, errno := syscall.Syscall(syscall.SYS_FCNTL, f.Fd(), syscall.F_GETFD, 0)
	if errno != 0 || flags&syscall.FD_CLOEXEC != 0 {
		t.Fatalf("lock fd is close-on-exec (flags %d, errno %v)", flags, errno)
	}
	cmd := exec.Command(os.Args[0], "-test.run=TestAdoptHelper")
	cmd.ExtraFiles = []*os.File{f}
	cmd.Env = append(os.Environ(), "BUSHI_ADOPT_HELPER=1", "BUSHI_ADOPT_DIR="+dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("child could not adopt the lock: %v\n%s", err, out)
	}
	if _, err := Lock(dir, 0); !errors.Is(err, ErrLocked) {
		t.Errorf("lock free while the parent holds it: %v", err)
	}
}

// TestAdoptHelper runs only as the child of TestInheritableLockSurvivesIntoAChildProcess, with the lock as fd 3.
func TestAdoptHelper(t *testing.T) {
	if os.Getenv("BUSHI_ADOPT_HELPER") != "1" {
		t.Skip("helper process")
	}
	dir := os.Getenv("BUSHI_ADOPT_DIR")
	if _, err := Adopt(dir, 3); err != nil {
		fmt.Println(err)
		os.Exit(1)
	}
	if _, err := Lock(dir, 0); !errors.Is(err, ErrLocked) {
		fmt.Println("an independent lock succeeded in the child:", err)
		os.Exit(1)
	}
}

func TestAdoptRefusesAnotherFile(t *testing.T) {
	dir := t.TempDir()
	other, err := os.Create(filepath.Join(t.TempDir(), "lock"))
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if _, err := Adopt(dir, other.Fd()); err == nil {
		t.Error("Adopt accepted a descriptor that is not the global lock")
	}
}

func closeOnExec(t *testing.T, fd uintptr) bool {
	t.Helper()
	flags, _, errno := syscall.Syscall(syscall.SYS_FCNTL, fd, syscall.F_GETFD, 0)
	if errno != 0 {
		t.Fatal(errno)
	}
	return flags&syscall.FD_CLOEXEC != 0
}

func TestLockedDescriptorIsCloseOnExec(t *testing.T) {
	f, release, err := LockHandle(t.TempDir(), 0)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if !closeOnExec(t, f.Fd()) {
		t.Error("child processes run while the lock is held would inherit it")
	}
}

func TestAdoptMakesTheDescriptorCloseOnExec(t *testing.T) {
	dir := t.TempDir()
	f, release, err := LockHandle(dir, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	dup, err := syscall.Dup(int(f.Fd()))
	if err != nil {
		t.Fatal(err)
	}
	adopted, err := Adopt(dir, uintptr(dup))
	if err != nil {
		t.Fatal(err)
	}
	defer adopted()
	if !closeOnExec(t, uintptr(dup)) {
		t.Error("the adopted lock descriptor would leak into child processes")
	}
}
