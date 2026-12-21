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
	Source         string
	Prompt         string
	Tool           ToolInput
	// RawTool is the whole tool input as the runtime sent it, for a decision that replaces it.
	RawTool map[string]json.RawMessage
	// StopActive reports that the session is already continuing because a stop hook blocked.
	StopActive      bool
	LastMessage     string
	BackgroundTasks []any
	// StateDir is the directory that holds Bushi's state for the install the event came from, empty when
	// it cannot be located.
	StateDir string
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
	// UpdatedInput replaces the whole tool input, so it carries every field of the call.
	UpdatedInput map[string]json.RawMessage
	// Text is a plain-text answer for events that take no structured reply.
	Text string
}
