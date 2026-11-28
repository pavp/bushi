package engram

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRestoreModeSetsTheSlugBackOnlyWhileItIsStillSlim(t *testing.T) {
	file := filepath.Join(t.TempDir(), "protocol-mode.json")
	os.WriteFile(file, []byte("{\n  \"claude-code\": \"slim\",\n  \"codex\": \"full\"\n}"), 0o644)
	restored, _, err := RestoreMode(file, "claude-code", "full")
	if err != nil || !restored {
		t.Fatalf("restored = %v, %v", restored, err)
	}
	data, _ := os.ReadFile(file)
	if string(data) != "{\n  \"claude-code\": \"full\",\n  \"codex\": \"full\"\n}\n" {
		t.Errorf("file = %q", data)
	}
	os.WriteFile(file, []byte(`{"claude-code": "full"}`), 0o644)
	if restored, current, err := RestoreMode(file, "claude-code", "minimal"); err != nil || restored || current != "full" {
		t.Errorf("a mode the user changed was restored: %v, %v", restored, err)
	}
}

func TestModeFilePathHonorsTheEngramDataDir(t *testing.T) {
	if got := ModeFilePath(func(string) string { return "" }, "/h"); got != "/h/.engram/protocol-mode.json" {
		t.Errorf("default = %s", got)
	}
	env := func(k string) string {
		if k == "ENGRAM_DATA_DIR" {
			return "/data"
		}
		return ""
	}
	if got := ModeFilePath(env, "/h"); got != "/data/protocol-mode.json" {
		t.Errorf("override = %s", got)
	}
}

func TestRestoreModeRefusesAnUnexpectedFile(t *testing.T) {
	file := filepath.Join(t.TempDir(), "protocol-mode.json")
	for _, body := range []string{`{not json`, `{"claude-code": {"mode": "slim"}}`} {
		os.WriteFile(file, []byte(body), 0o644)
		if _, _, err := RestoreMode(file, "claude-code", "full"); err == nil {
			t.Errorf("accepted %s", body)
		}
		if data, _ := os.ReadFile(file); string(data) != body {
			t.Errorf("changed an unexpected file: %q", data)
		}
	}
	if restored, current, err := RestoreMode(filepath.Join(t.TempDir(), "absent.json"), "claude-code", "full"); err != nil || restored || current != "" {
		t.Errorf("missing file: %v, %v", restored, err)
	}
}
