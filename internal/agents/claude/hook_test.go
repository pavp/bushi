package claude

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const hookDoc = `---
task: demo
branch: feat/demo
base: main
base-commit: b850a76
test: go test ./...
created: 2026-11-28
budget: 400
budget-source: default
forecast:
delivery:
slices:
---

Goal.

## Specs

- S1 [test]: words

## Scope

- In: S1.

## Tasks

- [ ] T1 S1 demo: do it. Route: inline.

## Notes

## Log

- L1 2026-11-28 user: words
`

func writeTaskDoc(t *testing.T, content string) (root, path string) {
	t.Helper()
	root = t.TempDir()
	path = filepath.Join(root, ".bushi", "tasks", "demo.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return root, path
}

func runPostToolUse(t *testing.T, input map[string]any) (map[string]any, string) {
	t.Helper()
	raw, _ := json.Marshal(input)
	var out bytes.Buffer
	if err := PostToolUse(bytes.NewReader(raw), &out); err != nil {
		t.Fatal(err)
	}
	if out.Len() == 0 {
		return nil, ""
	}
	dec := json.NewDecoder(&out)
	var got map[string]any
	if err := dec.Decode(&got); err != nil {
		t.Fatalf("output is not JSON: %v", err)
	}
	if dec.More() {
		t.Fatal("output holds more than one JSON object")
	}
	return got, out.String()
}

func TestPostToolUseBlocksAnInvalidTaskDocument(t *testing.T) {
	_, path := writeTaskDoc(t, strings.Replace(hookDoc, " Route: inline.", "", 1))
	got, _ := runPostToolUse(t, map[string]any{"hook_event_name": "PostToolUse", "tool_name": "Edit", "tool_input": map[string]any{"file_path": path}})
	if got["decision"] != "block" {
		t.Fatalf("decision = %v, want block", got["decision"])
	}
	reason, _ := got["reason"].(string)
	if !strings.Contains(reason, "demo.md") || !strings.Contains(reason, "Route: <inline|delegated>.") {
		t.Errorf("reason does not name the file and the fix: %q", reason)
	}
}

func TestPostToolUseIsSilentOnAValidDocument(t *testing.T) {
	_, path := writeTaskDoc(t, hookDoc)
	if got, raw := runPostToolUse(t, map[string]any{"tool_name": "Write", "tool_input": map[string]any{"file_path": path}}); got != nil {
		t.Fatalf("output %s, want none", raw)
	}
}

func TestPostToolUseSendsWarningsAsContext(t *testing.T) {
	_, path := writeTaskDoc(t, strings.Replace(hookDoc, "\nGoal.\n", "\n", 1))
	got, _ := runPostToolUse(t, map[string]any{"tool_name": "Write", "tool_input": map[string]any{"file_path": path}})
	if got["decision"] != nil {
		t.Errorf("a warning must not block: %v", got)
	}
	hso, _ := got["hookSpecificOutput"].(map[string]any)
	if hso["hookEventName"] != "PostToolUse" || !strings.Contains(hso["additionalContext"].(string), "goal") {
		t.Errorf("hookSpecificOutput = %v", hso)
	}
}

func TestPostToolUseResolvesARelativePathAgainstCwd(t *testing.T) {
	root, _ := writeTaskDoc(t, strings.Replace(hookDoc, " Route: inline.", "", 1))
	got, _ := runPostToolUse(t, map[string]any{"cwd": root, "tool_name": "Edit", "tool_input": map[string]any{"file_path": ".bushi/tasks/demo.md"}})
	if got["decision"] != "block" {
		t.Fatalf("decision = %v, want block", got["decision"])
	}
}

func TestPostToolUseIgnoresOtherFiles(t *testing.T) {
	root, _ := writeTaskDoc(t, "not a task document")
	other := filepath.Join(root, "notes.md")
	if err := os.WriteFile(other, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got, raw := runPostToolUse(t, map[string]any{"tool_name": "Write", "tool_input": map[string]any{"file_path": other}}); got != nil {
		t.Fatalf("output %s, want none", raw)
	}
}

func TestPostToolUseKeepsEachFieldUnderTheLimit(t *testing.T) {
	long := strings.Repeat("- [ ] bad line\n", 2000)
	_, path := writeTaskDoc(t, strings.Replace(hookDoc, "- [ ] T1 S1 demo: do it. Route: inline.\n", long, 1))
	got, _ := runPostToolUse(t, map[string]any{"tool_name": "Edit", "tool_input": map[string]any{"file_path": path}})
	if n := len(got["reason"].(string)); n >= 10000 {
		t.Errorf("reason has %d characters", n)
	}
}

func invalidDocAt(t *testing.T, root string) string {
	t.Helper()
	path := filepath.Join(root, ".bushi", "tasks", "demo.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Replace(hookDoc, " Route: inline.", "", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestPostToolUseSkipsADocumentOutsideTheSessionRepository(t *testing.T) {
	session := t.TempDir()
	gitIn(t, session, "init", "-q")
	fixture := t.TempDir()
	gitIn(t, fixture, "init", "-q")
	for name, root := range map[string]string{"another repository": fixture, "no repository": t.TempDir()} {
		path := invalidDocAt(t, root)
		if got, raw := runPostToolUse(t, map[string]any{"cwd": session, "agent_type": "bushi-writer", "tool_name": "Write", "tool_input": map[string]any{"file_path": path}}); got != nil {
			t.Errorf("%s: output %s, want none", name, raw)
		}
	}
}

func TestPostToolUseValidatesTheSessionRepositoryInEveryAgentAndWorktree(t *testing.T) {
	session := t.TempDir()
	gitIn(t, session, "init", "-q")
	gitIn(t, session, "commit", "-q", "--allow-empty", "-m", "chore: root")
	worktree := filepath.Join(t.TempDir(), "wt")
	gitIn(t, session, "worktree", "add", "-q", worktree)
	for _, root := range []string{session, worktree} {
		for _, agent := range []string{"", "general-purpose"} {
			path := invalidDocAt(t, root)
			got, _ := runPostToolUse(t, map[string]any{"cwd": session, "agent_type": agent, "tool_name": "Write", "tool_input": map[string]any{"file_path": path}})
			if got["decision"] != "block" {
				t.Errorf("%s, agent %q: decision = %v, want block", root, agent, got["decision"])
			}
		}
	}
}
