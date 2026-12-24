package opencode

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/pavp/bushi/internal/agents"
)

type wireEvent struct {
	ConfigDir string `json:"configDir"`
	SessionID string `json:"sessionID"`
	// ParentID is the session that launched this one, absent for the main session.
	ParentID string `json:"parentID"`
	Agent    string `json:"agent"`
	CallID   string `json:"callID"`
	Cwd      string `json:"cwd"`
	Input    struct {
		Command    string `json:"command"`
		Workdir    string `json:"workdir"`
		Background bool   `json:"background"`
	} `json:"input"`
}

type wireDecision struct {
	Deny    bool   `json:"deny,omitempty"`
	Reason  string `json:"reason,omitempty"`
	Notice  string `json:"notice,omitempty"`
	Context string `json:"context,omitempty"`
}

// DecodeEvent reads one shell call the plugin relays as the neutral event named name. With an error, the event
// still holds the StateDir when the payload named one, so the error can be logged there.
func DecodeEvent(name string, in io.Reader) (agents.Event, error) {
	var w wireEvent
	if err := json.NewDecoder(in).Decode(&w); err != nil {
		return agents.Event{StateDir: w.ConfigDir}, err
	}
	e := agents.Event{
		Name: name, Cwd: w.Cwd, SessionID: w.SessionID, ToolUseID: w.CallID, StateDir: w.ConfigDir, Host: &Host,
		Tool: agents.ToolInput{Command: w.Input.Command, RunInBackground: w.Input.Background},
	}
	if w.ParentID != "" {
		e.SessionID, e.AgentID, e.AgentType = w.ParentID, w.SessionID, w.Agent
	}
	dir, err := expandHome(w.Input.Workdir)
	if err != nil {
		return e, err
	}
	if !filepath.IsAbs(dir) {
		dir = filepath.Join(w.Cwd, dir)
	}
	e.Cwd = dir
	return e, nil
}

// expandHome reads a leading ~ as OpenCode does in a call's workdir; another user's ~name stays a plain name.
func expandHome(dir string) (string, error) {
	if dir != "~" && !strings.HasPrefix(dir, "~/") {
		return dir, nil
	}
	home, err := os.UserHomeDir()
	return filepath.Join(home, dir[1:]), err
}

// EncodeDecision writes d as the plugin reads it. The zero decision writes an empty object, so the plugin can tell
// an answer from a hook that failed, which writes nothing.
func EncodeDecision(d agents.Decision, out io.Writer) error {
	return json.NewEncoder(out).Encode(wireDecision{Deny: d.Deny, Reason: d.DenyReason, Notice: d.UserMessage, Context: d.Context})
}
