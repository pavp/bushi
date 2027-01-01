package opencode

import (
	"bytes"
	"encoding/json"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/agents"
)

func TestDecodeEventReadsAShellCall(t *testing.T) {
	t.Setenv("HOME", "/home/me")
	event := func(change func(*agents.Event)) agents.Event {
		e := agents.Event{Name: agents.PreToolUse, Cwd: "/repo", SessionID: "main", ToolUseID: "c1", StateDir: "/cfg", Host: &Host, Tool: agents.ToolInput{Command: "git push"}}
		change(&e)
		return e
	}
	for _, c := range []struct {
		name, session, input string
		want                 agents.Event
	}{
		{"main session", `"sessionID":"main"`, `"timeout":"soon"`, event(func(*agents.Event) {})},
		{"child session", `"sessionID":"child","parentID":"main"`, `"background":true`, event(func(e *agents.Event) {
			e.AgentID, e.AgentType, e.Tool.RunInBackground = "child", "bushi-writer", true
		})},
		{"absolute workdir", `"sessionID":"main"`, `"workdir":"/other"`, event(func(e *agents.Event) { e.Cwd = "/other" })},
		{"home workdir", `"sessionID":"main"`, `"workdir":"~"`, event(func(e *agents.Event) { e.Cwd = "/home/me" })},
		{"workdir under home", `"sessionID":"main"`, `"workdir":"~/repo"`, event(func(e *agents.Event) { e.Cwd = "/home/me/repo" })},
		{"workdir with a tilde in its name", `"sessionID":"main"`, `"workdir":"~other"`, event(func(e *agents.Event) { e.Cwd = "/repo/~other" })},
		{"relative workdir", `"sessionID":"main"`, `"workdir":"sub"`, event(func(e *agents.Event) { e.Cwd = "/repo/sub" })},
	} {
		t.Run(c.name, func(t *testing.T) {
			in := `{` + c.session + `,"agent":"bushi-writer","callID":"c1","cwd":"/repo","configDir":"/cfg","tool":"shell","input":{"command":"git push",` + c.input + `}}`
			if got, err := DecodeEvent(agents.PreToolUse, strings.NewReader(in)); err != nil || !reflect.DeepEqual(got, c.want) {
				t.Errorf("DecodeEvent = %+v, %v; want %+v", got, err, c.want)
			}
		})
	}
}

func TestDecodeEventReadsACommandStillRunning(t *testing.T) {
	for payload, want := range map[string][]agents.BackgroundTask{
		`{"sessionID":"s1","commandRunning":true}`: {{Type: agents.TaskShell}},
		`{"sessionID":"s1"}`:                       nil,
	} {
		e, err := DecodeEvent(agents.Stop, strings.NewReader(payload))
		if err != nil || !slices.Equal(e.BackgroundTasks, want) {
			t.Errorf("%s: %+v, %v; want %+v", payload, e.BackgroundTasks, err, want)
		}
	}
}

func TestDecodeEventReadsTheWindowOpenCodeCompactsAt(t *testing.T) {
	for limit, want := range map[int]int{0: 0, 20_000: 17_000, 100_000: 84_000, 432_000: 367_200} {
		in := fmt.Sprintf(`{"sessionID":"main","cwd":"/repo","configDir":"/cfg","usage":{"tokens":5,"limit":%d}}`, limit)
		got, err := DecodeEvent(agents.PostToolBatch, strings.NewReader(in))
		if err != nil || got.Usage == nil || *got.Usage != (agents.Usage{Tokens: 5, Window: want}) {
			t.Errorf("limit %d: usage %+v, %v; want window %d", limit, got.Usage, err, want)
		}
	}
}

func TestDecodeEditsNamesEveryFileACallTouches(t *testing.T) {
	t.Setenv("HOME", "/home/me")
	patch := "*** Begin Patch\n*** Add File: new.go\n+*** Delete File: text\n*** Update File: ~/a.go\r\n*** Move to: /other/b.go\n@@\n-x\n+y\n  *** Delete File: old.go  \n*** End Patch"
	for _, c := range []struct {
		input any
		want  []string
	}{
		{map[string]any{"path": "a.go", "oldString": "x"}, []string{"/repo/a.go"}},
		{map[string]any{"path": "/other/a.go", "content": "x"}, []string{"/other/a.go"}},
		{map[string]any{"path": "~/a.go"}, []string{"/home/me/a.go"}},
		{map[string]any{"patchText": patch}, []string{"/repo/new.go", "/home/me/a.go", "/other/b.go", "/repo/old.go"}},
		{map[string]any{"patchText": "*** Update File: a.go\n*** Update File: b.go\n*** Update File: /repo/a.go"}, []string{"/repo/a.go", "/repo/b.go"}},
		{map[string]any{"patchText": "nonsense"}, nil},
	} {
		in, err := json.Marshal(map[string]any{"sessionID": "child", "parentID": "main", "agent": "bushi-writer", "callID": "c1", "cwd": "/repo", "configDir": "/cfg", "input": c.input})
		if err != nil {
			t.Fatal(err)
		}
		dir, got, err := DecodeEdits(agents.PreToolUse, bytes.NewReader(in))
		var want []agents.Event
		for _, path := range c.want {
			want = append(want, agents.Event{Name: agents.PreToolUse, Cwd: "/repo", SessionID: "main", AgentID: "child", AgentType: "bushi-writer", ToolUseID: "c1", StateDir: "/cfg", Host: &Host, Tool: agents.ToolInput{FilePath: path}})
		}
		if err != nil || dir != "/cfg" || !reflect.DeepEqual(got, want) {
			t.Errorf("DecodeEdits(%v) = %+v, %v; want %+v", c.input, got, err, want)
		}
	}
}

func TestEncodeDecisionOmitsEmptyFields(t *testing.T) {
	for _, c := range []struct {
		d    agents.Decision
		want string
	}{
		{agents.Decision{}, `{}`},
		{agents.Decision{Deny: true, DenyReason: "no"}, `{"deny":true,"reason":"no"}`},
		{agents.Decision{Block: true, BlockReason: "not yet"}, `{"block":true,"reason":"not yet"}`},
		{agents.Decision{Text: "keep"}, `{"text":"keep"}`},
		{agents.Decision{UserMessage: "seen", Context: "told"}, `{"notice":"seen","context":"told"}`},
	} {
		var out bytes.Buffer
		if err := EncodeDecision(c.d, &out); err != nil || strings.TrimSpace(out.String()) != c.want {
			t.Errorf("EncodeDecision(%+v) = %q, %v; want %s", c.d, out.String(), err, c.want)
		}
	}
}
