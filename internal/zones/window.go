// Package zones classifies a session's context usage into zones and keeps the last zone per session.
package zones

import (
	"encoding/json"
	"maps"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// EnvWindow is Claude Code's variable for the auto-compact window; it wins over every setting.
const EnvWindow = "CLAUDE_CODE_AUTO_COMPACT_WINDOW"

// Claude Code clamps the auto-compact window to these bounds (model-config docs, 2026-11-29).
const (
	minWindow = 100_000
	maxWindow = 1_000_000
)

type Zone string

const (
	Normal   Zone = "normal"
	Elevated Zone = "elevated"
	High     Zone = "high"
	Critical Zone = "critical"
)

var order = []Zone{Normal, Elevated, High, Critical}

func (z Zone) rank() int {
	for i, o := range order {
		if o == z {
			return i
		}
	}
	return 0
}

// AtLeast reports whether z is as bad as other or worse.
func (z Zone) AtLeast(other Zone) bool { return z.rank() >= other.rank() }

// Defaults to calibrate with the analyzer: shares of the window.
var percentFloors = map[Zone]int{Elevated: 35, High: 55, Critical: 80}

// Limits are what Classify measures used tokens against.
type Limits struct {
	Window int
	// Backstop is the context backstop in tokens. It is zone high's absolute floor and, at two thirds, zone
	// elevated's, because both tell the session to stop editing: a raised backstop must move the zone too.
	Backstop int
}

// Classify returns the worse of the zone by used/window and the zone by absolute used tokens.
func Classify(used int, l Limits) Zone {
	absoluteFloors := map[Zone]int{Elevated: l.Backstop * 2 / 3, High: l.Backstop}
	worst := Normal
	for _, z := range order[1:] {
		byRatio := l.Window > 0 && used*100 >= percentFloors[z]*l.Window
		byAbsolute := absoluteFloors[z] > 0 && used >= absoluteFloors[z]
		if byRatio || byAbsolute {
			worst = z
		}
	}
	return worst
}

type Window struct {
	Tokens int    `json:"tokens"`
	Source string `json:"source"`
	// Assumed marks Bushi's fallback: no setting and no cached window named the real one.
	Assumed bool `json:"assumed,omitempty"`
}

// DefaultBackstop is the backstop an unset contextBackstopTokensK stands for: zone high's share of a known
// window, never below floor, and floor itself when the window is only assumed.
func DefaultBackstop(w Window, floor int) int {
	if w.Assumed {
		return floor
	}
	return max(floor, w.Tokens*percentFloors[High]/100)
}

// Sources are where the effective auto-compact window can come from; Bushi only reads them.
type Sources struct {
	Getenv func(string) string
	// SettingsFiles are Claude Code settings files, highest precedence first.
	SettingsFiles  []string
	Model          string
	FallbackTokens int
	// GlobalConfig is Claude Code's .claude.json, where it caches the window "auto" stands for.
	GlobalConfig string
}

// ResolveWindow follows Claude Code's scope-first order: the variable, then the settings files highest
// precedence first, each giving the model's modelSettings entry, else its top-level autoCompactWindow;
// the first file that sets either wins, and "auto" there stops the search at the model's window cached
// in the global config, else at Bushi's fallback. When nothing sets a window, Claude Code applies "auto"
// (2.1.334 and later), so the search ends the same way.
func ResolveWindow(s Sources) Window {
	if s.Getenv != nil {
		if n, ok := parseTokens(s.Getenv(EnvWindow)); ok {
			return Window{Tokens: n, Source: "env " + EnvWindow}
		}
	}
	fallback := Window{Tokens: s.FallbackTokens, Source: "bushi thresholds.autoCompactWindowTokensK", Assumed: true}
	auto := func() Window {
		if w, ok := cachedAutoWindow(s.GlobalConfig, s.Model); ok {
			return w
		}
		return fallback
	}
	for _, f := range readSettings(s.SettingsFiles) {
		if s.Model != "" {
			if name, raw, ok := modelEntry(f.modelEntries(), s.Model); ok {
				if w, ok := windowFrom(raw, "modelSettings."+name+".autoCompactWindow in "+f.path, auto); ok {
					return w
				}
			}
		}
		if w, ok := windowFrom(f.AutoCompactWindow, "autoCompactWindow in "+f.path, auto); ok {
			return w
		}
	}
	return auto()
}

type settingsDoc struct {
	path              string
	AutoCompactWindow json.RawMessage `json:"autoCompactWindow"`
	ModelSettings     json.RawMessage `json:"modelSettings"`
}

// modelEntries decodes each modelSettings entry on its own, so a malformed entry drops only itself.
func (f settingsDoc) modelEntries() map[string]modelSettings {
	var raw map[string]json.RawMessage
	if json.Unmarshal(f.ModelSettings, &raw) != nil {
		return nil
	}
	out := make(map[string]modelSettings, len(raw))
	for name, entry := range raw {
		var m modelSettings
		if json.Unmarshal(entry, &m) == nil {
			out[name] = m
		}
	}
	return out
}

type modelSettings struct {
	AutoCompactWindow json.RawMessage `json:"autoCompactWindow"`
}

// readSettings skips files that are missing or unreadable as JSON.
func readSettings(paths []string) []settingsDoc {
	var out []settingsDoc
	for _, path := range paths {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		f := settingsDoc{path: path}
		if json.Unmarshal(data, &f) == nil {
			out = append(out, f)
		}
	}
	return out
}

// modelEntry returns the entry setting a window for model: the exact key, else the first canonical
// match in sorted key order, so the choice never depends on map iteration.
func modelEntry(entries map[string]modelSettings, model string) (string, json.RawMessage, bool) {
	if e, ok := entries[model]; ok && len(e.AutoCompactWindow) > 0 {
		return model, e.AutoCompactWindow, true
	}
	for _, name := range slices.Sorted(maps.Keys(entries)) {
		if raw := entries[name].AutoCompactWindow; len(raw) > 0 && canonical(name) == canonical(model) {
			return name, raw, true
		}
	}
	return "", nil, false
}

// windowFrom reads a set value: a number is the window; "auto" means the window tuned for the model,
// which auto resolves; anything else is skipped.
func windowFrom(raw json.RawMessage, source string, auto func() Window) (Window, bool) {
	if len(raw) == 0 {
		return Window{}, false
	}
	var word string
	if json.Unmarshal(raw, &word) == nil && word == "auto" {
		return auto(), true
	}
	var n float64
	if json.Unmarshal(raw, &n) != nil || n <= 0 {
		return Window{}, false
	}
	return Window{Tokens: clamp(int(n)), Source: source}, true
}

// tunedWindows is the feature flag whose per-model windows "auto" stands for. It is an undocumented
// cache Claude Code keeps in .claude.json (observed in 2.1.336), so any change to it falls back quietly.
type tunedWindows struct {
	Blanket struct {
		Windows map[string]float64 `json:"windows"`
	} `json:"tengu_glimmering_blanket"`
}

// cachedAutoWindow reads the model's tuned window from the GrowthBook cache, else the feature flags.
func cachedAutoWindow(path, model string) (Window, bool) {
	if path == "" || model == "" {
		return Window{}, false
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return Window{}, false
	}
	var cfg struct {
		GrowthBook   tunedWindows `json:"cachedGrowthBookFeatures"`
		FeatureFlags tunedWindows `json:"cachedFeatureFlags"`
	}
	if json.Unmarshal(data, &cfg) != nil {
		return Window{}, false
	}
	for _, flags := range []tunedWindows{cfg.GrowthBook, cfg.FeatureFlags} {
		windows := flags.Blanket.Windows
		names := append([]string{model}, slices.Sorted(maps.Keys(windows))...)
		for _, name := range names {
			if n, ok := windows[name]; ok && n > 0 && canonical(name) == canonical(model) {
				return Window{Tokens: clamp(int(n)), Source: "cached auto window for " + name + " in " + path}, true
			}
		}
	}
	return Window{}, false
}

var dateSuffix = regexp.MustCompile(`-\d{8}$`)

// canonical maps the [1m] and dated forms of a model ID to the name Claude Code saves entries under.
func canonical(model string) string {
	m := strings.ToLower(strings.TrimSpace(model))
	m = strings.TrimSuffix(m, "[1m]")
	return dateSuffix.ReplaceAllString(m, "")
}

// parseTokens reads the variable as Claude Code does: a token count with an optional k or M suffix.
func parseTokens(v string) (int, bool) {
	v = strings.TrimSpace(v)
	mult := 1.0
	switch {
	case strings.HasSuffix(v, "k"), strings.HasSuffix(v, "K"):
		mult, v = 1_000, v[:len(v)-1]
	case strings.HasSuffix(v, "m"), strings.HasSuffix(v, "M"):
		mult, v = 1_000_000, v[:len(v)-1]
	}
	n, err := strconv.ParseFloat(v, 64)
	if err != nil || n <= 0 {
		return 0, false
	}
	return clamp(int(n * mult)), true
}

func clamp(n int) int { return min(max(n, minWindow), maxWindow) }
