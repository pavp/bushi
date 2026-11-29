package claude

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func runSizeHook(t *testing.T, input map[string]any) string {
	t.Helper()
	raw, _ := json.Marshal(input)
	var out bytes.Buffer
	if err := PostToolUseBash(bytes.NewReader(raw), &out); err != nil {
		t.Fatal(err)
	}
	if out.Len() == 0 {
		return ""
	}
	var got hookOutput
	dec := json.NewDecoder(&out)
	if err := dec.Decode(&got); err != nil || dec.More() || got.HookSpecificOutput == nil {
		t.Fatalf("output is not one JSON object with hookSpecificOutput: %v", err)
	}
	if got.HookSpecificOutput.HookEventName != "PostToolUse" || got.Decision != "" {
		t.Fatalf("output = %+v", got)
	}
	return got.HookSpecificOutput.AdditionalContext
}

func TestSizeHookReportsAnOverBudgetSliceOnce(t *testing.T) {
	repo := repoOnBranch(t, "feat/x")
	git := func(args ...string) string {
		out, err := exec.Command("git", append([]string{"-C", repo, "-c", "user.email=t@e", "-c", "user.name=t"}, args...)...).Output()
		if err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
		return strings.TrimSpace(string(out))
	}
	base := git("rev-parse", "HEAD")
	doc := putDoc(t, repo, "x", "---\ntask: x\nbranch: feat/x\nbase: main\nbase-commit: "+base+"\nbudget: 5\nslices:\n---\n")
	commit := func() {
		if err := os.WriteFile(filepath.Join(repo, "a.go"), []byte(strings.Repeat("x\n", 10)), 0o644); err != nil {
			t.Fatal(err)
		}
		git("add", "a.go")
		git("commit", "-q", "-m", "a")
	}
	in := func(command, agent string) map[string]any {
		return map[string]any{"cwd": repo, "agent_type": agent, "tool_name": "Bash", "tool_input": map[string]any{"command": command}}
	}
	if got := runSizeHook(t, in("go test ./...", "")); got != "" {
		t.Errorf("a non-git command reported: %q", got)
	}
	recordPreCheck(repo, false)
	commit()
	if got := runSizeHook(t, in("git commit -m a", "bushi-writer")); got != "" {
		t.Errorf("a subagent's git command reported: %q", got)
	}
	got := runSizeHook(t, in("git commit -m a", ""))
	for _, want := range []string{"bushi dev: The current slice", doc, "10 changed lines", "budget of 5", base, "bushi-slice-diff"} {
		if !strings.Contains(got, want) {
			t.Errorf("report lacks %q: %q", want, got)
		}
	}
	if got := runSizeHook(t, in("git status", "")); got != "" {
		t.Errorf("reported twice for the same HEAD: %q", got)
	}
}

func TestSizeHookWithoutATaskDocumentIsSilent(t *testing.T) {
	repo := repoOnBranch(t, "feat/x")
	if got := runSizeHook(t, map[string]any{"cwd": repo, "tool_input": map[string]any{"command": "git commit"}}); got != "" {
		t.Errorf("reported without a task document: %q", got)
	}
	if got := runSizeHook(t, map[string]any{"cwd": t.TempDir(), "tool_input": map[string]any{"command": "git commit"}}); got != "" {
		t.Errorf("reported outside a repository: %q", got)
	}
}
