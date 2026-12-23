package claude

import (
	"bytes"
	"encoding/json"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/agents"
)

func TestDecodeEventReadsEveryField(t *testing.T) {
	stateDir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", stateDir)
	stateDir, _ = filepath.EvalSymlinks(stateDir)
	payload := `{"cwd":"/w","agent_type":"bushi-writer","agent_id":"a1","session_id":"s1","transcript_path":"/t.jsonl",
		"tool_use_id":"tu1","source":"compact","prompt":"hi","stop_hook_active":true,"last_assistant_message":"done",
		"background_tasks":[{"id":"b1"}],
		"tool_input":{"file_path":"/w/a.go","notebook_path":"/w/n.ipynb","command":"ls","run_in_background":true,
		"subagent_type":"bushi-explorer","prompt":"map it","description":"kept"}}`
	e, err := DecodeEvent(agents.Stop, strings.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	want := agents.Event{
		Name: agents.Stop, Cwd: "/w", SessionID: "s1", AgentID: "a1", AgentType: "bushi-writer",
		TranscriptPath: "/t.jsonl", ToolUseID: "tu1", Source: "compact", Prompt: "hi",
		Tool: agents.ToolInput{FilePath: "/w/a.go", NotebookPath: "/w/n.ipynb", Command: "ls", RunInBackground: true,
			SubagentType: "bushi-explorer", Prompt: "map it"},
		StopActive: true, LastMessage: "done", BackgroundTasks: []any{map[string]any{"id": "b1"}},
		StateDir: stateDir,
	}
	raw := e.RawTool
	e.RawTool = nil
	if !reflect.DeepEqual(e, want) {
		t.Errorf("event = %+v\nwant    %+v", e, want)
	}
	if len(raw) != 7 || string(raw["description"]) != `"kept"` {
		t.Errorf("raw tool input = %v, want all 7 fields with description kept", raw)
	}
}

func TestDecodeEventWithoutToolInput(t *testing.T) {
	e, err := DecodeEvent(agents.Stop, strings.NewReader(`{"session_id":"s1"}`))
	if err != nil || e.RawTool != nil || e.Tool != (agents.ToolInput{}) || e.SessionID != "s1" {
		t.Errorf("event = %+v, err %v; want only the session and no tool input", e, err)
	}
	if _, err := DecodeEvent(agents.Stop, strings.NewReader("{bad")); err == nil {
		t.Error("bad JSON decoded without an error")
	}
}

// A field only the stop events use must not switch the guards off when its type is not the expected one.
func TestAWrongTypedStopFieldLeavesTheGuardsOn(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	repo := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", "-b", "main", repo).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	usedBy := map[string][]string{
		`"stop_hook_active":"x"`:     {agents.Stop},
		`"background_tasks":{}`:      {agents.Stop},
		`"last_assistant_message":1`: {agents.Stop, agents.SubagentStart, agents.SubagentStop},
	}
	for field, users := range usedBy {
		var out bytes.Buffer
		payload := `{"cwd":"` + repo + `","session_id":"s1","tool_input":{"command":"git push --force origin main"},` + field + `}`
		if err := PreToolUseBash(strings.NewReader(payload), &out); err != nil || !strings.Contains(out.String(), `"permissionDecision":"deny"`) {
			t.Errorf("force push with %s: wrote %q, err %v; want a denial", field, out.String(), err)
		}
		for name := range wireNames {
			_, err := DecodeEvent(name, strings.NewReader(payload))
			if used := slices.Contains(users, name); (err != nil) != used {
				t.Errorf("%s with %s: err %v, want an error only where the field is used", name, field, err)
			}
		}
	}
}

// The subagent events carry the verifier's verdict, which a wrong type in a field they do not use must not drop.
func TestSubagentEventsReadOnlyTheirFields(t *testing.T) {
	stateDir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", stateDir)
	stateDir, _ = filepath.EvalSymlinks(stateDir)
	for _, name := range []string{agents.SubagentStart, agents.SubagentStop} {
		want := agents.Event{Name: name, Cwd: "/w", SessionID: "s1", AgentID: "a1", AgentType: "bushi-verifier", LastMessage: "Verdict: pass", StateDir: stateDir}
		for _, field := range []string{`"source":1`, `"prompt":1`, `"transcript_path":1`, `"tool_use_id":1`, `"tool_input":"x"`, `"tool_input":{"command":1}`} {
			payload := `{"cwd":"/w","session_id":"s1","agent_id":"a1","agent_type":"bushi-verifier","last_assistant_message":"Verdict: pass",` + field + `}`
			if e, err := DecodeEvent(name, strings.NewReader(payload)); err != nil || !reflect.DeepEqual(e, want) {
				t.Errorf("%s with %s: event %+v, err %v; want %+v", name, field, e, err, want)
			}
		}
	}
}

// The codec must write the same bytes the handlers write today with hookOutput literals.
func TestEncodeDecisionMatchesHandlerOutput(t *testing.T) {
	updated := map[string]json.RawMessage{"subagent_type": json.RawMessage(`"bushi-writer"`), "model": json.RawMessage(`"opus"`)}
	tests := []struct {
		name  string
		event string
		d     agents.Decision
		want  any
	}{
		{"deny", agents.PreToolUse, agents.Decision{Deny: true, DenyReason: "no"},
			hookOutput{HookSpecificOutput: &hookSpecific{HookEventName: "PreToolUse", PermissionDecision: "deny", PermissionDecisionReason: "no"}}},
		{"stop block", agents.Stop, agents.Decision{Block: true, BlockReason: "risk", UserMessage: "note"},
			hookOutput{Decision: "block", Reason: "risk", SystemMessage: "note"}},
		{"user message only", agents.Stop, agents.Decision{UserMessage: "msg"}, hookOutput{SystemMessage: "msg"}},
		{"batch zone", agents.PostToolBatch, agents.Decision{UserMessage: "z", Context: "z"},
			hookOutput{SystemMessage: "z", HookSpecificOutput: &hookSpecific{HookEventName: "PostToolBatch", AdditionalContext: "z"}}},
		{"prompt context", agents.UserPromptSubmit, agents.Decision{UserMessage: "p", Context: "p"},
			hookOutput{SystemMessage: "p", HookSpecificOutput: &hookSpecific{HookEventName: "UserPromptSubmit", AdditionalContext: "p"}}},
		{"commit warning", agents.PreToolUse, agents.Decision{Context: "w1\nw2"},
			hookOutput{HookSpecificOutput: &hookSpecific{HookEventName: "PreToolUse", AdditionalContext: "w1\nw2"}}},
		{"post tool use", agents.PostToolUse, agents.Decision{UserMessage: "zone", Context: "ctx"},
			hookOutput{SystemMessage: "zone", HookSpecificOutput: &hookSpecific{HookEventName: "PostToolUse", AdditionalContext: "ctx"}}},
		{"session start", agents.SessionStart, agents.Decision{Context: "c"},
			hookOutput{HookSpecificOutput: &hookSpecific{HookEventName: "SessionStart", AdditionalContext: "c"}}},
		{"rewrite", agents.PreToolUse, agents.Decision{UpdatedInput: updated},
			hookOutput{HookSpecificOutput: &hookSpecific{HookEventName: "PreToolUse", UpdatedInput: updated}}},
	}
	for _, tt := range tests {
		var got, want bytes.Buffer
		if err := EncodeDecision(tt.event, tt.d, &got); err != nil {
			t.Fatalf("%s: %v", tt.name, err)
		}
		if err := json.NewEncoder(&want).Encode(tt.want); err != nil {
			t.Fatal(err)
		}
		if got.String() != want.String() {
			t.Errorf("%s: wrote %q, want %q", tt.name, got.String(), want.String())
		}
	}
}

func TestEncodeDecisionTextAndNothing(t *testing.T) {
	var out bytes.Buffer
	if err := EncodeDecision(agents.PreCompact, agents.Decision{Text: "Bushi: keep it.\n"}, &out); err != nil || out.String() != "Bushi: keep it.\n" {
		t.Errorf("text decision wrote %q, err %v", out.String(), err)
	}
	out.Reset()
	if err := EncodeDecision(agents.Stop, agents.Decision{}, &out); err != nil || out.Len() != 0 {
		t.Errorf("zero decision wrote %q, err %v; want nothing", out.String(), err)
	}
}
