package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestAReplyTypedOnOpenCodeAnswersTheWaitingPlan(t *testing.T) {
	repo, dir := hookRepo(t, nil)
	doc := filepath.Join(repo, ".bushi", "tasks", "x.md")
	writeFile(t, doc, strings.Replace(twoSlices, "BASE", gitIn(t, repo, "rev-parse", "--short", "main"), 1))
	hookOut(t, jsonOf(t, map[string]any{"cwd": repo, "session_id": "c1", "tool_input": map[string]any{"file_path": doc}}), "post-tool-use")
	waits := func() bool {
		return strings.Contains(claudeCodeEdit(t, repo, filepath.Join(repo, "a.txt")), "waits for the user's approval")
	}
	if !waits() {
		t.Fatal("the plan does not wait")
	}
	for _, c := range []struct {
		name, parent, prompt string
		waits                bool
	}{
		{"a subagent's prompt", "s1", "go on", true},
		{"an empty prompt", "", " ", true},
		{"the user's reply", "", "ok, stacked", false},
	} {
		in := map[string]any{"sessionID": "s9", "agent": "build", "cwd": repo, "configDir": dir, "prompt": c.prompt}
		if c.parent != "" {
			in["parentID"] = c.parent
		}
		if out := strings.TrimSpace(hookOut(t, jsonOf(t, in), "--runtime", "opencode", "user-prompt-submit")); out != "{}" {
			t.Errorf("%s: output %q, want an empty answer", c.name, out)
		}
		if got := waits(); got != c.waits {
			t.Errorf("after %s the plan waits: %v, want %v", c.name, got, c.waits)
		}
	}
}
