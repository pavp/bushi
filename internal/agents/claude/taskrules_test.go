package claude

import (
	"strings"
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

func TestTheRulesSurviveALongAnnouncement(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/demo")
	putDoc(t, repo, "demo", strings.Replace(hookDoc, "## Log", strings.Repeat("- X9 a line of no known shape\n", 400)+"## Log", 1))
	got := runSessionStart(t, map[string]any{"cwd": repo, "session_id": "s1", "source": "startup"})
	if !sentTaskRules(t, got) || !strings.Contains(got, "Active task document for branch feat/demo") || len(got) > fieldLimit {
		t.Errorf("%d bytes, rules sent %v:\n%.400s", len(got), sentTaskRules(t, got), got)
	}
}
