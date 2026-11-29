package install

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
)

var ErrLocked = errors.New("another bushi run holds the lock for this config directory; wait for it to finish")

// lock takes a non-blocking whole-run lock; the kernel releases it if the process dies.
// created reports whether Bushi's directory did not exist before, so a failed first run can remove it.
func lock(configDir string) (release func(), newDir, newLock bool, err error) {
	dir := filepath.Join(configDir, "bushi")
	if _, statErr := os.Stat(dir); errors.Is(statErr, os.ErrNotExist) {
		newDir = true
	}
	if _, statErr := os.Stat(lockFile(configDir)); errors.Is(statErr, os.ErrNotExist) {
		newLock = true
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, false, false, err
	}
	f, err := os.OpenFile(lockFile(configDir), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, false, false, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, false, false, ErrLocked
		}
		return nil, false, false, err
	}
	return func() {
		syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		f.Close()
	}, newDir, newLock, nil
}

func lockFile(configDir string) string { return filepath.Join(configDir, "bushi", "lock") }
