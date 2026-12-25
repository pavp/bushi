// Package sessionstate keeps one small value per Claude Code session under the config directory.
package sessionstate

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/pavp/bushi/internal/atomicfile"
)

const keep = 7 * 24 * time.Hour

var plainName = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

func path(configDir, kind, session string) (string, error) {
	if !plainName.MatchString(session) {
		return "", fmt.Errorf("session id %q is not a plain name", session)
	}
	return filepath.Join(configDir, "bushi", kind, session), nil
}

// Get returns the stored value; ok is false when the session has none.
func Get(configDir, kind, session string) (string, bool, error) {
	p, err := path(configDir, kind, session)
	if err != nil {
		return "", false, err
	}
	data, err := os.ReadFile(p)
	if errors.Is(err, fs.ErrNotExist) {
		return "", false, nil
	}
	return string(data), err == nil, err
}

// Put stores value; storing a new session's first value prunes values untouched for a week.
func Put(configDir, kind, session, value string, now time.Time) error {
	p, err := path(configDir, kind, session)
	if err != nil {
		return err
	}
	if err := prepare(p, now); err != nil {
		return err
	}
	_, err = atomicfile.Write(p, []byte(value), 0o644)
	return err
}

// Claim stores an empty value unless the session has one, and reports whether this call stored it: of several
// calls at once, one does.
func Claim(configDir, kind, session string, now time.Time) (bool, error) {
	p, err := path(configDir, kind, session)
	if err != nil {
		return false, err
	}
	if err := prepare(p, now); err != nil {
		return false, err
	}
	f, err := os.OpenFile(p, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, fs.ErrExist) {
		_, _, err = Get(configDir, kind, session)
		return false, err
	}
	if err != nil {
		return false, err
	}
	return true, f.Close()
}

// prepare makes p's directory and, when p is new, prunes the values beside it untouched for a week.
func prepare(p string, now time.Time) error {
	if _, err := os.Stat(p); errors.Is(err, fs.ErrNotExist) {
		entries, _ := os.ReadDir(filepath.Dir(p))
		for _, e := range entries {
			if info, err := e.Info(); err == nil && now.Sub(info.ModTime()) > keep {
				_ = os.Remove(filepath.Join(filepath.Dir(p), e.Name()))
			}
		}
	}
	return os.MkdirAll(filepath.Dir(p), 0o755)
}
