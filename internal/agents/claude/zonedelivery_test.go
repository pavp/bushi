package claude

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pavp/bushi/internal/hooklog"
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

func TestPostToolBatchDeliversHighAndCriticalAtOnce(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	t.Setenv(zones.EnvWindow, "200k")
	in := map[string]any{"session_id": "s1", "transcript_path": transcript(t, assistantOn("claude-opus-5-5", 120_000))}
	assertZoneDelivered(t, runHook(t, PostToolBatch, in), "PostToolBatch", "bushi dev: context zone high: usage reached about 120K tokens of a 200K-token auto-compact window.")
	in["transcript_path"] = transcript(t, assistantOn("claude-opus-5-5", 170_000))
	o := runHook(t, PostToolBatch, in)
	msg := "bushi dev: context zone critical: usage reached about 170K tokens of a 200K-token auto-compact window."
	assertZoneDelivered(t, o, "PostToolBatch", msg)
	if ctx := o.HookSpecificOutput.AdditionalContext; ctx != msg {
		t.Errorf("context = %q; want the zone line alone", ctx)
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

func TestSessionStartCompactDropsTheZoneReadBeforeIt(t *testing.T) {
	dir := withBushiConfig(t)
	start := func(source, agent string) hookOutput {
		return runHook(t, SessionStart, map[string]any{"session_id": "s1", "source": source, "agent_type": agent, "cwd": t.TempDir()})
	}
	pendHigh(t, dir)
	start("compact", "bushi-writer")
	if o := start("resume", ""); strings.Contains(o.SystemMessage, "context zone") {
		t.Errorf("resume told the zone: %+v", o)
	}
	if z, _ := zones.Current(dir, "s1"); z != zones.High {
		t.Errorf("zone after a subagent's compaction and a resume = %q, want high kept", z)
	}
	if o := start("compact", ""); o.SystemMessage != "" || o.HookSpecificOutput != nil && strings.Contains(o.HookSpecificOutput.AdditionalContext, "context zone") {
		t.Errorf("a compaction repeated the zone read before it: %+v", o)
	}
	if z, ok := zones.Current(dir, "s1"); ok {
		t.Errorf("zone %s outlived the compaction", z)
	}
	if o := runHook(t, UserPromptSubmit, map[string]any{"session_id": "s1"}); o != (hookOutput{}) {
		t.Errorf("the zone read before the compaction was still pending: %+v", o)
	}
	if log, _ := os.ReadFile(hooklog.Path(dir)); len(log) != 0 {
		t.Errorf("hook log: %s", log)
	}
}

func TestStopTellsTheUserAZoneTheAnswerCrossedAndTheNextPromptTellsTheModel(t *testing.T) {
	msg := "bushi dev: context zone high: usage reached about 120K tokens of a 200K-token auto-compact window."
	for _, tt := range []struct {
		name    string
		repo    bool
		risky   bool
		active  bool
		blocked bool
	}{
		{name: "in a repository", repo: true},
		{name: "outside a repository"},
		{name: "after a stop that was refused", repo: true, active: true},
		{name: "on a stop that is refused", repo: true, risky: true, blocked: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			withBushiConfig(t)
			t.Setenv(zones.EnvWindow, "200k")
			cwd := t.TempDir()
			if tt.repo {
				cwd = repoOnBranch(t, "feat/demo")
				runSessionStart(t, map[string]any{"session_id": "s1", "cwd": cwd, "source": "startup"})
			}
			if tt.risky {
				if err := os.WriteFile(filepath.Join(cwd, "go.mod"), []byte("module x\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			in := map[string]any{"session_id": "s1", "cwd": cwd, "stop_hook_active": tt.active, "last_assistant_message": "Risk: none", "transcript_path": transcript(t, assistantOn("claude-opus-5-5", 120_000))}
			o := runStop(t, in)
			if o.SystemMessage != msg || o.HookSpecificOutput != nil || (o.Decision == "block") != tt.blocked || strings.Contains(o.Reason, "context zone") {
				t.Errorf("Stop = %+v; want %q for the user alone, blocked %v", o, msg, tt.blocked)
			}
			if o := runStop(t, in); strings.Contains(o.SystemMessage, "context zone") {
				t.Errorf("Stop told it twice: %+v", o)
			}
			o = runHook(t, UserPromptSubmit, map[string]any{"session_id": "s1"})
			if o.SystemMessage != "" || o.HookSpecificOutput == nil || o.HookSpecificOutput.AdditionalContext != msg {
				t.Errorf("next prompt = %+v; want %q for the model alone", o, msg)
			}
			if o := runHook(t, UserPromptSubmit, map[string]any{"session_id": "s1"}); o != (hookOutput{}) {
				t.Errorf("the model was told twice: %+v", o)
			}
		})
	}
}

func TestStopStaysSilentWithoutANewZoneToTell(t *testing.T) {
	high := assistantOn("claude-opus-5-5", 120_000)
	for name, tt := range map[string]struct {
		path  string
		agent string
		told  bool
	}{
		"no transcript path":              {},
		"a missing transcript":            {path: filepath.Join(t.TempDir(), "none.jsonl")},
		"usage in an unknown shape":       {path: transcript(t, `{"type":"assistant","message":{"tokens":5}}`)},
		"nothing after a compaction":      {path: transcript(t, high, `{"type":"system","subtype":"compact_boundary"}`)},
		"zone elevated":                   {path: transcript(t, assistantOn("claude-opus-5-5", 80_000))},
		"a subagent":                      {path: transcript(t, high), agent: "bushi-writer"},
		"a zone the last batch delivered": {path: transcript(t, high), told: true},
	} {
		t.Run(name, func(t *testing.T) {
			withBushiConfig(t)
			t.Setenv(zones.EnvWindow, "200k")
			in := map[string]any{"session_id": "s1", "cwd": t.TempDir(), "agent_type": tt.agent, "transcript_path": tt.path}
			if tt.told {
				runHook(t, PostToolBatch, in)
			}
			if o := runStop(t, in); o != (hookOutput{}) {
				t.Errorf("Stop = %+v", o)
			}
			if o := runHook(t, UserPromptSubmit, map[string]any{"session_id": "s1"}); o != (hookOutput{}) {
				t.Errorf("next prompt = %+v", o)
			}
		})
	}
}

func TestAZoneToldAtStopReachesTheModelAloneFromTheNextBatch(t *testing.T) {
	withBushiConfig(t)
	t.Setenv(zones.EnvWindow, "200k")
	in := map[string]any{"session_id": "s1", "cwd": t.TempDir(), "transcript_path": transcript(t, assistantOn("claude-opus-5-5", 120_000))}
	runStop(t, in)
	if o := runHook(t, PostToolBatch, in); o.SystemMessage != "" || o.HookSpecificOutput == nil || !strings.Contains(o.HookSpecificOutput.AdditionalContext, "context zone high") {
		t.Errorf("batch after Stop = %+v; want the zone for the model alone", o)
	}
	in["transcript_path"] = transcript(t, assistantOn("claude-opus-5-5", 170_000))
	assertZoneDelivered(t, runHook(t, PostToolBatch, in), "PostToolBatch", "bushi dev: context zone critical: usage reached about 170K tokens of a 200K-token auto-compact window.")
}
