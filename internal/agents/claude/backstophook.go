package claude

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/pavp/bushi/internal/backstop"
	"github.com/pavp/bushi/internal/config"
	"github.com/pavp/bushi/internal/hooklog"
	"github.com/pavp/bushi/internal/taskdoc"
	"github.com/pavp/bushi/internal/zones"
)

// tailSize is the first transcript read; the last assistant entry usually sits near the end, but a
// tool result can be one line of several MiB, so the read grows up to maxTail before giving up.
const (
	tailSize = 256 << 10
	maxTail  = 16 << 20
)

// PostToolBatch records the main thread's context zone, delivers a change to critical at once, and
// warns once when its usage crosses the backstop threshold.
// A transcript it cannot read returns an error, which the hook log records, so a format change
// shows in bushi doctor instead of silencing the backstop.
func PostToolBatch(in io.Reader, out io.Writer) error {
	var input hookInput
	if err := json.NewDecoder(in).Decode(&input); err != nil {
		return err
	}
	if input.AgentType != "" {
		return nil
	}
	usage, ok, err := lastUsage(input.TranscriptPath)
	if err != nil || !ok {
		return err
	}
	tokens := usage.tokens
	dir, err := configDir()
	if err != nil {
		return err
	}
	cfg := hookConfig(dir)
	now := time.Now()
	window := resolveWindow(dir, cfg, input, usage.model)
	threshold := backstopK(cfg, window)
	// A zone failure goes to the hook log itself: returning it would drop the backstop warning.
	zone, err := recordZone(dir, input, usage, window, threshold, now)
	if err != nil {
		_ = hooklog.Append(dir, now, "post-tool-batch", "zones: "+err.Error())
	}
	warn, err := backstop.Observe(dir, input.SessionID, tokens, threshold, now)
	if err != nil {
		return err
	}
	var o hookOutput
	var msgs []string
	if zone == zones.Critical {
		if o.SystemMessage = zoneMessage(zones.TakePending(dir, input.SessionID)); o.SystemMessage != "" {
			msgs = append(msgs, o.SystemMessage)
		}
	}
	if warn {
		msgs = append(msgs, stamp("Context usage reached about %dK tokens, past the context backstop of %dK.", tokens/1000, threshold))
	}
	if len(msgs) == 0 {
		return nil
	}
	o.HookSpecificOutput = &hookSpecific{HookEventName: "PostToolBatch", AdditionalContext: strings.Join(msgs, "\n")}
	return json.NewEncoder(out).Encode(o)
}

// backstopK is the configured backstop, else one derived from the window, so the warning and zone high
// move together on a large window.
func backstopK(cfg *config.Config, window zones.Window) int {
	if k := cfg.Thresholds.ContextBackstopTokensK; k != nil {
		return *k
	}
	return zones.DefaultBackstop(window, cfg.Resolve(nil).ContextBackstopTokensK*1000) / 1000
}

func resolveWindow(dir string, cfg *config.Config, input hookInput, model string) zones.Window {
	files := []string{filepath.Join(dir, "settings.json")}
	project := cmp.Or(os.Getenv("CLAUDE_PROJECT_DIR"), input.Cwd)
	if project != "" {
		files = append([]string{filepath.Join(project, ".claude", "settings.local.json"), filepath.Join(project, ".claude", "settings.json")}, files...)
	}
	return zones.ResolveWindow(zones.Sources{Getenv: os.Getenv, SettingsFiles: files, Model: model, FallbackTokens: cfg.AutoCompactWindowTokens(), GlobalConfig: globalConfigPath(dir)})
}

func recordZone(dir string, input hookInput, u usage, window zones.Window, backstopK int, now time.Time) (zones.Zone, error) {
	zone := zones.Classify(u.tokens, zones.Limits{Window: window.Tokens, Backstop: backstopK * 1000})
	_, err := zones.Record(dir, zones.Observation{Time: now, Session: input.SessionID, Used: u.tokens, Window: window, Zone: zone})
	return zone, err
}

// globalConfigPath is Claude Code's .claude.json: inside CLAUDE_CONFIG_DIR when set, else in the home directory.
func globalConfigPath(dir string) string {
	if os.Getenv("CLAUDE_CONFIG_DIR") != "" {
		return filepath.Join(dir, ".claude.json")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".claude.json")
}

type transcriptEntry struct {
	Type        string `json:"type"`
	Subtype     string `json:"subtype"`
	IsSidechain bool   `json:"isSidechain"`
	Message     struct {
		Model string `json:"model"`
		Usage *struct {
			Input    *int `json:"input_tokens"`
			Creation *int `json:"cache_creation_input_tokens"`
			Read     *int `json:"cache_read_input_tokens"`
		} `json:"usage"`
	} `json:"message"`
}

type usage struct {
	tokens int
	model  string
}

// lastUsage sums the context tokens of the last main-thread assistant entry. A transcript read whole with
// no assistant entry yet is not an error: it is written asynchronously, after a start-up context that can pass the first read.
func lastUsage(path string) (usage, bool, error) {
	f, err := os.Open(path)
	if err != nil {
		return usage{}, false, err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return usage{}, false, err
	}
	size := info.Size()
	var last *transcriptEntry
	var compacted bool
	window := int64(tailSize)
	for {
		start := max(size-window, 0)
		if last, compacted, err = lastAssistant(f, start, size); err != nil || last != nil || compacted || start == 0 || window >= maxTail {
			break
		}
		window = min(window*4, maxTail)
	}
	switch {
	case err != nil:
		return usage{}, false, err
	case compacted:
		return usage{}, false, nil
	case last == nil && size > window:
		return usage{}, false, fmt.Errorf("no assistant entry in the last %d KiB of %s", min(size, window)>>10, path)
	case last == nil:
		return usage{}, false, nil
	}
	u := last.Message.Usage
	if u == nil || u.Input == nil || u.Creation == nil || u.Read == nil {
		return usage{}, false, fmt.Errorf("the last assistant entry of %s has no input, cache creation and cache read token counts", path)
	}
	tokens := *u.Input + *u.Creation + *u.Read
	if tokens == 0 {
		return usage{}, false, nil
	}
	return usage{tokens: tokens, model: last.Message.Model}, true, nil
}

// lastAssistant parses the whole lines of f[start:end]; a line cut by start is skipped. Claude Code
// writes <synthetic> entries with zero usage, and readings before a compact boundary are stale, so
// compacted reports a boundary with no real reading after it.
func lastAssistant(f *os.File, start, end int64) (last *transcriptEntry, compacted bool, err error) {
	buf := make([]byte, end-start)
	if _, err := f.ReadAt(buf, start); err != nil && !errors.Is(err, io.EOF) {
		return nil, false, err
	}
	lines := bytes.Split(buf, []byte("\n"))
	if start > 0 {
		lines = lines[1:]
	}
	for _, line := range lines {
		var e transcriptEntry
		if json.Unmarshal(line, &e) != nil {
			continue
		}
		switch {
		case e.Type == "system" && e.Subtype == "compact_boundary":
			last, compacted = nil, true
		case e.Type == "assistant" && !e.IsSidechain && e.Message.Model != "<synthetic>":
			last, compacted = &e, false
		}
	}
	return last, compacted, nil
}

// docLimits are the task-document size limits from the Bushi config, else the defaults.
func docLimits() taskdoc.Limits {
	dir, err := configDir()
	if err != nil {
		return taskdoc.DefaultLimits()
	}
	return taskdoc.LimitsFrom(hookConfig(dir).Resolve(nil))
}

// hookConfig is the Bushi config, or an empty one when it cannot be read. Hooks run on every tool
// call, so they stay quiet about it: configWarning tells the user once, when the session starts.
func hookConfig(dir string) *config.Config {
	cfg, err := config.Load(dir)
	if err != nil {
		return &config.Config{}
	}
	return cfg
}

func configWarning() string {
	dir, err := configDir()
	if err != nil {
		return ""
	}
	if _, err := config.Load(dir); err != nil {
		return fmt.Sprintf("Bushi: %v; using the default limits", err)
	}
	return ""
}

func configDir() (string, error) {
	home, _ := os.UserHomeDir()
	root, err := ResolveRoot(os.Getenv, home)
	return root.Dir, err
}
