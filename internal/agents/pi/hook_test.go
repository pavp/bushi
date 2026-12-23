package pi

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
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
		{"background", "tool-call", `{"toolName":"bash_background","input":{"command":"npm test"},"mode":"tui","runningJobs":3}`, true,
			agents.Event{Name: agents.PreToolUse, ToolName: "bash_background", Tool: agents.ToolInput{Command: "npm test", RunInBackground: true}, RunningJobs: 3}},
		{"print mode", "tool-call", `{"toolName":"bash","input":{"command":"ls"},"mode":"print"}`, true, agents.Event{Name: agents.PreToolUse, Tool: agents.ToolInput{Command: "ls"}, OneAnswer: true}},
		{"json mode", "tool-call", `{"toolName":"bash","input":{"command":"ls"},"mode":"json"}`, true, agents.Event{Name: agents.PreToolUse, Tool: agents.ToolInput{Command: "ls"}, OneAnswer: true}},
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
		{"compacted", "compacted", `{"cwd":"/w"}`, true, agents.Event{Name: agents.PreCompact, Cwd: "/w", Source: "compact"}},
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
				got.Tool != tc.want.Tool || tc.want.ToolName != "" && got.ToolName != tc.want.ToolName || got.Source != tc.want.Source || got.Prompt != tc.want.Prompt || got.LastMessage != tc.want.LastMessage ||
				got.OneAnswer != tc.want.OneAnswer || got.RunningJobs != tc.want.RunningJobs {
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

func TestTheZoneWindowIsTheSizeAtWhichPiCompacts(t *testing.T) {
	const usage = `"usage":{"tokens":50000,"contextWindow":200000,"percent":25}`
	for _, tc := range []struct {
		name, payload string
		window        int
	}{
		{"defaults", usage, 183616},
		{"reserve", usage + `,"compaction":{"reserveTokens":50000}`, 150000},
		{"reserve of the model", usage + `,"model":"p/a/b","compaction":{"reserveTokens":50000,"modelOverrides":{"p/a/b":{"reserveTokens":80000},"p/c":{"reserveTokens":1}}}`, 120000},
		{"override without a reserve", usage + `,"model":"p/a/b","compaction":{"reserveTokens":50000,"modelOverrides":{"p/a/b":{"keepRecentTokens":1}}}`, 150000},
		{"compaction off", usage + `,"compaction":{"enabled":false,"reserveTokens":50000}`, 200000},
		{"reserve over the window", usage + `,"compaction":{"reserveTokens":300000}`, 200000},
		{"unknown tokens", `"usage":{"tokens":null,"contextWindow":200000}`, 0},
		{"no usage", `"model":"p/a/b"`, 0},
	} {
		e, ok, err := DecodeEvent("turn-end", strings.NewReader("{"+tc.payload+"}"), "/agent")
		if err != nil || ok != (tc.window > 0) || e.Name != agents.PostToolBatch {
			t.Errorf("%s: %q, %v, %v", tc.name, e.Name, ok, err)
			continue
		}
		if ok && (e.Usage == nil || e.Usage.Used != 50000 || e.Usage.Window != tc.window) {
			t.Errorf("%s: %+v, want a window of %d", tc.name, e.Usage, tc.window)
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

// Pi 1.11.0 stopped dropping a leading @ and turning Unicode spaces into plain ones.
func TestAFilePathIsReadAsPi111Does(t *testing.T) {
	t.Setenv("HOME", "/home/u")
	dir := t.TempDir()
	for _, name := range []string{"@both.md", "both.md", "wide\u3000both.md", "wide both.md", "plain only.md", "at 9.41\u202fAM.png", "d\u2019accord.md"} {
		if err := os.WriteFile(filepath.Join(dir, name), nil, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink("gone", filepath.Join(dir, "link\u00a0gone.md")); err != nil {
		t.Fatal(err)
	}
	// Pi drops a .. together with the name before it, whatever that name is on the disk.
	if err := os.Symlink(t.TempDir(), filepath.Join(dir, "elsewhere")); err != nil {
		t.Fatal(err)
	}
	const all, existing = "write edit read grep find ls", "edit read grep find ls"
	for _, tc := range []struct{ tools, version, path, want string }{
		{all, "1.11.0", "@both.md", "@both.md"},
		{all, "1.11.0", "@missing.md", "@missing.md"},
		{all, "1.11.0", "~/a.go", "/home/u/a.go"},
		{all, "1.11.0", "@~/a.go", "@~/a.go"},
		{all, "1.11.0", "wide\u3000both.md", "wide\u3000both.md"},
		{"write", "1.11.0", "plain\u3000only.md", "plain\u3000only.md"},
		{existing, "1.11.0", "plain\u3000only.md", "plain only.md"},
		{existing, "1.11.0", filepath.Join(dir, "plain\u3000only.md"), filepath.Join(dir, "plain only.md")},
		{existing, "1.11.0", dir + "/both.md/../plain\u3000only.md", dir + "/both.md/../plain only.md"},
		{existing, "1.11.0", dir + "/missing/../plain\u3000only.md", dir + "/missing/../plain only.md"},
		{existing, "1.11.0", dir + "/elsewhere/../plain\u3000only.md", dir + "/elsewhere/../plain only.md"},
		{existing, "1.11.0", "missing/../plain\u3000only.md", "missing/../plain only.md"},
		{existing, "1.11.0", "none\u3000here.md", "none\u3000here.md"},
		{existing, "1.11.0", "at 9.41 AM.png", "at 9.41\u202fAM.png"},
		{existing, "1.11.0", "d'accord.md", "d\u2019accord.md"},
		{existing, "1.11.0", "link\u00a0gone.md", "link\u00a0gone.md"},
		{all, "1.12.3", "@both.md", "@both.md"},
		{all, "1.10.0", "@both.md", "both.md"},
		{all, "1.10.0", "wide\u3000both.md", "wide both.md"},
	} {
		for _, tool := range strings.Fields(tc.tools) {
			payload, _ := json.Marshal(map[string]any{"cwd": dir, "piVersion": tc.version, "toolName": tool, "input": map[string]any{"path": tc.path}})
			got, ok, err := DecodeEvent("tool-call", bytes.NewReader(payload), "/agent")
			path, _ := field(got.RawTool, "path")
			if err != nil || !ok || path != tc.want {
				t.Errorf("%s of %q on Pi %s is read as %q (%v, %v), want %q", tool, tc.path, tc.version, path, ok, err, tc.want)
			}
			if (tool == "write" || tool == "edit") && got.Tool.FilePath != tc.want {
				t.Errorf("the guards check %q for the %s of %q on Pi %s, want %q", got.Tool.FilePath, tool, tc.path, tc.version, tc.want)
			}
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
		{"plain text", agents.Decision{Text: "t\n"}, `{"context":"t"}`},
		{"flagged result", agents.Decision{Block: true, BlockReason: "fix it"}, `{"context":"fix it"}`},
		{"flagged result with warnings", agents.Decision{Block: true, BlockReason: "fix it", Context: "w"}, `{"context":"fix it\nw"}`},
	} {
		var out bytes.Buffer
		if err := EncodeDecision(tc.d, &out); err != nil || strings.TrimSpace(out.String()) != tc.want {
			t.Errorf("%s: %q, %v; want %q", tc.name, out.String(), err, tc.want)
		}
	}
}
