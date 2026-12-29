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

	"github.com/pavp/bushi/internal/agents"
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

// counterEnv turns the context counter off when it is 0.
const counterEnv = "BUSHI_CONTEXT_COUNTER"

// compactionReserve is how far below its auto-compact window Claude Code compacts: near 367K on 400K, 967K on 1M.
const compactionReserve = 33_000

// replyWait bounds how long the counter waits for Claude Code to write the reply whose calls just ended.
const replyWait = 300 * time.Millisecond

// AfterBatch records the main thread's context zone and delivers a change to high or critical at once. With the
// counter on, any other batch, a subagent's included, tells the agent what is left of its own context; a runtime whose
// events hold the use asks ContextLeft instead.
// The use comes from the event when it holds one, else from the transcript. A transcript it cannot read returns an error, which the hook log records, so a format change
// shows in bushi doctor instead of silencing the zones.
func AfterBatch(input agents.Event) (agents.Decision, error) {
	// A command that fails has no PostToolUse, so its window ends here. An interrupted one is in no batch and
	// never ends: what changed after it may be anyone's.
	endCommandWindows(input, input.EndedCalls)
	copied := strings.Join(copyIntoAdded(input, input.EndedCalls), "\n")
	counting := os.Getenv(counterEnv) != "0" && input.Usage == nil
	if counting {
		awaitReply(input)
	}
	var use contextUse
	var err error
	switch {
	case input.AgentType == "":
		use, err = readZone(input, "post-tool-batch")
	case counting:
		use, err = readUse(input)
	}
	if err != nil && copied != "" {
		// Returned, the error would drop what the agent must be told.
		_ = hooklog.Append(input.StateDir, time.Now(), "post-tool-batch", err.Error())
		err = nil
	}
	if err != nil {
		return agents.Decision{Context: copied}, err
	}
	var d agents.Decision
	if use.zone.AtLeast(zones.High) {
		d = takeZone(input.StateDir, input.SessionID)
	}
	if counting && d.Context == "" {
		d.Context = use.left()
	}
	d.Context = strings.Trim(copied+"\n"+d.Context, "\n")
	return d, nil
}

// ContextLeft tells the agent what is left of its own context, and records nothing.
func ContextLeft(input agents.Event) (agents.Decision, error) {
	use, err := readUse(input)
	return agents.Decision{Context: use.left()}, err
}

// contextUse is a reading of an agent's context; the zero value is none yet.
type contextUse struct {
	usage
	window zones.Window
	// compactsAt is the use the runtime compacts at.
	compactsAt int
	// added is how many characters came in after the reading.
	added int
	// zone is set for the main thread only.
	zone zones.Zone
}

// left words what is left before the agent's context is compacted; it is empty when there is no reading.
func (u contextUse) left() string {
	if u.tokens == 0 {
		return ""
	}
	// 2.5 characters to a token fits what 300 batches of code and test output added, on Opus 5.6.
	used := u.tokens + u.output + u.added*2/5
	return fmt.Sprintf("Context: about %dK of %dK tokens left before automatic compaction. Work continues after it, so do not stop early. For your planning only; do not mention it.", max(u.compactsAt-used, 0)/1000, u.compactsAt/1000)
}

// awaitReply waits until the agent's transcript holds the last call that ended, or for replyWait: it is written
// asynchronously, and without that reply the reading is one step old.
func awaitReply(input agents.Event) {
	if len(input.EndedCalls) == 0 {
		return
	}
	path, _ := ownTranscript(input)
	call := []byte(input.EndedCalls[len(input.EndedCalls)-1])
	for deadline := time.Now().Add(replyWait); !tailHolds(path, call) && time.Now().Before(deadline); {
		time.Sleep(20 * time.Millisecond)
	}
}

func tailHolds(path string, text []byte) bool {
	f, err := os.Open(path)
	if err != nil {
		return false
	}
	defer f.Close()
	if info, err := f.Stat(); err == nil && info.Size() > tailSize {
		_, _ = f.Seek(-tailSize, io.SeekEnd)
	}
	tail, _ := io.ReadAll(f)
	return bytes.Contains(tail, text)
}

// ownTranscript is the transcript of the agent an event came from, and whether that is a subagent.
func ownTranscript(input agents.Event) (path string, sidechain bool) {
	if input.AgentID != "" {
		return agentTranscript(input), true
	}
	return input.TranscriptPath, false
}

// readUse is the last reading of the agent the event came from.
func readUse(input agents.Event) (contextUse, error) {
	used, ok := usage{}, false
	if u := input.Usage; u != nil {
		used.tokens, ok = u.Tokens, u.Tokens > 0
	} else {
		var err error
		path, sidechain := ownTranscript(input)
		if used, ok, err = lastUsage(path, sidechain); err != nil {
			return contextUse{}, err
		}
	}
	if !ok {
		return contextUse{}, nil
	}
	dir := input.StateDir
	if dir == "" {
		return contextUse{}, errNoStateDir
	}
	window := resolveWindow(dir, hookConfig(dir), input, used.model)
	use := contextUse{usage: used, window: window, compactsAt: window.Tokens, added: input.Added}
	// OpenCode's window and the assumed one are where the session compacts already.
	if input.Usage == nil && !window.Assumed {
		use.compactsAt -= compactionReserve
	}
	return use, nil
}

// readZone is readUse with the context zone of the reading, which it records; event names the hook in the log of a
// failing zone store.
func readZone(input agents.Event, event string) (contextUse, error) {
	use, err := readUse(input)
	if err != nil || use.tokens == 0 {
		return use, err
	}
	dir, now := input.StateDir, time.Now()
	use.zone, err = recordZone(dir, input, use.usage, use.window, backstopK(hookConfig(dir), use.window), now)
	if err != nil {
		// The hook log, not the hook's error, so a failing zone store shows in bushi doctor.
		_ = hooklog.Append(dir, now, event, "zones: "+err.Error())
	}
	return use, nil
}

// resetZone drops the zone read before a compaction, which no longer measures the session.
func resetZone(input agents.Event) {
	if input.StateDir == "" {
		return
	}
	if err := zones.Reset(input.StateDir, input.SessionID); err != nil {
		_ = hooklog.Append(input.StateDir, time.Now(), "session-start", "zones: "+err.Error())
	}
}

// backstopK is the configured backstop, zone high's absolute floor, else one derived from the window.
func backstopK(cfg *config.Config, window zones.Window) int {
	if k := cfg.Thresholds.ContextBackstopTokensK; k != nil {
		return *k
	}
	return zones.DefaultBackstop(window, cfg.Resolve(nil).ContextBackstopTokensK*1000) / 1000
}

func resolveWindow(dir string, cfg *config.Config, input agents.Event, model string) zones.Window {
	if u := input.Usage; u != nil {
		if u.Window == 0 {
			return zones.Window{Tokens: cfg.AutoCompactWindowTokens(), Source: "bushi thresholds.autoCompactWindowTokensK", Assumed: true}
		}
		return zones.Window{Tokens: u.Window, Source: hostOf(input).Product}
	}
	files := []string{filepath.Join(dir, "settings.json")}
	project := cmp.Or(os.Getenv("CLAUDE_PROJECT_DIR"), input.Cwd)
	if project != "" {
		files = append([]string{filepath.Join(project, ".claude", "settings.local.json"), filepath.Join(project, ".claude", "settings.json")}, files...)
	}
	return zones.ResolveWindow(zones.Sources{Getenv: os.Getenv, SettingsFiles: files, Model: model, FallbackTokens: cfg.AutoCompactWindowTokens(), GlobalConfig: globalConfigPath(dir)})
}

func recordZone(dir string, input agents.Event, u usage, window zones.Window, backstopK int, now time.Time) (zones.Zone, error) {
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
			Output   int  `json:"output_tokens"`
		} `json:"usage"`
	} `json:"message"`
}

type usage struct {
	tokens int
	// output is the reply itself, which tokens leaves out.
	output int
	model  string
}

// lastUsage sums the context tokens of the last assistant entry of the main thread or, with sidechain, of a subagent. A transcript read whole with
// no assistant entry yet is not an error: it is written asynchronously, after a start-up context that can pass the first read.
func lastUsage(path string, sidechain bool) (usage, bool, error) {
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
		if last, compacted, err = lastAssistant(f, start, size, sidechain); err != nil || last != nil || compacted || start == 0 || window >= maxTail {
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
	return usage{tokens: tokens, output: u.Output, model: last.Message.Model}, true, nil
}

// lastAssistant parses the whole lines of f[start:end]; a line cut by start is skipped. Claude Code
// writes <synthetic> entries with zero usage, and readings before a compact boundary are stale, so
// compacted reports a boundary with no real reading after it.
func lastAssistant(f *os.File, start, end int64, sidechain bool) (last *transcriptEntry, compacted bool, err error) {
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
		case e.Type == "assistant" && e.IsSidechain == sidechain && e.Message.Model != "<synthetic>":
			last, compacted = &e, false
		}
	}
	return last, compacted, nil
}

// docLimits are the task-document size limits from the Bushi config, else the defaults.
func docLimits(dir string) taskdoc.Limits {
	if dir == "" {
		return taskdoc.DefaultLimits()
	}
	return taskdoc.LimitsFrom(hookConfig(dir).Resolve(nil))
}

// hookConfig is the Bushi config, or an empty one when it cannot be read. Hooks run on every tool
// call, so they stay quiet about it: configWarning tells the user once, when the session starts.
func hookConfig(dir string) *config.Config {
	cfg, err := loadConfig(dir)
	if err != nil {
		return &config.Config{}
	}
	return cfg
}

func configWarning(dir string) string {
	if dir == "" {
		return ""
	}
	if _, err := loadConfig(dir); err != nil {
		return fmt.Sprintf("Bushi: %v; using the default limits", err)
	}
	return ""
}

// errNoStateDir is a hook's error when its event carries no state directory.
var errNoStateDir = errors.New("cannot locate Bushi's state directory")

func configDir() (string, error) {
	home, _ := os.UserHomeDir()
	root, err := ResolveRoot(os.Getenv, home)
	return root.Dir, err
}
