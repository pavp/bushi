package main

import (
	"bytes"
	"os"
	"strings"
	"testing"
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
