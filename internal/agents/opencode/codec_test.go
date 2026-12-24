package opencode

import (
	"bytes"
	"reflect"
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

func TestEncodeDecisionOmitsEmptyFields(t *testing.T) {
	for _, c := range []struct {
		d    agents.Decision
		want string
	}{
		{agents.Decision{}, `{}`},
		{agents.Decision{Deny: true, DenyReason: "no"}, `{"deny":true,"reason":"no"}`},
		{agents.Decision{UserMessage: "seen", Context: "told"}, `{"notice":"seen","context":"told"}`},
	} {
		var out bytes.Buffer
		if err := EncodeDecision(c.d, &out); err != nil || strings.TrimSpace(out.String()) != c.want {
			t.Errorf("EncodeDecision(%+v) = %q, %v; want %s", c.d, out.String(), err, c.want)
		}
	}
}
