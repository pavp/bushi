package claude

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/pavp/bushi/internal/content"
)

func sentTaskRules(t *testing.T, context string) bool {
	t.Helper()
	rules, err := content.TaskDocumentRules()
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(context, rules); n > 1 {
		t.Errorf("the rules are sent %d times in one output", n)
	}
	return strings.Contains(context, rules)
}

func contextOf(o hookOutput) string {
	if o.HookSpecificOutput == nil {
		return ""
	}
	return o.HookSpecificOutput.AdditionalContext
}

func TestASessionThatFindsATaskDocumentGetsItsRules(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/demo")
	bash := map[string]any{"cwd": repo, "session_id": "s1", "tool_name": "Bash", "tool_input": map[string]any{"command": "ls"}}
	if sentTaskRules(t, runSessionStart(t, map[string]any{"cwd": repo, "session_id": "s1", "source": "startup"})) {
		t.Error("a branch without a task document got the rules")
	}
	if sentTaskRules(t, contextOf(runHook(t, PostToolUseBash, bash))) {
		t.Error("a command on a branch without a task document sent the rules")
	}
	putDoc(t, repo, "demo", hookDoc)
	for _, source := range []string{"startup", "resume", "compact", "clear"} {
		if !sentTaskRules(t, runSessionStart(t, map[string]any{"cwd": repo, "session_id": "s2", "source": source})) {
			t.Errorf("source %s: the rules were not sent", source)
		}
	}
	bash["session_id"] = "s2"
	if sentTaskRules(t, contextOf(runHook(t, PostToolUseBash, bash))) {
		t.Error("the rules were sent again after the session start sent them")
	}
}

func TestTheCallThatCreatesATaskDocumentSendsItsRulesOnce(t *testing.T) {
	for _, first := range []string{"Bash", "Write"} {
		t.Run(first, func(t *testing.T) {
			withBushiConfig(t)
			repo := repoOnBranch(t, "feat/demo")
			doc := putDoc(t, repo, "demo", hookDoc)
			call := func(tool, agent string) string {
				input := map[string]any{"cwd": repo, "session_id": "s1", "tool_name": tool, "tool_input": map[string]any{"command": "bushi task new demo", "file_path": doc}}
				if agent != "" {
					input["agent_id"], input["agent_type"] = "a1", agent
				}
				if tool == "Bash" {
					return contextOf(runHook(t, PostToolUseBash, input))
				}
				return contextOf(runHook(t, PostToolUse, input))
			}
			if sentTaskRules(t, call(first, "bushi-writer")) {
				t.Error("an agent got the rules, which are the main thread's")
			}
			if !sentTaskRules(t, call(first, "")) {
				t.Error("the first call after the document appeared did not send the rules")
			}
			for _, tool := range []string{"Bash", "Write"} {
				if sentTaskRules(t, call(tool, "")) {
					t.Errorf("%s sent the rules a second time", tool)
				}
			}
		})
	}
}

func TestAnInvalidFirstDocumentStillGetsTheRules(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/demo")
	doc := putDoc(t, repo, "demo", "not a task document\n")
	got := runHook(t, PostToolUse, map[string]any{"cwd": repo, "session_id": "s1", "tool_name": "Write", "tool_input": map[string]any{"file_path": doc}})
	if got.Decision != "block" || !strings.Contains(got.Reason, "is invalid; fix it now") || !sentTaskRules(t, contextOf(got)) {
		t.Errorf("decision %q, reason %q, context %q", got.Decision, got.Reason, contextOf(got))
	}
}

func TestRulesThatCannotBeRecordedAreSentOnlyByTheCommandThatCreatesTheDocument(t *testing.T) {
	dir := withBushiConfig(t)
	repo := repoOnBranch(t, "feat/demo")
	doc := putDoc(t, repo, "demo", hookDoc)
	// A file where the state directory belongs keeps the record from being written, for any user.
	if err := os.WriteFile(filepath.Join(dir, "bushi"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	bash := func(command string) string {
		return contextOf(runHook(t, PostToolUseBash, map[string]any{"cwd": repo, "session_id": "s1", "tool_name": "Bash", "tool_input": map[string]any{"command": command}}))
	}
	if !sentTaskRules(t, bash("bushi task new demo")) {
		t.Error("the command that creates the document did not send the rules")
	}
	write := contextOf(runHook(t, PostToolUse, map[string]any{"cwd": repo, "session_id": "s1", "tool_name": "Write", "tool_input": map[string]any{"file_path": doc}}))
	if sentTaskRules(t, bash("ls")) || sentTaskRules(t, write) {
		t.Error("the rules repeat on calls that do not create the document")
	}
}

func TestCallsAtOnceSendTheRulesOnce(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/demo")
	putDoc(t, repo, "demo", hookDoc)
	raw, _ := json.Marshal(map[string]any{"cwd": repo, "session_id": "s1", "tool_name": "Bash", "tool_input": map[string]any{"command": "ls"}})
	outs := make([]bytes.Buffer, 8)
	var wg sync.WaitGroup
	for i := range outs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := PostToolUseBash(bytes.NewReader(raw), &outs[i]); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	sent := 0
	for i := range outs {
		sent += strings.Count(outs[i].String(), "Rules for keeping the task document")
	}
	if sent != 1 {
		t.Errorf("%d of %d calls at once sent the rules", sent, len(outs))
	}
}

func TestACallThatFailsLeavesTheRulesForTheNext(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/demo")
	putDoc(t, repo, "demo", hookDoc)
	// A directory where the size record belongs makes the size report fail.
	state := filepath.Join(repo, ".git", "bushi", "size.json")
	if err := os.MkdirAll(state, 0o700); err != nil {
		t.Fatal(err)
	}
	call := func(command string) (string, error) {
		raw, _ := json.Marshal(map[string]any{"cwd": repo, "session_id": "s1", "tool_name": "Bash", "tool_input": map[string]any{"command": command}})
		var out bytes.Buffer
		err := PostToolUseBash(bytes.NewReader(raw), &out)
		var got hookOutput
		if out.Len() > 0 {
			if err := json.Unmarshal(out.Bytes(), &got); err != nil {
				t.Fatal(err)
			}
		}
		return contextOf(got), err
	}
	first, err := call("git status")
	if err == nil {
		t.Fatalf("the fixture no longer makes the size report fail: %q", first)
	}
	if err := os.Remove(state); err != nil {
		t.Fatal(err)
	}
	if next, err := call("ls"); err != nil || !sentTaskRules(t, next) {
		t.Errorf("the call after a failed one: %v, %q", err, next)
	}
}

func TestTheRulesSurviveALongAnnouncement(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/demo")
	putDoc(t, repo, "demo", strings.Replace(hookDoc, "## Log", strings.Repeat("- X9 a line of no known shape\n", 400)+"## Log", 1))
	got := runSessionStart(t, map[string]any{"cwd": repo, "session_id": "s1", "source": "startup"})
	if !sentTaskRules(t, got) || !strings.Contains(got, "Active task document for branch feat/demo") || len(got) > fieldLimit {
		t.Errorf("%d bytes, rules sent %v:\n%.400s", len(got), sentTaskRules(t, got), got)
	}
}
