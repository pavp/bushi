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
	if _, err := os.Stat(p); errors.Is(err, fs.ErrNotExist) {
		entries, _ := os.ReadDir(filepath.Dir(p))
		for _, e := range entries {
			if info, err := e.Info(); err == nil && now.Sub(info.ModTime()) > keep {
				_ = os.Remove(filepath.Join(filepath.Dir(p), e.Name()))
			}
		}
	}
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	_, err = atomicfile.Write(p, []byte(value), 0o644)
	return err
}
