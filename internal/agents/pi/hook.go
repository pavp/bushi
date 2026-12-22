package pi

import (
	"encoding/json"
	"io"
	"os"
	"regexp"
	"strings"
	"time"

	"github.com/pavp/bushi/internal/agents"
	"github.com/pavp/bushi/internal/hooklog"
)

// hookNames maps the events Bushi's extension relays, named after Pi's own, to the neutral ones.
var hookNames = map[string]string{
	"tool-call":     agents.PreToolUse,
	"tool-result":   agents.PostToolUse,
	"session-start": agents.SessionStart,
	"input":         agents.UserPromptSubmit,
}

// sources maps the reasons a Pi session starts for to the neutral ones; a reload keeps the conversation, so
// it announces nothing.
var sources = map[string]string{"startup": "startup", "new": "startup", "resume": "resume", "fork": "resume"}

// host is what Bushi's handlers need to know of Pi, whose bash tool runs nothing in the background.
var host = agents.Host{
	Product:       "Pi",
	Install:       "bushi install --runtime pi",
	NoVerifier:    "Pi cannot launch a bushi-verifier yet: ask the user to verify these commits from Claude Code in this repository, or to publish from their own terminal.",
	RenderVersion: RenderVersion,
}

type wireEvent struct {
	Cwd        string                     `json:"cwd"`
	SessionID  string                     `json:"sessionId"`
	ToolName   string                     `json:"toolName"`
	ToolCallID string                     `json:"toolCallId"`
	Input      map[string]json.RawMessage `json:"input"`
	IsError    bool                       `json:"isError"`
	Reason     string                     `json:"reason"`
	Text       string                     `json:"text"`
	Source     string                     `json:"source"`
}

// DecodeEvent reads what Bushi's extension relayed of the Pi event name; stateDir is the agent directory.
// ok is false for an event no handler answers.
func DecodeEvent(name string, in io.Reader, stateDir string) (e agents.Event, ok bool, err error) {
	var w wireEvent
	if err := json.NewDecoder(in).Decode(&w); err != nil {
		return agents.Event{}, false, err
	}
	e = agents.Event{Name: hookNames[name], Cwd: w.Cwd, SessionID: w.SessionID, ToolUseID: w.ToolCallID, RawTool: w.Input, StateDir: stateDir, Host: &host}
	switch e.Name {
	case agents.PreToolUse, agents.PostToolUse:
		// A failed call has nothing to check afterwards, as on Claude Code.
		if w.IsError {
			return e, false, nil
		}
		switch w.ToolName {
		case "bash", "powershell":
			e.Tool.Command, err = field(w.Input, "command")
		case "edit", "write":
			e.Tool.FilePath, err = field(w.Input, "path")
			e.Tool.FilePath = toolPath(e.Tool.FilePath)
		}
		return e, e.Tool.Command != "" || e.Tool.FilePath != "", err
	case agents.SessionStart:
		e.Source = sources[w.Reason]
		return e, e.Source != "", nil
	case agents.UserPromptSubmit:
		// Extensions send input too, and only the user's own words may answer a plan.
		e.Prompt = w.Text
		return e, w.Source == "interactive" || w.Source == "rpc", nil
	}
	return e, false, nil
}

// unicodeSpaces are the spaces Pi's file tools read as a plain one.
var unicodeSpaces = regexp.MustCompile("[\u00A0\u2000-\u200A\u202F\u205F\u3000]")

// toolPath reads path as Pi's file tools do, so the guards check the file the tool will change.
func toolPath(path string) string {
	home, _ := os.UserHomeDir()
	path = expandTilde(strings.TrimPrefix(unicodeSpaces.ReplaceAllString(path, " "), "@"), home)
	return path
}

// RefuseFileURL refuses an edit whose path is a file URL, and ok reports whether it did: Pi resolves those by
// Node's URL rules, which name one file in too many ways for the guards to follow. It matches more than Pi's
// own test, any case and leading spaces.
func RefuseFileURL(e agents.Event) (d agents.Decision, ok bool) {
	if e.Name != agents.PreToolUse || !strings.HasPrefix(strings.ToLower(strings.TrimSpace(e.Tool.FilePath)), "file:") {
		return agents.Decision{}, false
	}
	denial := hooklog.Denial{Time: time.Now().UTC(), Session: e.SessionID, Event: "tool-call", Rule: "file-url-path"}
	if err := hooklog.AppendDenials(e.StateDir, []hooklog.Denial{denial}); err != nil {
		_ = hooklog.Append(e.StateDir, denial.Time, denial.Event, "denial ledger: "+err.Error())
	}
	return agents.Decision{Deny: true, DenyReason: "bushi: this edit was not run: its path is a file URL; run it again with a plain path"}, true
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
type reply struct {
	Block   bool   `json:"block,omitempty"`
	Reason  string `json:"reason,omitempty"`
	Context string `json:"context,omitempty"`
	Notice  string `json:"notice,omitempty"`
}

// EncodeDecision writes d as the extension's reply; the zero decision writes nothing. A finished call cannot
// be blocked, so what flags it goes to the model as text.
func EncodeDecision(d agents.Decision, out io.Writer) error {
	r := reply{Block: d.Deny, Reason: d.DenyReason, Context: d.Context, Notice: d.UserMessage}
	if d.Block {
		r.Context = strings.TrimSuffix(d.BlockReason+"\n"+d.Context, "\n")
	}
	if r == (reply{}) {
		return nil
	}
	return json.NewEncoder(out).Encode(r)
}
