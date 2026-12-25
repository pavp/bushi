package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func afterOpenCodeEdit(t *testing.T, dir, repo string, input map[string]any) openCodeAnswer {
	t.Helper()
	var got openCodeAnswer
	out := hookOut(t, jsonOf(t, map[string]any{"sessionID": "s1", "agent": "build", "callID": "c1", "cwd": repo, "configDir": dir, "input": input}), "--runtime", "opencode", "post-tool-use")
	if json.Unmarshal([]byte(out), &got) != nil {
		t.Fatalf("the hook gave no answer: %q", out)
	}
	return got
}

func TestOpenCodeReportsATaskDocumentAfterItsEdit(t *testing.T) {
	for _, level := range []string{"notice", "block"} {
		t.Run(level, func(t *testing.T) {
			repo, dir := hookRepo(t, map[string]string{"task-document-invalid": level})
			docs := filepath.Join(repo, ".bushi", "tasks")
			broken, warned, other := filepath.Join(docs, "broken.md"), filepath.Join(docs, "x.md"), filepath.Join(repo, "a.txt")
			valid := strings.NewReplacer("BASE", gitIn(t, repo, "rev-parse", "--short", "main"), "Goal.", "# X\n\nWhy: a\nDone when: b", "S1 [test]", "S1", "## Tasks", "## Scope\n\n- In: a.\n\n## Tasks", "## Log", "## Notes\n\n## Log").Replace(twoSlices)
			writeFile(t, broken, strings.NewReplacer("budget: 400", "budget: many", "task: x", "task: broken", "feat/x", "feat/y").Replace(valid))
			writeFile(t, warned, valid)
			want := map[string]string{}
			for path, part := range map[string]string{broken: "is invalid; fix it now", warned: "warnings:"} {
				var got struct {
					Reason             string
					HookSpecificOutput struct{ AdditionalContext string }
				}
				out := hookOut(t, jsonOf(t, map[string]any{"session_id": "s1", "cwd": repo, "tool_input": map[string]any{"file_path": path}}), "post-tool-use")
				if err := json.Unmarshal([]byte(out), &got); err != nil {
					t.Fatalf("%v: %s", err, out)
				}
				want[path] = strings.TrimPrefix(got.Reason+"\n\n"+got.HookSpecificOutput.AdditionalContext, "\n\n")
				if !strings.Contains(want[path], part) || (path == warned) == strings.Contains(want[path], "is invalid") {
					t.Fatalf("Claude Code's report of %s = %q", path, want[path])
				}
				if path == broken && (got.Reason != "") != (level == "block") {
					t.Fatalf("at level %s Claude Code's reason = %q", level, got.Reason)
				}
			}
			for input, path := range map[string]string{".bushi/tasks/broken.md": broken, warned: warned} {
				if got := afterOpenCodeEdit(t, dir, repo, map[string]any{"path": input}); got != (openCodeAnswer{Context: want[path]}) {
					t.Errorf("%s: got %+v, want %q", input, got, want[path])
				}
			}
			patch := "*** Begin Patch\n*** Update File: " + other + "\n@@\n-a\n+b\n*** Update File: " + broken + "\n@@\n-a\n+b\n*** Update File: " + warned + "\n@@\n-a\n+b\n*** End Patch"
			if got := afterOpenCodeEdit(t, dir, repo, map[string]any{"patchText": patch}); got != (openCodeAnswer{Context: want[broken] + "\n\n" + want[warned]}) {
				t.Errorf("patch: got %+v, want both reports", got)
			}
			if got := afterOpenCodeEdit(t, dir, repo, map[string]any{"path": other}); got != (openCodeAnswer{}) {
				t.Errorf("another file: got %+v, want silence", got)
			}
		})
	}
}

// Nothing on OpenCode takes the user's reply yet, so a plan recorded there would hold Claude Code in the same repository.
func TestOpenCodeRecordsNoWaitingPlanYet(t *testing.T) {
	repo, dir := hookRepo(t, nil)
	doc := filepath.Join(repo, ".bushi", "tasks", "x.md")
	writeFile(t, doc, strings.Replace(twoSlices, "BASE", gitIn(t, repo, "rev-parse", "--short", "main"), 1))
	afterOpenCodeEdit(t, dir, repo, map[string]any{"path": doc})
	if _, err := os.Stat(filepath.Join(repo, ".git", "bushi", "plan-gate.json")); !os.IsNotExist(err) {
		t.Errorf("the plan is on record: %v", err)
	}
	outside := t.TempDir()
	onOpenCode(t, dir, outside, "git -C "+repo+` commit --allow-empty -m "feat: x"`, false)
	afterOpenCodeShell(t, dir, outside, "git -C "+repo+" status", false)
	if _, err := os.Stat(filepath.Join(repo, ".git", "bushi", "plan-gate.json")); !os.IsNotExist(err) {
		t.Errorf("a command from outside the repository put the plan on record: %v", err)
	}
}
