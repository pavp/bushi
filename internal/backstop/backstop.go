// Package backstop warns once each time a session's context usage crosses the backstop threshold.
package backstop

import (
	"encoding/json"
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

var sessionID = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

type state struct {
	Warned bool `json:"warned"`
}

func file(configDir, session string) (string, error) {
	if !sessionID.MatchString(session) {
		return "", fmt.Errorf("session id %q is not a plain name", session)
	}
	return filepath.Join(configDir, "bushi", "backstop", session+".json"), nil
}

// Observe reports whether tokens just crossed thresholdK thousand: once per crossing, re-armed when
// usage drops below it. A new session's first state also prunes states untouched for a week.
func Observe(configDir, session string, tokens, thresholdK int, now time.Time) (bool, error) {
	path, err := file(configDir, session)
	if err != nil {
		return false, err
	}
	var st state
	data, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		prune(filepath.Dir(path), now)
	case err != nil:
		return false, err
	default:
		_ = json.Unmarshal(data, &st)
	}
	over := tokens >= thresholdK*1000
	warn := over && !st.Warned
	if over == st.Warned && err == nil {
		return false, nil
	}
	return warn, save(path, state{Warned: over})
}

// Rearm lets the next crossing warn again, after a compaction or clear.
func Rearm(configDir, session string) error {
	path, err := file(configDir, session)
	if err != nil {
		return err
	}
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

func prune(dir string, now time.Time) {
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		if info, err := e.Info(); err == nil && now.Sub(info.ModTime()) > keep {
			_ = os.Remove(filepath.Join(dir, e.Name()))
		}
	}
}

func save(path string, st state) error {
	data, err := json.Marshal(st)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	_, err = atomicfile.Write(path, data, 0o644)
	return err
}
