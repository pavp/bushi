package claude

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/check"
)

func brokenConfig(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, "bushi"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bushi", "config.json"), []byte(`{"schema": 1,`), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestHooksReportAnUnreadableConfigOncePerSession(t *testing.T) {
	dir := brokenConfig(t)
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	repo := repoOnBranch(t, "feat/x")
	got := sessionStartOutput(t, map[string]any{"cwd": repo, "source": "startup", "session_id": "s1"})
	if !strings.Contains(got.SystemMessage, "config is invalid: ") || !strings.Contains(got.SystemMessage, filepath.Join("bushi", "config.json")) || !strings.Contains(got.SystemMessage, "using the default limits") {
		t.Errorf("startup: %q", got.SystemMessage)
	}
	if got := sessionStartOutput(t, map[string]any{"cwd": repo, "source": "compact", "session_id": "s1"}); strings.Contains(got.SystemMessage, "config") {
		t.Errorf("compact repeated the warning: %q", got.SystemMessage)
	}
	over := transcript(t, assistant(2, 2000, 150_000))
	msg, err := runBatch(t, map[string]any{"session_id": "s1", "transcript_path": over})
	if err != nil || !strings.Contains(msg, "context zone high: usage reached about 152K tokens") {
		t.Errorf("zone high with an unreadable config: %q, %v", msg, err)
	}
}

func TestDoctorChecksSayAnUnreadableConfigLeftThemUnchecked(t *testing.T) {
	dir := brokenConfig(t)
	for name, fs := range map[string][]check.Finding{
		"model-override": overrideFindings(dir, nil),
		"context7":       Adapter{Root: Root{Dir: dir}}.context7Findings(nil),
	} {
		if len(fs) != 1 || fs[0].ID != name || fs[0].Level != check.Warn || !strings.Contains(fs[0].Message, "not checked") || fs[0].Remedy != "fix the config first" {
			t.Errorf("%s: %+v", name, fs)
		}
	}
}
