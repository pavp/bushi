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
	// ContextReport is the user's request to see the session's context; no runtime sends it by itself.
	ContextReport = "context-report"
)

// Event is one hook event: the session it belongs to and, for a tool event, the tool call.
type Event struct {
	Name      string
	Cwd       string
	SessionID string
	AgentID   string
	AgentType string
	// AgentTasks is what the agent was told, its launch first; empty for Claude Code, whose transcript has it.
	AgentTasks     []string
	TranscriptPath string
	ToolUseID      string
	// ToolName is the tool as the runtime names it; Claude Code checks its own permission rules, so its codec
	// leaves it empty.
	ToolName string
	Source   string
	Prompt   string
	Tool     ToolInput
	// RawTool is the whole tool input as the runtime sent it, for a decision that replaces it.
	RawTool map[string]json.RawMessage
	// StopActive reports that the session is already continuing because a stop hook blocked.
	StopActive      bool
	LastMessage     string
	BackgroundTasks []any
	// OneAnswer reports that the runtime exits after this answer, and RunningJobs how many background commands
	// it runs; Claude Code decides on both itself, so its codec leaves them empty.
	OneAnswer   bool
	RunningJobs int
	// Jobs describes each background command that runs, for the context report.
	Jobs []string
	// Usage is the session's context usage as the runtime reports it; nil when it has to be read from the
	// transcript.
	Usage *Usage
	// NoScreen reports that the runtime cannot show the user a question, and SessionRules what the user allowed for
	// this session; both are empty for Claude Code, which asks by itself.
	NoScreen     bool
	SessionRules []string
	// PermissionMode is the mode the session is in, empty when it has none yet.
	PermissionMode string
	// StateDir is the directory that holds Bushi's state for the install the event came from, empty when
	// it cannot be located.
	StateDir string
	// Host is what the handlers need to know of the runtime; nil is Claude Code.
	Host *Host
}

// Usage is how many tokens a session's context holds, and the size the zones measure them against.
type Usage struct {
	Used   int
	Window int
	// Unmeasured reports that Used is not known yet, and CompactsAt is the size at which the runtime compacts the
	// session, nil when it never does by itself. Only the context report reads them.
	Unmeasured bool
	CompactsAt *int
	// Source says where Window comes from, for the zone log.
	Source string
}

// Host is what a runtime tells the handlers about itself.
type Host struct {
	// Product is the runtime's name, and Install the command that installs Bushi for it.
	Product string
	Install string
	// BackgroundOption is the shell tool's option, or the tool, that runs a command in the background, empty when
	// there is none.
	BackgroundOption string
	// NoVerifier says how high-risk commits get checked on a runtime that cannot launch a bushi-verifier.
	NoVerifier string
	// ZoneWindow names what the context zones measure usage against, in the messages about them.
	ZoneWindow string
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
	// AgentID is the id the launched agent will have, on a runtime that gives it before the launch.
	AgentID string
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
	// Question makes a tool call wait for the user, on a runtime that does not ask by itself.
	Question *Question
	// PermissionMode is the mode a session that starts is in, on a runtime whose modes Bushi keeps.
	PermissionMode string
	// Text is a plain-text answer for events that take no structured reply.
	Text string
}

// Question is what the user reads before a tool call runs. Rule is what an answer for the whole session allows, a rule a line, empty
// when only this call can be; Refusal is what the model reads after a no.
type Question struct{ Text, Rule, Refusal string }
