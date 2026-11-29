package claude

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/manifest"
)

func installedConfig(t *testing.T, digest string) (config, repo string) {
	t.Helper()
	config = t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", config)
	os.WriteFile(filepath.Join(config, "settings.json"), []byte(`{"outputStyle":"`+styleName+`"}`), 0o644)
	m := manifest.New("claude-code")
	m.Artifacts = append(m.Artifacts, manifest.Entry{ID: "agent.bushi-writer", Kind: manifest.KindFile, File: filepath.Join(config, "agents", "bushi-writer.md")})
	m.Digest = digest
	if err := manifest.Save(config, m); err != nil {
		t.Fatal(err)
	}
	return config, repoOnBranch(t, "feat/x")
}

func TestSessionStartWarnsOnStartupWhenTheInstallIsStale(t *testing.T) {
	_, repo := installedConfig(t, "written-by-another-bushi")
	got := sessionStartOutput(t, map[string]any{"cwd": repo, "source": "startup", "session_id": "s1"})
	if !strings.Contains(got.SystemMessage, "run bushi install") {
		t.Errorf("startup: %q", got.SystemMessage)
	}
	if got := sessionStartOutput(t, map[string]any{"cwd": repo, "source": "resume", "session_id": "s1"}); !strings.Contains(got.SystemMessage, "run bushi install") {
		t.Errorf("resume: %q", got.SystemMessage)
	}
	if got := sessionStartOutput(t, map[string]any{"cwd": repo, "source": "compact", "session_id": "s1"}); strings.Contains(got.SystemMessage, "bushi install") {
		t.Errorf("compact warned about skew: %q", got.SystemMessage)
	}
	if got := sessionStartOutput(t, map[string]any{"cwd": repo, "source": "startup", "session_id": "s1", "agent_type": "bushi-writer"}); got.SystemMessage != "" {
		t.Errorf("an agent session warned: %q", got.SystemMessage)
	}
}

func TestSessionStartIsQuietWhenThisBushiWroteTheInstall(t *testing.T) {
	digest, err := content.Digest(Adapter{}.RenderVersion())
	if err != nil {
		t.Fatal(err)
	}
	_, repo := installedConfig(t, digest)
	if got := sessionStartOutput(t, map[string]any{"cwd": repo, "source": "startup", "session_id": "s1"}); got.SystemMessage != "" {
		t.Errorf("current install warned: %q", got.SystemMessage)
	}
}

func TestSessionStartAsksForAnUpgradeWhenANewerBushiWroteTheInstall(t *testing.T) {
	config, repo := installedConfig(t, "x")
	os.WriteFile(manifest.Path(config), []byte(`{"schema": 99}`), 0o600)
	got := sessionStartOutput(t, map[string]any{"cwd": repo, "source": "startup", "session_id": "s1"})
	if !strings.Contains(got.SystemMessage, "upgrade bushi") {
		t.Errorf("newer manifest: %q", got.SystemMessage)
	}
}

func TestSessionStartSaysNothingAboutSkewWithoutAnInstall(t *testing.T) {
	config := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", config)
	os.WriteFile(filepath.Join(config, "settings.json"), []byte(`{"outputStyle":"`+styleName+`"}`), 0o644)
	repo := repoOnBranch(t, "feat/x")
	if got := sessionStartOutput(t, map[string]any{"cwd": repo, "source": "startup", "session_id": "s1"}); got.SystemMessage != "" {
		t.Errorf("no install warned: %q", got.SystemMessage)
	}
}
