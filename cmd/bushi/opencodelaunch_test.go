package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pavp/bushi/internal/config"
)

// launchOnBoth launches agent with prompt on each runtime, and returns OpenCode's answer and Claude Code's reason.
func launchOnBoth(t *testing.T, dir, repo, agent, prompt string) (openCodeAnswer, string) {
	t.Helper()
	got := sessionAnswer(t, "pre-tool-use-agent", map[string]any{"sessionID": "s1", "agent": "build", "callID": "c1", "cwd": repo, "configDir": dir, "tool": "subagent",
		"input": map[string]any{"agent": agent, "description": "x", "prompt": prompt}})
	var claude struct {
		HookSpecificOutput struct{ PermissionDecisionReason string }
	}
	out := hookOut(t, jsonOf(t, map[string]any{"session_id": "s1", "cwd": repo, "tool_input": map[string]any{"subagent_type": agent, "prompt": prompt}}), "pre-tool-use-agent")
	if out != "" {
		if err := json.Unmarshal([]byte(out), &claude); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	return got, claude.HookSpecificOutput.PermissionDecisionReason
}

func TestOpenCodeRefusesTheLaunchesClaudeCodeRefuses(t *testing.T) {
	repo, dir := hookRepo(t, map[string]string{"launch-prompt": "block", "launch-surfaces": "block", "launch-contradiction": "block"})
	writePlanOnOpenCode(t, dir, repo)
	const complete = "Read .bushi/tasks/x.md up to ## Log and build T1 (S1).\n\n## Edit surfaces\n\n- `a.txt`\n"
	check := func(name, agent, prompt, want string) {
		t.Helper()
		got, claude := launchOnBoth(t, dir, repo, agent, prompt)
		if got.Reason != claude || got.Deny != (want != "") || !strings.Contains(got.Reason, want) {
			t.Errorf("%s: got %+v, want a reason with %q, as Claude Code's %q", name, got, want, claude)
		}
	}
	check("a plan that waits", "bushi-writer", complete, planWaits)
	hookOut(t, jsonOf(t, map[string]any{"sessionID": "s1", "cwd": repo, "configDir": dir, "prompt": "ok, stacked"}), "--runtime", "opencode", "user-prompt-submit")
	check("a complete prompt", "bushi-writer", complete, "")
	check("no surfaces", "bushi-writer", "Read .bushi/tasks/x.md and build T1", "add a ## Edit surfaces section")
	check("the whole repository", "bushi-writer", strings.Replace(complete, "a.txt", ".", 1), "covers")
	check("a verifier told to switch branches", "bushi-verifier", "Run git checkout main and check T1", "never uses git checkout")
	check("a verifier", "bushi-verifier", "Check T1", "")
	check("another agent", "general", "Run git checkout main", "")
}

func TestAnOpenCodeChildContinuedAsAnotherAgentIsALaunch(t *testing.T) {
	repo, dir := hookRepo(t, nil)
	writePlanOnOpenCode(t, dir, repo)
	for was, refused := range map[string]bool{"bushi-explorer": true, "bushi-writer": false, "": false} {
		got := sessionAnswer(t, "pre-tool-use-agent", map[string]any{"sessionID": "s1", "agent": "build", "cwd": repo, "configDir": dir, "tool": "subagent", "childAgent": was,
			"input": map[string]any{"agent": "bushi-writer", "description": "x", "prompt": "Build it", "sessionID": "ses_1"}})
		if got.Deny != refused || refused && !strings.Contains(got.Reason, planWaits) {
			t.Errorf("a child that was %q: %+v, want refused %v", was, got, refused)
		}
	}
}

func TestAnOpenCodeLaunchOfClaudeCodesBuiltInAgentIsLeftAlone(t *testing.T) {
	repo, dir := hookRepo(t, nil)
	writeFile(t, config.Path(dir), jsonOf(t, config.Config{Schema: config.SchemaVersion, Agents: map[string]config.AgentOverride{"general-purpose": {Model: "a/b"}}}))
	if got, _ := launchOnBoth(t, dir, repo, "general-purpose", "x"); got != (openCodeAnswer{}) {
		t.Errorf("got %+v, want silence", got)
	}
}

func TestAnIncompleteOpenCodeLaunchRunsWithANoticeByDefault(t *testing.T) {
	repo, dir := hookRepo(t, nil)
	got, claude := launchOnBoth(t, dir, repo, "bushi-writer", "Build it")
	if got.Deny || claude != "" || !strings.Contains(got.Context, "notice only, the launch runs") {
		t.Errorf("got %+v, want a notice; Claude Code refused with %q", got, claude)
	}
}

func TestAFollowUpToAnOpenCodeVerifierIsARecheck(t *testing.T) {
	repo, dir := hookRepo(t, nil)
	head := gitIn(t, repo, "rev-parse", "HEAD")
	var blocked []map[string]any
	for range 6 {
		blocked = append(blocked, map[string]any{"head": head, "pass": false, "branch": "feat/x", "agent": "ses_v", "at": time.Now().Add(-time.Minute)})
	}
	writeFile(t, filepath.Join(repo, ".git", "bushi", "verifier.json"), jsonOf(t, map[string]any{"verdicts": blocked}))
	for child, refused := range map[string]bool{"ses_v": true, "ses_other": false} {
		got := sessionAnswer(t, "pre-tool-use-agent", map[string]any{"sessionID": "s1", "agent": "build", "cwd": repo, "configDir": dir, "tool": "subagent",
			"input": map[string]any{"agent": "bushi-verifier", "description": "x", "prompt": "Recheck the fix", "sessionID": child}})
		if got.Deny != refused || refused && !strings.Contains(got.Reason, "blocked 6 times in a row") {
			t.Errorf("a follow-up to %s: %+v, want refused %v", child, got, refused)
		}
	}
}
