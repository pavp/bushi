package main

import (
	"bytes"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/globalrecord"
)

func TestInstallRejectsAPermissionModeClaudeCodeDoesNotHaveAndWritesNothing(t *testing.T) {
	for _, args := range [][]string{{"install", "--permission-mode", "yolo"}, {"install", "--permission-mode"}, {"install", "--permission-mode", "manual"}} {
		dir := t.TempDir()
		t.Setenv("CLAUDE_CONFIG_DIR", dir)
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != 2 {
			t.Errorf("%v: exit %d, want 2", args, code)
		}
		if want := "default, acceptEdits, plan, auto, dontAsk, bypassPermissions"; !strings.Contains(stderr.String(), want) {
			t.Errorf("%v: stderr = %q, want it to list %q", args, stderr.String(), want)
		}
		if entries, _ := os.ReadDir(dir); len(entries) != 0 {
			t.Errorf("%v: wrote %v", args, entries)
		}
	}
}

func TestInstallTakesAPermissionMode(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"install", "--dry-run", "--permission-mode", "plan"}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d: %s", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "settings.permissions.defaultMode") {
		t.Errorf("plan does not show the mode:\n%s", stdout.String())
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Errorf("--dry-run wrote %v", entries)
	}
	stdout.Reset()
	if code := run([]string{"help"}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "install [--dry-run] [--no-context7] [--no-engram] [--permission-mode <mode>]") {
		t.Errorf("usage does not document --permission-mode:\n%s", stdout.String())
	}
}

func isolate(t *testing.T) string {
	t.Helper()
	t.Setenv(globalrecord.HomeEnv, t.TempDir())
	t.Setenv("HOME", t.TempDir())
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	return dir
}

func snapshot(t *testing.T, dir string) map[string]string {
	t.Helper()
	tree := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		tree[path] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return tree
}

func runOK(t *testing.T, args ...string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	if code := run(args, &stdout, &stderr); code != 0 {
		t.Fatalf("%v: exit %d: %s\n%s", args, code, stderr.String(), stdout.String())
	}
}

func cliDefaultMode(t *testing.T, dir string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, "settings.json"))
	if err != nil {
		t.Fatal(err)
	}
	var s struct {
		Permissions struct {
			DefaultMode string `json:"defaultMode"`
		} `json:"permissions"`
	}
	if err := json.Unmarshal(b, &s); err != nil {
		t.Fatal(err)
	}
	return s.Permissions.DefaultMode
}

func TestAnInvalidPermissionModeLeavesAnExistingConfigDirByteIdentical(t *testing.T) {
	for _, mode := range []string{"", "manual", "Plan"} {
		dir := isolate(t)
		if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(acceptEdits), 0o644); err != nil {
			t.Fatal(err)
		}
		before := snapshot(t, dir)
		var stdout, stderr bytes.Buffer
		if code := run([]string{"install", "--no-engram", "--permission-mode", mode}, &stdout, &stderr); code != 2 {
			t.Errorf("%q: exit %d, want 2", mode, code)
		}
		if after := snapshot(t, dir); !reflect.DeepEqual(before, after) {
			t.Errorf("%q: the config dir changed: %v", mode, after)
		}
	}
}

const acceptEdits = "{\n  \"permissions\": {\n    \"defaultMode\": \"acceptEdits\"\n  }\n}\n"

func TestUninstallRestoresTheModeFromBeforeTheFirstPermissionModeAcrossReinstalls(t *testing.T) {
	dir := isolate(t)
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(acceptEdits), 0o644); err != nil {
		t.Fatal(err)
	}
	runOK(t, "install", "--no-engram", "--permission-mode", "bypassPermissions")
	runOK(t, "install", "--no-engram")
	if got := cliDefaultMode(t, dir); got != "bypassPermissions" {
		t.Errorf("after a plain reinstall: defaultMode = %q", got)
	}
	runOK(t, "install", "--no-engram", "--permission-mode", "plan")
	if got := cliDefaultMode(t, dir); got != "plan" {
		t.Errorf("after --permission-mode plan: defaultMode = %q", got)
	}
	runOK(t, "uninstall", "--yes")
	if got := cliDefaultMode(t, dir); got != "acceptEdits" {
		t.Errorf("after uninstall: defaultMode = %q, want acceptEdits", got)
	}
}

func TestAReinstallWritesTheModeOverAHandEditAndUninstallRestoresTheFirstValue(t *testing.T) {
	dir := isolate(t)
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(acceptEdits), 0o644); err != nil {
		t.Fatal(err)
	}
	runOK(t, "install", "--no-engram", "--permission-mode", "bypassPermissions")
	settings := filepath.Join(dir, "settings.json")
	b, err := os.ReadFile(settings)
	if err != nil {
		t.Fatal(err)
	}
	edited := strings.Replace(string(b), `"defaultMode": "bypassPermissions"`, `"defaultMode": "dontAsk"`, 1)
	if edited == string(b) {
		t.Fatalf("no defaultMode to edit:\n%s", b)
	}
	if err := os.WriteFile(settings, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	runOK(t, "install", "--no-engram")
	if got := cliDefaultMode(t, dir); got != "bypassPermissions" {
		t.Errorf("after a reinstall: defaultMode = %q, want bypassPermissions back", got)
	}
	runOK(t, "uninstall", "--yes")
	if got := cliDefaultMode(t, dir); got != "acceptEdits" {
		t.Errorf("after uninstall: defaultMode = %q, want acceptEdits, the value before the first install", got)
	}
}
