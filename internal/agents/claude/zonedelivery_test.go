package claude

import (
	"bytes"
	"encoding/json"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/pavp/bushi/internal/zones"
)

func runHook(t *testing.T, hook func(io.Reader, io.Writer) error, input map[string]any) hookOutput {
	t.Helper()
	raw, _ := json.Marshal(input)
	var out bytes.Buffer
	if err := hook(bytes.NewReader(raw), &out); err != nil {
		t.Fatal(err)
	}
	var got hookOutput
	if out.Len() == 0 {
		return got
	}
	dec := json.NewDecoder(&out)
	if err := dec.Decode(&got); err != nil || dec.More() {
		t.Fatalf("output is not one JSON object: %q, %v", out.String(), err)
	}
	return got
}

func pendHigh(t *testing.T, dir string) {
	t.Helper()
	if _, err := zones.Record(dir, zones.Observation{Time: time.Now(), Session: "s1", Used: 160_000, Window: zones.Window{Tokens: 967_000}, Zone: zones.High}); err != nil {
		t.Fatal(err)
	}
}

const highMessage = "bushi dev: context zone high: usage reached about 160K tokens of a 967K-token auto-compact window."

func assertZoneDelivered(t *testing.T, o hookOutput, event, msg string) {
	t.Helper()
	if o.SystemMessage != msg || o.HookSpecificOutput == nil || o.HookSpecificOutput.HookEventName != event || !strings.Contains(o.HookSpecificOutput.AdditionalContext, msg) {
		t.Errorf("%s output = %+v; want %q as systemMessage and context line", event, o, msg)
	}
}

func TestUserPromptSubmitDeliversAPendingZoneOnceInTheMainThread(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	if o := runHook(t, UserPromptSubmit, map[string]any{"session_id": "s1"}); o != (hookOutput{}) {
		t.Errorf("nothing pending: %+v", o)
	}
	pendHigh(t, dir)
	if o := runHook(t, UserPromptSubmit, map[string]any{"session_id": "s1", "agent_type": "bushi-writer"}); o != (hookOutput{}) {
		t.Errorf("subagent: %+v", o)
	}
	assertZoneDelivered(t, runHook(t, UserPromptSubmit, map[string]any{"session_id": "s1"}), "UserPromptSubmit", highMessage)
	if o := runHook(t, UserPromptSubmit, map[string]any{"session_id": "s1"}); o != (hookOutput{}) {
		t.Errorf("delivered twice: %+v", o)
	}
	if count, _, _ := Prompts(dir, "s1"); count != 3 {
		t.Errorf("prompts = %d, want 3", count)
	}
}

func TestPostToolBatchDeliversCriticalAtOnce(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	t.Setenv(zones.EnvWindow, "200k")
	in := map[string]any{"session_id": "s1", "transcript_path": transcript(t, assistantOn("claude-opus-5-5", 120_000))}
	if o := runHook(t, PostToolBatch, in); o != (hookOutput{}) {
		t.Errorf("high waits for a boundary: %+v", o)
	}
	in["transcript_path"] = transcript(t, assistantOn("claude-opus-5-5", 170_000))
	o := runHook(t, PostToolBatch, in)
	msg := "bushi dev: context zone critical: usage reached about 170K tokens of a 200K-token auto-compact window."
	assertZoneDelivered(t, o, "PostToolBatch", msg)
	if ctx := o.HookSpecificOutput.AdditionalContext; ctx != msg+"\nbushi dev: Context usage reached about 170K tokens, past the context backstop of 150K." {
		t.Errorf("context = %q; want the zone line and the backstop warning", ctx)
	}
	if o := runHook(t, UserPromptSubmit, map[string]any{"session_id": "s1"}); o != (hookOutput{}) {
		t.Errorf("critical delivered again at the prompt: %+v", o)
	}
}

func TestPostToolUseBashDeliversAPendingZoneAfterACommit(t *testing.T) {
	dir := withBushiConfig(t)
	repo := repoOnBranch(t, "feat/demo")
	pendHigh(t, dir)
	in := func(cmd, agent string) map[string]any {
		return map[string]any{"cwd": repo, "session_id": "s1", "agent_type": agent, "tool_input": map[string]any{"command": cmd}}
	}
	if o := runHook(t, PostToolUseBash, in("git status", "")); o != (hookOutput{}) {
		t.Errorf("no commit landed: %+v", o)
	}
	commit := func(name string) string {
		stage(t, repo, name, "a\n")
		cmd := `echo "Risk: none" && git commit -m "feat: ` + name + `"`
		if got := runPreToolUseBash(t, repo, cmd, ""); got != "" {
			t.Fatalf("pre-check denied: %q", got)
		}
		gitIn(t, repo, "commit", "-q", "-m", "feat: "+name)
		return cmd
	}
	if o := runHook(t, PostToolUseBash, in(commit("a.txt"), "bushi-writer")); o != (hookOutput{}) {
		t.Errorf("subagent: %+v", o)
	}
	cmd := commit("b.txt")
	assertZoneDelivered(t, runHook(t, PostToolUseBash, in(cmd, "")), "PostToolUse", highMessage)
	if o := runHook(t, PostToolUseBash, in(cmd, "")); o != (hookOutput{}) {
		t.Errorf("delivered twice: %+v", o)
	}
}

func TestPostToolUseBashDeliversAZoneOnlyOnTheCallWhereTheCommitLanded(t *testing.T) {
	dir := withBushiConfig(t)
	repo := repoOnBranch(t, "feat/demo")
	in := func(cmd string) map[string]any {
		return map[string]any{"cwd": repo, "session_id": "s1", "tool_input": map[string]any{"command": cmd}}
	}
	stage(t, repo, "a.txt", "a\n")
	cmd := `echo "Risk: none" && git commit -m "feat: a"`
	if got := runPreToolUseBash(t, repo, cmd, ""); got != "" {
		t.Fatalf("pre-check denied: %q", got)
	}
	gitIn(t, repo, "commit", "-q", "-m", "feat: a")
	if o := runHook(t, PostToolUseBash, in(cmd)); o != (hookOutput{}) {
		t.Errorf("nothing pending: %+v", o)
	}
	pendHigh(t, dir)
	if o := runHook(t, PostToolUseBash, in("git status")); o != (hookOutput{}) {
		t.Errorf("delivered mid-unit, on a later git call: %+v", o)
	}
	assertZoneDelivered(t, runHook(t, UserPromptSubmit, map[string]any{"session_id": "s1"}), "UserPromptSubmit", highMessage)
}

func TestSessionStartCompactReemitsTheCurrentZone(t *testing.T) {
	dir := withBushiConfig(t)
	pendHigh(t, dir)
	if o := runHook(t, SessionStart, map[string]any{"session_id": "s1", "source": "compact", "agent_type": "bushi-writer"}); o != (hookOutput{}) {
		t.Errorf("subagent: %+v", o)
	}
	runHook(t, UserPromptSubmit, map[string]any{"session_id": "s1"})
	for range 2 {
		assertZoneDelivered(t, runHook(t, SessionStart, map[string]any{"session_id": "s1", "source": "compact", "cwd": t.TempDir()}), "SessionStart", highMessage)
	}
	if o := runHook(t, SessionStart, map[string]any{"session_id": "s1", "source": "clear", "cwd": t.TempDir()}); o != (hookOutput{}) {
		t.Errorf("clear: %+v", o)
	}
}
