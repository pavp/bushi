package globalrecord

import (
	"errors"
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
			break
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
	return func() {
		syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
		f.Close()
	}, nil
}
