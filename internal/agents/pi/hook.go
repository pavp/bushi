package pi

import (
	"cmp"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"golang.org/x/text/unicode/norm"

	"github.com/pavp/bushi/internal/agents"
	"github.com/pavp/bushi/internal/hooklog"
)

// hookNames maps the events Bushi's extension relays, named after Pi's own, to the neutral ones.
var hookNames = map[string]string{
	"tool-call":     agents.PreToolUse,
	"tool-result":   agents.PostToolUse,
	"session-start": agents.SessionStart,
	"input":         agents.UserPromptSubmit,
	"before-settle": agents.Stop,
	"turn-end":      agents.PostToolBatch,
	"compacted":     agents.PreCompact,
	"agent-start":   agents.SubagentStart,
	"agent-stop":    agents.SubagentStop,
	"context":       agents.ContextReport,
}

// sources maps the reasons a Pi session starts for to the neutral ones; a reload keeps the conversation, so
// it announces nothing.
var sources = map[string]string{"startup": "startup", "new": "startup", "resume": "resume", "fork": "resume"}

// backgroundTool is the tool that runs a command in the background, which Pi's bash tool cannot do.
const backgroundTool = "bash_background"

// agentTool is the tool that launches an agent.
const agentTool = "subagent"

// host is what Bushi's handlers need to know of Pi.
var host = agents.Host{
	Product:          "Pi",
	Install:          "bushi install --runtime pi",
	BackgroundOption: backgroundTool,
	NoVerifier:       "Pi cannot launch a bushi-verifier yet: ask the user to verify these commits from Claude Code in this repository, or to publish from their own terminal.",
	RenderVersion:    RenderVersion,
	ZoneWindow:       "usable context window",
}

type wireEvent struct {
	Cwd       string `json:"cwd"`
	SessionID string `json:"sessionId"`
	// AgentID and AgentType name the agent an event comes from, whose SessionID is that of the session it works for.
	AgentID   string `json:"agentId"`
	AgentType string `json:"agentType"`
	// AgentTasks is what that agent was told, its launch first.
	AgentTasks []string `json:"agentTasks"`
	// LaunchID is the id of the agent that a call of the subagent tool launches.
	LaunchID    string                     `json:"launchId"`
	PiVersion   string                     `json:"piVersion"`
	ToolName    string                     `json:"toolName"`
	ToolCallID  string                     `json:"toolCallId"`
	Input       map[string]json.RawMessage `json:"input"`
	IsError     bool                       `json:"isError"`
	Mode        string                     `json:"mode"`
	RunningJobs int                        `json:"runningJobs"`
	// Screen is whether the user can answer a question, and SessionRules what they allowed for this session.
	Screen         bool       `json:"screen"`
	SessionRules   []string   `json:"sessionRules"`
	PermissionMode string     `json:"permissionMode"`
	Jobs           []string   `json:"jobs"`
	Reason         string     `json:"reason"`
	Text           string     `json:"text"`
	Source         string     `json:"source"`
	Outcome        string     `json:"outcome"`
	LastMessage    string     `json:"lastMessage"`
	Model          string     `json:"model"`
	Compaction     compaction `json:"compaction"`
	// Size is what the user typed after /bushi:autocompact, and Idle whether Pi can reload now.
	Size  string `json:"size"`
	Idle  bool   `json:"idle"`
	Usage struct {
		// Tokens is null from a compaction to the next answer.
		Tokens        *int `json:"tokens"`
		ContextWindow int  `json:"contextWindow"`
	} `json:"usage"`
}

// compaction are Pi's settings for when it compacts a session.
type compaction struct {
	Enabled *bool `json:"enabled"`
	compactionTokens
	ModelOverrides map[string]compactionTokens `json:"modelOverrides"`
}

type compactionTokens struct {
	ReserveTokens    *int `json:"reserveTokens"`
	KeepRecentTokens *int `json:"keepRecentTokens"`
}

// defaultReserve is Pi's compaction.reserveTokens when no setting gives one (docs/settings.md, Pi 1.10.0).
const defaultReserve = 16384

// usage is what the zones measure: the tokens in use against the size at which Pi compacts the model's session,
// or the whole context window when it never does. It is nil while Pi does not know the model's window.
func (w wireEvent) usage() *agents.Usage {
	if w.Usage.ContextWindow <= 0 {
		return nil
	}
	whole := &agents.Usage{Window: w.Usage.ContextWindow, Source: "pi context window", Unmeasured: w.Usage.Tokens == nil}
	if w.Usage.Tokens != nil {
		whole.Used = *w.Usage.Tokens
	}
	if w.Compaction.Enabled != nil && !*w.Compaction.Enabled {
		return whole
	}
	reserve := w.reserve()
	whole.CompactsAt = new(max(whole.Window-reserve, 0))
	if reserve >= whole.Window {
		return whole
	}
	return &agents.Usage{Used: whole.Used, Window: whole.Window - reserve, Source: "pi context window less compaction.reserveTokens", Unmeasured: whole.Unmeasured, CompactsAt: whole.CompactsAt}
}

// reserve is how much of the window Pi keeps free: the model's own setting, else ownReserve.
func (w wireEvent) reserve() int {
	return *cmp.Or(w.Compaction.ModelOverrides[w.Model].ReserveTokens, new(w.ownReserve()))
}

// ownReserve is the reserve of a model without a setting of its own.
func (w wireEvent) ownReserve() int { return *cmp.Or(w.Compaction.ReserveTokens, new(defaultReserve)) }

// keep is how many recent tokens Pi leaves out of a summary.
func (w wireEvent) keep() int {
	return *cmp.Or(w.Compaction.ModelOverrides[w.Model].KeepRecentTokens, w.Compaction.KeepRecentTokens, new(defaultKeep))
}

// DecodeEvent reads what Bushi's extension relayed of the Pi event name; stateDir is the agent directory.
// ok is false for an event no handler answers.
func DecodeEvent(name string, in io.Reader, stateDir string) (e agents.Event, ok bool, err error) {
	var w wireEvent
	if err := json.NewDecoder(in).Decode(&w); err != nil {
		return agents.Event{}, false, err
	}
	e = agents.Event{Name: hookNames[name], Cwd: w.Cwd, SessionID: w.SessionID, AgentID: w.AgentID, AgentType: w.AgentType, AgentTasks: w.AgentTasks, ToolUseID: w.ToolCallID, ToolName: w.ToolName, RawTool: w.Input,
		OneAnswer: w.Mode == "print" || w.Mode == "json", RunningJobs: w.RunningJobs, NoScreen: !w.Screen, SessionRules: w.SessionRules, PermissionMode: w.PermissionMode, StateDir: stateDir, Host: &host}
	switch e.Name {
	case agents.PreToolUse, agents.PostToolUse:
		// A failed call has nothing to check afterwards, as on Claude Code.
		if w.IsError {
			return e, false, nil
		}
		// From here on, the path of a file tool is the file Pi will use.
		switch w.ToolName {
		case "read", "grep", "find", "ls", "edit", "write":
			if path, err := field(w.Input, "path"); err == nil && path != "" {
				w.Input["path"], _ = json.Marshal(toolPath(w.PiVersion, w.ToolName, path, w.Cwd))
			}
		}
		switch w.ToolName {
		case "bash", "powershell", backgroundTool:
			e.Tool.Command, err = field(w.Input, "command")
			e.Tool.RunInBackground = w.ToolName == backgroundTool
		case "edit", "write":
			e.Tool.FilePath, err = field(w.Input, "path")
		case agentTool:
			// Another extension's tool of that name tells no id, and is a tool like any other. CheckLaunch refuses what
			// is not text here, since an error would let the call run.
			if w.LaunchID != "" {
				e.Tool.AgentID = w.LaunchID
				e.Tool.SubagentType, _ = field(w.Input, "agent")
				e.Tool.Prompt, _ = field(w.Input, "task")
			}
		}
		// A permission rule may name any tool; the guards follow only commands, edits and launches.
		return e, e.Name == agents.PreToolUse || e.Tool.Command != "" || e.Tool.FilePath != "", err
	case agents.SessionStart:
		e.Source = sources[w.Reason]
		return e, e.Source != "", nil
	case agents.UserPromptSubmit:
		// Extensions send input too, and only the user's own words may answer a plan.
		e.Prompt = w.Text
		return e, w.Source == "interactive" || w.Source == "rpc", nil
	case agents.Stop:
		// The checks run once per change, so a run that failed or was aborted must not use them up.
		e.LastMessage = w.LastMessage
		return e, w.Outcome == "completed", nil
	case agents.SubagentStart, agents.SubagentStop:
		e.LastMessage = w.LastMessage
		return e, true, nil
	case agents.PostToolBatch:
		e.Usage = w.usage()
		return e, e.Usage != nil && !e.Usage.Unmeasured, nil
	case agents.ContextReport:
		e.Usage, e.Jobs = w.usage(), w.Jobs
		return e, true, nil
	case agents.PreCompact:
		// Pi takes no added instructions for the summary, so what it must keep is said after it.
		e.Source = "compact"
		return e, true, nil
	}
	return e, false, nil
}

// unicodeSpaces are the spaces Pi's file tools may read as a plain one.
var unicodeSpaces = regexp.MustCompile("[\u00A0\u2000-\u200A\u202F\u205F\u3000]")

// pathsAsGiven is the first Pi whose file tools take a path as it was given.
var pathsAsGiven = [3]int{1, 11, 0}

// toolPath is the file that tool of Pi version uses for path, so the guards and rules check that one.
func toolPath(version, tool, path, cwd string) string {
	home, _ := os.UserHomeDir()
	if v, ok := parseVersion(version); !ok || less(v, pathsAsGiven) {
		return expandTilde(strings.TrimPrefix(unicodeSpaces.ReplaceAllString(path, " "), "@"), home)
	}
	given := expandTilde(path, home)
	if tool == "write" {
		return given
	}
	// The others need an entry that exists: Pi tries these spellings in order and keeps the first that is there.
	for _, spelling := range append(macSpellings(path), macSpellings(unicodeSpaces.ReplaceAllString(path, " "))...) {
		candidate := expandTilde(spelling, home)
		place := filepath.Clean(candidate)
		if !filepath.IsAbs(place) {
			place = filepath.Join(cwd, place)
		}
		if _, err := os.Lstat(place); !errors.Is(err, fs.ErrNotExist) {
			return candidate
		}
	}
	return given
}

var beforeAMPM = regexp.MustCompile(`(?i) (AM|PM)\.`)

// macSpellings is path and how macOS spells names that are usually typed otherwise: a narrow space before AM or PM,
// decomposed accents and a curly apostrophe.
func macSpellings(path string) []string {
	decomposed := norm.NFD.String(path)
	return []string{path, beforeAMPM.ReplaceAllString(path, "\u202f${1}."), decomposed,
		strings.ReplaceAll(path, "'", "\u2019"), strings.ReplaceAll(decomposed, "'", "\u2019")}
}

// refuse is the decision that refuses the call of e for reason, with its line in the denial ledger.
func refuse(e agents.Event, rule, reason string) agents.Decision {
	denial := hooklog.Denial{Time: time.Now().UTC(), Session: e.SessionID, Event: "tool-call", Rule: rule, AgentType: e.AgentType}
	if err := hooklog.AppendDenials(e.StateDir, []hooklog.Denial{denial}); err != nil {
		_ = hooklog.Append(e.StateDir, denial.Time, denial.Event, "denial ledger: "+err.Error())
	}
	return agents.Decision{Deny: true, DenyReason: "bushi: this call was not run: " + reason}
}

func field(input map[string]json.RawMessage, key string) (string, error) {
	var s string
	if input[key] == nil {
		return "", nil
	}
	err := json.Unmarshal(input[key], &s)
	return s, err
}

// reply is what the extension applies: a blocked call with its reason, text for the model, or a notice for the user.
// With Reload, Pi reloads before Notice is shown, once the user agrees to Confirm if there is one; Later is shown
// instead when it did not reload. A call with Ask is blocked unless the user agrees to it, and Rule is what they may
// allow for the session, one rule a line. Mode is the permission mode of a session that starts.
type reply struct {
	Block   bool   `json:"block,omitempty"`
	Reason  string `json:"reason,omitempty"`
	Context string `json:"context,omitempty"`
	Notice  string `json:"notice,omitempty"`
	Reload  bool   `json:"reload,omitempty"`
	Confirm string `json:"confirm,omitempty"`
	Later   string `json:"later,omitempty"`
	Ask     string `json:"ask,omitempty"`
	Rule    string `json:"rule,omitempty"`
	Mode    string `json:"mode,omitempty"`
}

// EncodeDecision writes d as the extension's reply; the zero decision writes nothing. A finished call cannot
// be blocked, so what flags it goes to the model as text, and so does what keeps a run from ending.
func EncodeDecision(d agents.Decision, out io.Writer) error {
	r := reply{Block: d.Deny, Reason: d.DenyReason, Context: cmp.Or(d.Context, strings.TrimSuffix(d.Text, "\n")), Notice: d.UserMessage, Mode: d.PermissionMode}
	if q := d.Question; q != nil && !d.Deny {
		r.Block, r.Reason, r.Ask, r.Rule = true, q.Refusal, q.Text, q.Rule
	}
	if d.Block {
		r.Context = strings.TrimSuffix(d.BlockReason+"\n"+d.Context, "\n")
	}
	if r == (reply{}) {
		return nil
	}
	return json.NewEncoder(out).Encode(r)
}
