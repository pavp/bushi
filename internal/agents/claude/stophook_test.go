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

func runStop(t *testing.T, input map[string]any) hookOutput {
	t.Helper()
	raw, _ := json.Marshal(input)
	var out bytes.Buffer
	if err := Stop(bytes.NewReader(raw), &out); err != nil {
		t.Fatal(err)
	}
	var got hookOutput
	if out.Len() > 0 {
		dec := json.NewDecoder(&out)
		if err := dec.Decode(&got); err != nil || dec.More() {
			t.Fatalf("output is not one JSON object: %v", err)
		}
	}
	return got
}

func TestStopChecksTheRiskLineOncePerChange(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(repo, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	stop := func(msg string, extra map[string]any) hookOutput {
		in := map[string]any{"session_id": "s1", "cwd": repo, "last_assistant_message": msg, "stop_hook_active": false}
		for k, v := range extra {
			in[k] = v
		}
		return runStop(t, in)
	}
	runSessionStart(t, map[string]any{"session_id": "s1", "cwd": repo, "source": "startup"})
	if got := stop("Hi.", nil); got.Decision != "" || got.HookSpecificOutput != nil || got.SystemMessage != "" {
		t.Errorf("no change since SessionStart: %+v", got)
	}

	write("a.go", "package a\n")
	got := stop("Fixed it.", nil)
	if got.Decision != "" || got.HookSpecificOutput != nil || !strings.HasPrefix(got.SystemMessage, "bushi dev: this turn changed") || !strings.Contains(got.SystemMessage, "no Risk line") {
		t.Errorf("changed code without a Risk line: want a user-only systemMessage, got %+v", got)
	}
	write("b.go", "package a\n")
	if got := stop("Fixed it; Risk: none, nothing shared.", nil); got.Decision != "" || got.HookSpecificOutput != nil || got.SystemMessage != "" {
		t.Errorf("an inline Risk line: %+v", got)
	}
	if got := stop("Fixed it.", nil); got.Decision != "" || got.HookSpecificOutput != nil || got.SystemMessage != "" {
		t.Errorf("nagged twice for the same change: %+v", got)
	}

	write("go.mod", "module x\n")
	got = stop("Added the module.\n\nRisk: none", nil)
	if got.Decision != "block" || !strings.HasPrefix(got.Reason, "bushi dev: ") || !strings.Contains(got.Reason, "item 5") || !strings.Contains(got.Reason, "go.mod") {
		t.Errorf("a raised item missing from the Risk line: %+v", got)
	}
	write("go.mod", "module x\n\ngo 1.25\n")
	if got := stop("Risk: item 5 (dependency manifest go.mod)", nil); got.Decision != "" || got.HookSpecificOutput != nil || got.SystemMessage != "" {
		t.Errorf("a Risk line naming the raised item: %+v", got)
	}

	for name, extra := range map[string]map[string]any{
		"stop_hook_active": {"stop_hook_active": true},
		"subagent":         {"agent_type": "bushi-writer"},
		"background tasks": {"background_tasks": []any{map[string]any{"id": "b1"}}},
	} {
		write("go.mod", "module x // "+name+"\n")
		if got := stop("Risk: none", extra); got.Decision != "" || got.HookSpecificOutput != nil || got.SystemMessage != "" {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestStopOutsideARepositoryIsSilent(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	if got := runStop(t, map[string]any{"session_id": "s1", "cwd": t.TempDir(), "last_assistant_message": "x"}); got.Decision != "" || got.HookSpecificOutput != nil || got.SystemMessage != "" {
		t.Errorf("outside a repository: %+v", got)
	}
}
