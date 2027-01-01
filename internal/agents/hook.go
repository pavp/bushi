// Package agents holds what every runtime adapter shares: the runtime-neutral hook event and decision
// that each adapter's hook codec decodes into and encodes from.
package agents

import "encoding/json"

// Hook event names, the same for every runtime; each codec maps them to its own wire names.
const (
	PreToolUse       = "pre-tool-use"
	PostToolUse      = "post-tool-use"
	PostToolBatch    = "post-tool-batch"
	Stop             = "stop"
	SessionStart     = "session-start"
	UserPromptSubmit = "user-prompt-submit"
	PreCompact       = "pre-compact"
	SubagentStart    = "subagent-start"
	SubagentStop     = "subagent-stop"
)

// Event is one hook event: the session it belongs to and, for a tool event, the tool call.
type Event struct {
	Name           string
	Cwd            string
	SessionID      string
	AgentID        string
	AgentType      string
	TranscriptPath string
	ToolUseID      string
	// EndedCalls are the ids of the tool calls a finished batch held, empty when the runtime does not name them.
	EndedCalls []string
	Source     string
	Prompt     string
	Tool       ToolInput
	// RawTool is the whole tool input as the runtime sent it, for a decision that replaces it.
	RawTool map[string]json.RawMessage
	// Usage is the session's context use, nil on a runtime whose transcript gives it.
	Usage *Usage
	// Added is how many characters came into the agent's context after its last reading.
	Added int
	// StopActive reports that the session is already continuing because a stop hook blocked.
	StopActive      bool
	LastMessage     string
	BackgroundTasks []BackgroundTask
	// StateDir is the directory that holds Bushi's state for the install the event came from, empty when
	// it cannot be located.
	StateDir string
	// Host is what the handlers need to know of the runtime; nil is Claude Code.
	Host *Host
}

// BackgroundTask is work a session still has running when its turn ends. Type is TaskSubagent, TaskWorkflow, TaskShell
// or another name the runtime gives, empty when it gives none.
type BackgroundTask struct {
	Type string `json:"type"`
}

const (
	TaskSubagent = "subagent"
	TaskWorkflow = "workflow"
	TaskShell    = "shell"
)

// Usage is how much of its context a session uses, in tokens.
type Usage struct {
	Tokens int
	// Window is where the runtime compacts the session, zero when it does not say.
	Window int
}

// Host is what a runtime tells the handlers about itself.
type Host struct {
	// Product is the runtime's name, and Install the command that installs Bushi for it.
	Product string
	Install string
	// BackgroundOption is the shell tool's option that runs a command in the background, empty when it has none.
	BackgroundOption string
	// Unserved are the ids of the rules that are off on the runtime: its adapter lacks a hook they need, or the runtime
	// does their part itself.
	Unserved []string
	// OwnFileRules is set when the runtime's own permission list keeps its file tools off secret files. It does not keep
	// shell commands off them, which the guards still judge.
	OwnFileRules bool
	// OwnEfforts is the adapter's content.Features.OwnEfforts, for reading the Bushi config.
	OwnEfforts bool
	// RenderVersion is the version of what the runtime's adapter renders.
	RenderVersion int
	// SessionWarnings reports, for the project at cwd, settings that keep Bushi from loading; nil has none.
	SessionWarnings func(cwd string) string
}

// ToolInput is the part of a tool call Bushi's guards read.
type ToolInput struct {
	FilePath     string
	NotebookPath string
	Command      string
	// RunInBackground reports that the call returns before the command finishes.
	RunInBackground bool
	SubagentType    string
	Prompt          string
	// To is the agent a message resumes.
	To string
}

// Handler answers one event, whichever runtime sent it.
type Handler func(Event) (Decision, error)

// Decision is a hook's answer; the zero value answers nothing.
type Decision struct {
	// Deny refuses the tool call with DenyReason.
	Deny       bool
	DenyReason string
	// Block stops the session from ending, or flags a finished tool call, with BlockReason.
	Block       bool
	BlockReason string
	// UserMessage is shown to the user; Context is given to the model.
	UserMessage string
	Context     string
	// Omit are the files a finished search must leave out of its result.
	Omit []string
	// UpdatedInput replaces the whole tool input, so it carries every field of the call.
	UpdatedInput map[string]json.RawMessage
	// Text is a plain-text answer for events that take no structured reply.
	Text string
}
