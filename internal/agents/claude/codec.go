package claude

import (
	"encoding/json"
	"io"

	"github.com/pavp/bushi/internal/agents"
)

// wireNames maps the neutral event names to Claude Code's hookEventName values.
var wireNames = map[string]string{
	agents.PreToolUse:       "PreToolUse",
	agents.PostToolUse:      "PostToolUse",
	agents.PostToolBatch:    "PostToolBatch",
	agents.Stop:             "Stop",
	agents.SessionStart:     "SessionStart",
	agents.UserPromptSubmit: "UserPromptSubmit",
	agents.PreCompact:       "PreCompact",
	agents.SubagentStart:    "SubagentStart",
	agents.SubagentStop:     "SubagentStop",
}

type wireEvent struct {
	Cwd                  string                     `json:"cwd"`
	AgentType            string                     `json:"agent_type"`
	AgentID              string                     `json:"agent_id"`
	SessionID            string                     `json:"session_id"`
	TranscriptPath       string                     `json:"transcript_path"`
	ToolUseID            string                     `json:"tool_use_id"`
	Source               string                     `json:"source"`
	Prompt               string                     `json:"prompt"`
	ToolInput            map[string]json.RawMessage `json:"tool_input"`
	StopHookActive       json.RawMessage            `json:"stop_hook_active"`
	LastAssistantMessage json.RawMessage            `json:"last_assistant_message"`
	BackgroundTasks      json.RawMessage            `json:"background_tasks"`
}

// DecodeEvent reads one Claude Code hook payload as the neutral event named name.
func DecodeEvent(name string, in io.Reader) (agents.Event, error) {
	var w wireEvent
	if err := json.NewDecoder(in).Decode(&w); err != nil {
		return agents.Event{}, err
	}
	var tool struct {
		FilePath        string `json:"file_path"`
		NotebookPath    string `json:"notebook_path"`
		Command         string `json:"command"`
		RunInBackground bool   `json:"run_in_background"`
		SubagentType    string `json:"subagent_type"`
		Prompt          string `json:"prompt"`
	}
	if w.ToolInput != nil {
		raw, _ := json.Marshal(w.ToolInput)
		if err := json.Unmarshal(raw, &tool); err != nil {
			return agents.Event{}, err
		}
	}
	e := agents.Event{
		Name: name, Cwd: w.Cwd, SessionID: w.SessionID, AgentID: w.AgentID, AgentType: w.AgentType,
		TranscriptPath: w.TranscriptPath, ToolUseID: w.ToolUseID, Source: w.Source, Prompt: w.Prompt,
		Tool: agents.ToolInput{
			FilePath: tool.FilePath, NotebookPath: tool.NotebookPath, Command: tool.Command,
			RunInBackground: tool.RunInBackground, SubagentType: tool.SubagentType, Prompt: tool.Prompt,
		},
		RawTool: w.ToolInput,
	}
	// Decoded only for the events that use them: a wrong type here must not fail a guard, which would let the call run.
	fields := map[*json.RawMessage]any{}
	switch name {
	case agents.Stop:
		fields[&w.StopHookActive], fields[&w.BackgroundTasks] = &e.StopActive, &e.BackgroundTasks
		fallthrough
	case agents.SubagentStart, agents.SubagentStop:
		fields[&w.LastAssistantMessage] = &e.LastMessage
	}
	for raw, field := range fields {
		if len(*raw) == 0 {
			continue
		}
		if err := json.Unmarshal(*raw, field); err != nil {
			return agents.Event{}, err
		}
	}
	// The payload names no config directory; the hook runs with the environment of the Claude Code that
	// started it, so this process's config root is that install's.
	e.StateDir, _ = configDir()
	return e, nil
}

// EncodeDecision writes d as Claude Code's reply to the event named name; the zero decision writes nothing.
func EncodeDecision(name string, d agents.Decision, out io.Writer) error {
	if d.Text != "" {
		_, err := io.WriteString(out, d.Text)
		return err
	}
	o := hookOutput{SystemMessage: d.UserMessage}
	if d.Block {
		o.Decision, o.Reason = "block", d.BlockReason
	}
	if d.Deny || d.Context != "" || d.UpdatedInput != nil {
		o.HookSpecificOutput = &hookSpecific{HookEventName: wireNames[name], AdditionalContext: d.Context, UpdatedInput: d.UpdatedInput}
		if d.Deny {
			o.HookSpecificOutput.PermissionDecision, o.HookSpecificOutput.PermissionDecisionReason = "deny", d.DenyReason
		}
	}
	if o == (hookOutput{}) {
		return nil
	}
	return json.NewEncoder(out).Encode(o)
}
