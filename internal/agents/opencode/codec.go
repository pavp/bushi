package opencode

import (
	"cmp"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"unicode"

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
	Prompt   string `json:"prompt"`
	// Source says what a session start follows: startup, resume or compact.
	Source string `json:"source"`
	// LastMessage is the reply a turn ends with, and StopActive says that Bushi already sent that turn back.
	LastMessage string `json:"lastMessage"`
	StopActive  bool   `json:"stopActive"`
	// CommandRunning says that a command of the session runs in the background. A turn that ends while its subagent
	// runs is never sent.
	CommandRunning bool `json:"commandRunning"`
	// Usage is the last reply's prompt, with the largest prompt its model takes, zero when unknown.
	Usage *struct {
		Tokens int `json:"tokens"`
		Limit  int `json:"limit"`
	} `json:"usage"`
	// Added is how many characters came into the context after Usage.
	Added int `json:"added"`
	// ChildAgent is the agent the child session a launch continues runs as now.
	ChildAgent string `json:"childAgent"`
	Input      struct {
		Command    string `json:"command"`
		Workdir    string `json:"workdir"`
		Background bool   `json:"background"`
		Path       string `json:"path"`
		PatchText  string `json:"patchText"`
		// Paths are the files a finished search found.
		Paths []string `json:"paths"`
		// Agent, Prompt and SessionID are a subagent launch's; SessionID is set when it continues a child session.
		Agent     string `json:"agent"`
		Prompt    string `json:"prompt"`
		SessionID string `json:"sessionID"`
	} `json:"input"`
}

type wireDecision struct {
	Deny    bool     `json:"deny,omitempty"`
	Block   bool     `json:"block,omitempty"`
	Reason  string   `json:"reason,omitempty"`
	Notice  string   `json:"notice,omitempty"`
	Context string   `json:"context,omitempty"`
	Omit    []string `json:"omit,omitempty"`
	Text    string   `json:"text,omitempty"`
}

// DecodeEvent reads one shell call, subagent launch, prompt or session event the plugin relays as the neutral event named name. With an error, the event
// still holds the StateDir when the payload named one, so the error can be logged there.
func DecodeEvent(name string, in io.Reader) (agents.Event, error) {
	w, e, err := decode(name, in)
	if err != nil {
		return e, err
	}
	e.Tool = agents.ToolInput{Command: w.Input.Command, RunInBackground: w.Input.Background, SubagentType: w.Input.Agent, Prompt: w.Input.Prompt, To: w.Input.SessionID}
	// OpenCode makes the child another agent then, which is a launch of that one.
	if w.ChildAgent != "" && w.ChildAgent != w.Input.Agent {
		e.Tool.To = ""
	}
	e.Cwd, err = callPath(w.Cwd, w.Input.Workdir)
	return e, err
}

// DecodeEdits reads a call on files the plugin relays as one event for each file it touches or found, with the
// config directory the payload names, also beside an error.
func DecodeEdits(name string, in io.Reader) (string, []agents.Event, error) {
	w, e, err := decode(name, in)
	if err != nil {
		return w.ConfigDir, nil, err
	}
	paths := append(patchedFiles(w.Input.PatchText), w.Input.Paths...)
	if w.Input.Path != "" {
		paths = append(paths, w.Input.Path)
	}
	var events []agents.Event
	seen := map[string]bool{}
	for _, p := range paths {
		if e.Tool.FilePath, err = callPath(w.Cwd, p); err != nil {
			return w.ConfigDir, nil, err
		}
		// A patch may hold several sections of one file.
		if !seen[e.Tool.FilePath] {
			seen[e.Tool.FilePath] = true
			events = append(events, e)
		}
	}
	return w.ConfigDir, events, nil
}

func decode(name string, in io.Reader) (wireEvent, agents.Event, error) {
	var w wireEvent
	err := json.NewDecoder(in).Decode(&w)
	e := agents.Event{Name: name, Cwd: w.Cwd, SessionID: w.SessionID, ToolUseID: w.CallID, Prompt: w.Prompt, Source: w.Source, LastMessage: w.LastMessage, StopActive: w.StopActive, Added: w.Added, StateDir: w.ConfigDir, Host: &Host}
	if w.ParentID != "" {
		e.SessionID, e.AgentID, e.AgentType = w.ParentID, w.SessionID, w.Agent
	}
	if w.CommandRunning {
		e.BackgroundTasks = []agents.BackgroundTask{{Type: agents.TaskShell}}
	}
	if w.Usage != nil {
		e.Usage = &agents.Usage{Tokens: w.Usage.Tokens, Window: compactsAt(w.Usage.Limit)}
	}
	return w, e, err
}

// compactsAt is the prompt size OpenCode compacts a session at by default, for a model that takes limit tokens
// (calculateCeiling in its packages/core/src/session/compaction.ts, 2.6.7). A plugin cannot see the user's own buffer.
func compactsAt(limit int) int {
	reserve := limit * 15 / 100
	if limit >= 32_000 {
		reserve = max(reserve, 16_000)
	}
	return limit - reserve
}

// patchedFiles are the files a patch adds, deletes, updates or moves to. It reads headers as loosely as OpenCode
// does, so a context line that looks like one counts too.
func patchedFiles(patch string) []string {
	var files []string
	for _, line := range strings.Split(patch, "\n") {
		line = trim(line)
		for _, header := range []string{"*** Add File: ", "*** Delete File: ", "*** Update File: ", "*** Move to: "} {
			if file, ok := strings.CutPrefix(line, header); ok {
				files = append(files, trim(file))
			}
		}
	}
	return files
}

// trim drops what JavaScript's trim does, which counts a byte order mark as space.
func trim(s string) string {
	return strings.TrimFunc(s, func(r rune) bool { return unicode.IsSpace(r) || r == '\uFEFF' })
}

// callPath is path as a call from cwd means it.
func callPath(cwd, path string) (string, error) {
	path, err := expandHome(path)
	if !filepath.IsAbs(path) {
		path = filepath.Join(cwd, path)
	}
	return path, err
}

// expandHome reads a leading ~ as OpenCode does in a call's paths; another user's ~name stays a plain name.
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
	return json.NewEncoder(out).Encode(wireDecision{Deny: d.Deny, Block: d.Block, Reason: cmp.Or(d.DenyReason, d.BlockReason), Notice: d.UserMessage, Context: d.Context, Omit: d.Omit, Text: d.Text})
}
