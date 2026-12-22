package pi

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/agents"
)

func TestDecodeEventReadsWhatTheExtensionRelays(t *testing.T) {
	for _, tc := range []struct {
		name, event, payload string
		ok                   bool
		want                 agents.Event
	}{
		{"bash", "tool-call", `{"toolName":"bash","toolCallId":"c1/2","input":{"command":"git push","timeout":5},"cwd":"/w","sessionId":"s"}`, true,
			agents.Event{Name: agents.PreToolUse, Cwd: "/w", SessionID: "s", ToolUseID: "c1/2", Tool: agents.ToolInput{Command: "git push"}}},
		{"powershell", "tool-call", `{"toolName":"powershell","input":{"command":"git push"}}`, true, agents.Event{Name: agents.PreToolUse, Tool: agents.ToolInput{Command: "git push"}}},
		{"edit", "tool-call", `{"toolName":"edit","input":{"path":"a.go","edits":[{"oldText":"a","newText":"b"}]}}`, true, agents.Event{Name: agents.PreToolUse, Tool: agents.ToolInput{FilePath: "a.go"}}},
		{"write result", "tool-result", `{"toolName":"write","input":{"path":"a.md","content":"x"}}`, true, agents.Event{Name: agents.PostToolUse, Tool: agents.ToolInput{FilePath: "a.md"}}},
		{"failed result", "tool-result", `{"toolName":"bash","input":{"command":"git commit"},"isError":true}`, false, agents.Event{}},
		{"another tool", "tool-call", `{"toolName":"mine","input":{"command":7}}`, true, agents.Event{Name: agents.PreToolUse, ToolName: "mine"}},
		{"another tool's result", "tool-result", `{"toolName":"mine","input":{"command":7}}`, false, agents.Event{}},
		{"startup", "session-start", `{"reason":"startup"}`, true, agents.Event{Name: agents.SessionStart, Source: "startup"}},
		{"new", "session-start", `{"reason":"new"}`, true, agents.Event{Name: agents.SessionStart, Source: "startup"}},
		{"resume", "session-start", `{"reason":"resume"}`, true, agents.Event{Name: agents.SessionStart, Source: "resume"}},
		{"fork", "session-start", `{"reason":"fork"}`, true, agents.Event{Name: agents.SessionStart, Source: "resume"}},
		{"reload", "session-start", `{"reason":"reload"}`, false, agents.Event{}},
		{"typed", "input", `{"text":"yes","source":"interactive"}`, true, agents.Event{Name: agents.UserPromptSubmit, Prompt: "yes"}},
		{"sent by an extension", "input", `{"text":"yes","source":"extension"}`, false, agents.Event{}},
		{"sent by an unknown source", "input", `{"text":"yes"}`, false, agents.Event{}},
		{"completed run", "before-settle", `{"outcome":"completed","lastMessage":"Done.\nRisk: none"}`, true, agents.Event{Name: agents.Stop, LastMessage: "Done.\nRisk: none"}},
		{"failed run", "before-settle", `{"outcome":"error","lastMessage":"x"}`, false, agents.Event{}},
		{"aborted run", "before-settle", `{"outcome":"aborted","lastMessage":"x"}`, false, agents.Event{}},
		{"unknown event", "retired", `{}`, false, agents.Event{}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok, err := DecodeEvent(tc.event, strings.NewReader(tc.payload), "/agent")
			if err != nil || ok != tc.ok {
				t.Fatalf("ok = %v, err = %v", ok, err)
			}
			if !ok {
				return
			}
			if got.StateDir != "/agent" || got.Host == nil || got.Host.Product != "Pi" {
				t.Errorf("state directory %q, host %+v", got.StateDir, got.Host)
			}
			if got.Name != tc.want.Name || got.Cwd != tc.want.Cwd || got.SessionID != tc.want.SessionID || got.ToolUseID != tc.want.ToolUseID ||
				got.Tool != tc.want.Tool || tc.want.ToolName != "" && got.ToolName != tc.want.ToolName || got.Source != tc.want.Source || got.Prompt != tc.want.Prompt || got.LastMessage != tc.want.LastMessage {
				t.Errorf("got %+v, want %+v", got, tc.want)
			}
		})
	}
	for _, payload := range []string{"", "{", `{"toolName":"bash","input":{"command":7}}`} {
		if _, _, err := DecodeEvent("tool-call", strings.NewReader(payload), "/agent"); err == nil {
			t.Errorf("%q decoded without an error", payload)
		}
	}
}

func TestAFilePathIsReadAsPisToolsReadIt(t *testing.T) {
	t.Setenv("HOME", "/home/u")
	for path, want := range map[string]string{
		"a.go": "a.go", "@a.go": "a.go", "@/w/a.go": "/w/a.go", "~/a.go": "/home/u/a.go", "@~/a.go": "/home/u/a.go", "~": "/home/u",
		"/w/a\u00a0b.go": "/w/a b.go", "~u/a.go": "~u/a.go", "docs/file:notes.md": "docs/file:notes.md",
	} {
		payload, _ := json.Marshal(map[string]any{"toolName": "write", "input": map[string]any{"path": path}})
		got, ok, err := DecodeEvent("tool-call", bytes.NewReader(payload), "/agent")
		if err != nil || !ok || got.Tool.FilePath != want {
			t.Errorf("%q is read as %q (%v, %v), want %q", path, got.Tool.FilePath, ok, err, want)
		}
	}
}

func TestEncodeDecisionWritesTheExtensionsReply(t *testing.T) {
	for _, tc := range []struct {
		name string
		d    agents.Decision
		want string
	}{
		{"nothing", agents.Decision{}, ""},
		{"refusal", agents.Decision{Deny: true, DenyReason: "no"}, `{"block":true,"reason":"no"}`},
		{"context and notice", agents.Decision{Context: "c", UserMessage: "u"}, `{"context":"c","notice":"u"}`},
		{"flagged result", agents.Decision{Block: true, BlockReason: "fix it"}, `{"context":"fix it"}`},
		{"flagged result with warnings", agents.Decision{Block: true, BlockReason: "fix it", Context: "w"}, `{"context":"fix it\nw"}`},
	} {
		var out bytes.Buffer
		if err := EncodeDecision(tc.d, &out); err != nil || strings.TrimSpace(out.String()) != tc.want {
			t.Errorf("%s: %q, %v; want %q", tc.name, out.String(), err, tc.want)
		}
	}
}
