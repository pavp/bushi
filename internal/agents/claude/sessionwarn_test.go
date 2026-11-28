package claude

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func sessionStartOutput(t *testing.T, input map[string]any) hookOutput {
	t.Helper()
	raw, _ := json.Marshal(input)
	var out bytes.Buffer
	if err := SessionStart(bytes.NewReader(raw), &out); err != nil {
		t.Fatal(err)
	}
	var got hookOutput
	if out.Len() > 0 {
		if err := json.NewDecoder(&out).Decode(&got); err != nil {
			t.Fatal(err)
		}
	}
	return got
}

func TestSessionStartWarnsTheUser(t *testing.T) {
	config := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", config)
	repo := repoOnBranch(t, "feat/x")
	got := sessionStartOutput(t, map[string]any{"cwd": repo, "source": "startup", "session_id": "s1"})
	if !strings.Contains(got.SystemMessage, "outputStyle is not set") || got.HookSpecificOutput != nil {
		t.Errorf("no output style: %+v", got)
	}

	if err := os.WriteFile(filepath.Join(config, "settings.json"), []byte(`{"outputStyle":"`+styleName+`"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := sessionStartOutput(t, map[string]any{"cwd": repo, "source": "resume", "session_id": "s1"}); got.SystemMessage != "" {
		t.Errorf("Bushi's style and no shadowing warned: %q", got.SystemMessage)
	}

	agents := filepath.Join(repo, ".claude", "agents")
	if err := os.MkdirAll(agents, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(agents, "bushi-writer.md"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	got = sessionStartOutput(t, map[string]any{"cwd": repo, "source": "startup", "session_id": "s1"})
	if !strings.Contains(got.SystemMessage, "bushi-writer") || strings.Contains(got.SystemMessage, "outputStyle") {
		t.Errorf("shadowed agent: %q", got.SystemMessage)
	}
	for _, in := range []map[string]any{
		{"cwd": repo, "source": "compact", "session_id": "s1"},
		{"cwd": repo, "source": "startup", "session_id": "s1", "agent_type": "bushi-writer"},
	} {
		if got := sessionStartOutput(t, in); got.SystemMessage != "" {
			t.Errorf("%v warned: %q", in, got.SystemMessage)
		}
	}
}
