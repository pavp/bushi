package claude

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/agents"
	"github.com/pavp/bushi/internal/hooklog"
)

func TestAHandlerAnswersAnEventWithoutTheClaudeWireFormat(t *testing.T) {
	configured, other := t.TempDir(), t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", configured)
	d, err := GuardEdit(agents.Event{
		Name: agents.PreToolUse, Cwd: t.TempDir(), SessionID: "s", StateDir: other,
		Tool: agents.ToolInput{FilePath: filepath.Join(other, "bushi", "manifest.json")},
	})
	if err != nil {
		t.Fatal(err)
	}
	if !d.Deny || d.DenyReason == "" {
		t.Fatalf("an edit of Bushi's own state passed: %+v", d)
	}
	ledger, err := os.ReadFile(hooklog.DenialsPath(other))
	if err != nil || !strings.Contains(string(ledger), string(ruleBushiState)) {
		t.Errorf("the event's state directory holds no denial: %q, %v", ledger, err)
	}
	if _, err := os.Stat(hooklog.DenialsPath(configured)); !os.IsNotExist(err) {
		t.Errorf("the denial reached the environment's config directory: %v", err)
	}
}
