package claude

import (
	"encoding/json"
	"io"
	"unicode/utf8"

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
	ToolCalls            json.RawMessage            `json:"tool_calls"`
}

// DecodeEvent reads one Claude Code hook payload as the neutral event named name.
func DecodeEvent(name string, in io.Reader) (agents.Event, error) {
	// The payload names no config directory; the hook runs with the environment of the Claude Code that
	// started it, so this process's config root is that install's.
	stateDir, _ := configDir()
	if name == agents.SubagentStart || name == agents.SubagentStop {
		// Only the fields these events use: a wrong type in another must not drop a verifier's verdict.
		var s struct {
			Cwd                  string `json:"cwd"`
			SessionID            string `json:"session_id"`
			AgentID              string `json:"agent_id"`
			AgentType            string `json:"agent_type"`
			LastAssistantMessage string `json:"last_assistant_message"`
		}
		if err := json.NewDecoder(in).Decode(&s); err != nil {
			return agents.Event{}, err
		}
		return agents.Event{Name: name, Cwd: s.Cwd, SessionID: s.SessionID, AgentID: s.AgentID, AgentType: s.AgentType,
			LastMessage: s.LastAssistantMessage, StateDir: stateDir}, nil
	}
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
		To              string `json:"to"`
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
			RunInBackground: tool.RunInBackground, SubagentType: tool.SubagentType, Prompt: tool.Prompt, To: tool.To,
		},
		RawTool: w.ToolInput,
	}
	// Decoded only for Stop: a wrong type here must not fail a guard, which would let the call run.
	if name == agents.Stop {
		for raw, field := range map[*json.RawMessage]any{
			&w.StopHookActive: &e.StopActive, &w.LastAssistantMessage: &e.LastMessage, &w.BackgroundTasks: &e.BackgroundTasks,
		} {
			if len(*raw) == 0 {
				continue
			}
			if err := json.Unmarshal(*raw, field); err != nil {
				return agents.Event{}, err
			}
		}
	}
	if name == agents.PostToolBatch {
		var calls []struct {
			ID       string          `json:"tool_use_id"`
			Response json.RawMessage `json:"tool_response"`
		}
		// Calls that cannot be read only leave a failed command's files unattributed.
		_ = json.Unmarshal(w.ToolCalls, &calls)
		for _, c := range calls {
			e.EndedCalls = append(e.EndedCalls, c.ID)
			e.Added += textLength(c.Response)
		}
	}
	e.StateDir = stateDir
	return e, nil
}

// textLength is how many characters of text a tool result holds, a string or a list of blocks; images do not count.
func textLength(result json.RawMessage) int {
	var text string
	if json.Unmarshal(result, &text) == nil {
		return utf8.RuneCountInString(text)
	}
	var blocks []struct {
		Text string `json:"text"`
	}
	_ = json.Unmarshal(result, &blocks)
	n := 0
	for _, b := range blocks {
		n += utf8.RuneCountInString(b.Text)
	}
	return n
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
