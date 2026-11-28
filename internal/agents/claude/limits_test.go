package claude

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestHooksWarnAtTheConfiguredDocumentLimits(t *testing.T) {
	dir := withBushiConfig(t)
	if err := os.MkdirAll(filepath.Join(dir, "bushi"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bushi", "config.json"), []byte(`{"schema": 2, "thresholds": {"taskLogEntries": 1}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	_, path := writeTaskDoc(t, hookDoc+"- L2 2026-11-28 note: more\n")
	got, _ := runPostToolUse(t, map[string]any{"tool_name": "Write", "tool_input": map[string]any{"file_path": path}})
	hso, _ := got["hookSpecificOutput"].(map[string]any)
	if ctx, _ := hso["additionalContext"].(string); !strings.Contains(ctx, "over taskLogEntries (1)") {
		t.Errorf("PostToolUse ignored the configured limit: %v", got)
	}
}
