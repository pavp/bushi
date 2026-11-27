package claude

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveRoot(t *testing.T) {
	home := t.TempDir()
	custom := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(custom, link); err != nil {
		t.Fatal(err)
	}
	realCustom, err := filepath.EvalSymlinks(custom)
	if err != nil {
		t.Fatal(err)
	}
	realHome, err := filepath.EvalSymlinks(home)
	if err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(realCustom, "not-yet")

	tests := []struct {
		name           string
		configDir      string
		wantDir        string
		wantClaudeJSON string
	}{
		{"unset uses home .claude and home .claude.json", "", filepath.Join(realHome, ".claude"), filepath.Join(realHome, ".claude.json")},
		{"set puts .claude.json inside the config dir", custom, realCustom, filepath.Join(realCustom, ".claude.json")},
		{"symlinked config dir resolves to its target", link, realCustom, filepath.Join(realCustom, ".claude.json")},
		{"config dir that does not exist yet is kept as given", missing, missing, filepath.Join(missing, ".claude.json")},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			getenv := func(key string) string {
				if key == "CLAUDE_CONFIG_DIR" {
					return tt.configDir
				}
				return ""
			}
			got, err := ResolveRoot(getenv, home)
			if err != nil {
				t.Fatalf("ResolveRoot: %v", err)
			}
			if got.Dir != tt.wantDir {
				t.Errorf("Dir = %q, want %q", got.Dir, tt.wantDir)
			}
			if got.ClaudeJSON != tt.wantClaudeJSON {
				t.Errorf("ClaudeJSON = %q, want %q", got.ClaudeJSON, tt.wantClaudeJSON)
			}
		})
	}
}

func TestResolveRootRejectsEmptyHome(t *testing.T) {
	if _, err := ResolveRoot(func(string) string { return "" }, ""); err == nil {
		t.Fatal("expected an error when neither CLAUDE_CONFIG_DIR nor home is known")
	}
}
