package zones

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

var plainName = regexp.MustCompile(`^[A-Za-z0-9_-]+$`)

// Observation is one PostToolBatch reading, as the zone log records it.
type Observation struct {
	Time    time.Time `json:"time"`
	Session string    `json:"session"`
	Used    int       `json:"used"`
	Window  Window    `json:"window"`
	Zone    Zone      `json:"zone"`
	Changed bool      `json:"changed"`
}

type state struct {
	Zone  Zone      `json:"zone"`
	Since time.Time `json:"since"`
}

const (
	keep       = 7 * 24 * time.Hour
	maxLogSize = 4 << 20
)

func statePath(configDir, session string) (string, error) {
	if !plainName.MatchString(session) {
		return "", fmt.Errorf("session id %q is not a plain name", session)
	}
	return filepath.Join(configDir, "bushi", "zones", session+".json"), nil
}

// LogPath is the zone log: one JSON line per observation, with one rotated copy.
func LogPath(configDir string) string { return filepath.Join(configDir, "bushi", "zones.log") }

// Current returns the session's last recorded zone; ok is false when none is readable.
func Current(configDir, session string) (Zone, bool) {
	path, err := statePath(configDir, session)
	if err != nil {
		return "", false
	}
	st, ok := readState(path)
	return st.Zone, ok
}

func readState(path string) (state, bool) {
	var st state
	data, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(data, &st) != nil || st.Zone == "" {
		return state{}, false
	}
	return st, true
}

// Record appends o to the zone log and stores its zone when it differs from the session's last one,
// reporting whether it did. An unreadable state counts as none, so the zone is recorded afresh.
func Record(configDir string, o Observation) (bool, error) {
	path, err := statePath(configDir, o.Session)
	if err != nil {
		return false, err
	}
	st, ok := readState(path)
	if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
		prune(filepath.Dir(path), o.Time)
	}
	o.Changed = !ok || st.Zone != o.Zone
	if o.Changed {
		if err := save(path, state{Zone: o.Zone, Since: o.Time}); err != nil {
			return false, err
		}
	}
	return o.Changed, appendLog(LogPath(configDir), o)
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

func appendLog(path string, o Observation) error {
	line, err := json.Marshal(o)
	if err != nil {
		return err
	}
	if info, err := os.Stat(path); err == nil && info.Size() > maxLogSize {
		_ = os.Rename(path, path+".1")
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = f.Write(append(line, '\n'))
	return errors.Join(err, f.Close())
}
