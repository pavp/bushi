package globalrecord

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"
	"time"
)

var ErrLocked = errors.New("another bushi run holds the global lock; wait for it to finish")

const lockPoll = 50 * time.Millisecond

// Lock takes the user-level lock, waiting up to wait for a holder to release it. Callers that also
// lock a config directory take this one first. The kernel releases it if the process dies.
func Lock(dir string, wait time.Duration) (release func(), err error) {
	f, err := lockFile(dir, wait)
	if err != nil {
		return nil, err
	}
	return unlocker(f), nil
}

// LockInheritable is Lock with a descriptor that survives exec, so bushi upgrade keeps the lock
// while the new binary converges; the new process takes it over with Adopt.
func LockInheritable(dir string, wait time.Duration) (*os.File, func(), error) {
	f, err := lockFile(dir, wait)
	if err != nil {
		return nil, nil, err
	}
	if _, _, errno := syscall.Syscall(syscall.SYS_FCNTL, f.Fd(), syscall.F_SETFD, 0); errno != 0 {
		unlocker(f)()
		return nil, nil, errno
	}
	return f, unlocker(f), nil
}

// Adopt takes over the global lock inherited as descriptor fd; it refuses a descriptor that is not
// dir's lock file or that no longer holds the lock.
func Adopt(dir string, fd uintptr) (release func(), err error) {
	f := os.NewFile(fd, "inherited lock")
	if f == nil {
		return nil, fmt.Errorf("inherited lock descriptor %d is invalid", fd)
	}
	got, err := f.Stat()
	if err != nil {
		return nil, fmt.Errorf("inherited lock descriptor %d: %w", fd, err)
	}
	want, err := os.Stat(filepath.Join(dir, "lock"))
	if err != nil || !os.SameFile(got, want) {
		return nil, fmt.Errorf("inherited descriptor %d is not the global lock in %s", fd, dir)
	}
	if err := syscall.Flock(int(fd), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, ErrLocked
		}
		return nil, err
	}
	return unlocker(f), nil
}

func lockFile(dir string, wait time.Duration) (*os.File, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(filepath.Join(dir, "lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	deadline := time.Now().Add(wait)
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		if err == nil {
			return f, nil
		}
		if !errors.Is(err, syscall.EWOULDBLOCK) {
			f.Close()
			return nil, err
		}
		if !time.Now().Before(deadline) {
			f.Close()
			return nil, ErrLocked
		}
		time.Sleep(lockPoll)
	}
}

func unlocker(f *os.File) func() {
	return func() {
		syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		f.Close()
	}
}
