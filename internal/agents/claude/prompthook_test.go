package claude

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func runPrompt(t *testing.T, in map[string]any) string {
	t.Helper()
	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := UserPromptSubmit(bytes.NewReader(raw), &out); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestUserPromptSubmitCountsMainThreadPromptsSilently(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	before := time.Now().Add(-time.Second)
	for range 2 {
		if out := runPrompt(t, map[string]any{"session_id": "s1", "prompt": "hi"}); out != "" {
			t.Errorf("printed %q", out)
		}
	}
	runPrompt(t, map[string]any{"session_id": "s1", "agent_type": "bushi-writer"})
	runPrompt(t, map[string]any{"session_id": "s2"})
	count, at, err := Prompts(dir, "s1")
	if err != nil || count != 2 || at.Before(before) {
		t.Errorf("s1: %d prompts at %v, %v; want 2 now", count, at, err)
	}
	if count, _, _ := Prompts(dir, "s2"); count != 1 {
		t.Errorf("s2: %d prompts, want 1", count)
	}
	if count, _, err := Prompts(dir, "none"); count != 0 || err != nil {
		t.Errorf("unknown session: %d, %v", count, err)
	}
}

func TestUserPromptSubmitRestartsACorruptCount(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	if err := os.MkdirAll(filepath.Join(dir, "bushi", "prompts"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bushi", "prompts", "s1"), []byte("garbage"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Prompts(dir, "s1"); err == nil {
		t.Error("Prompts read garbage without an error")
	}
	runPrompt(t, map[string]any{"session_id": "s1"})
	if count, _, err := Prompts(dir, "s1"); count != 1 || err != nil {
		t.Errorf("after a prompt: %d, %v; want 1", count, err)
	}
}

func TestUserPromptSubmitRejectsAPathAsSession(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	raw, _ := json.Marshal(map[string]any{"session_id": "../x"})
	if err := UserPromptSubmit(bytes.NewReader(raw), &bytes.Buffer{}); err == nil {
		t.Error("accepted a session id with a path")
	}
}
