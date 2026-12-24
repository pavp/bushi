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

// Observation is one reading of the context usage, as the zone log records it.
type Observation struct {
	Time    time.Time `json:"time"`
	Session string    `json:"session"`
	Used    int       `json:"used"`
	Window  Window    `json:"window"`
	Zone    Zone      `json:"zone"`
	Changed bool      `json:"changed"`
	// Denied is the reason a launch was denied in this zone; such lines record no reading.
	Denied string `json:"denied,omitempty"`
}

// Reading is a recorded zone with the usage and window that put the session there.
type Reading struct {
	Zone   Zone
	Used   int
	Window int
	// Told is set when TellUser already gave the reading to the user.
	Told bool
}

type state struct {
	Zone    Zone      `json:"zone"`
	Since   time.Time `json:"since"`
	Used    int       `json:"used"`
	Window  int       `json:"window"`
	Pending bool      `json:"pending"`
	Told    bool      `json:"told,omitempty"`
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
		// A session's first reading in the normal zone is no news to deliver, and elevated asks nothing of the session.
		pending := (ok || o.Zone != Normal) && o.Zone != Elevated
		if err := save(path, state{Zone: o.Zone, Since: o.Time, Used: o.Used, Window: o.Window.Tokens, Pending: pending}); err != nil {
			return false, err
		}
	}
	return o.Changed, appendLog(LogPath(configDir), o)
}

// TakePending returns the session's undelivered zone change and marks it delivered.
func TakePending(configDir, session string) (Reading, bool) {
	return take(configDir, session, func(st *state) bool {
		pending := st.Pending
		st.Pending = false
		return pending
	})
}

// TellUser returns the session's undelivered zone change the user was not told yet and marks it told; it
// stays pending for the model.
func TellUser(configDir, session string) (Reading, bool) {
	return take(configDir, session, func(st *state) bool {
		untold := st.Pending && !st.Told
		st.Told = true
		return untold
	})
}

// take returns the session's reading when mark, which records the delivery, reports there is one to deliver.
func take(configDir, session string, mark func(*state) bool) (Reading, bool) {
	path, err := statePath(configDir, session)
	if err != nil {
		return Reading{}, false
	}
	st, ok := readState(path)
	r := Reading{Zone: st.Zone, Used: st.Used, Window: st.Window, Told: st.Told}
	// A change that cannot be marked delivered stays unsaid, so it is not repeated at every boundary.
	if !ok || !mark(&st) || save(path, st) != nil {
		return Reading{}, false
	}
	return r, true
}

// Reset drops the session's reading, so the next one is recorded afresh.
func Reset(configDir, session string) error {
	path, err := statePath(configDir, session)
	if err != nil {
		return err
	}
	if err := os.Remove(path); !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	return nil
}

// LogDenial appends a launch the hooks denied to the zone log, so the zone floors can be calibrated.
func LogDenial(configDir string, o Observation) error {
	path := LogPath(configDir)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return appendLog(path, o)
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
