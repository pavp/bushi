package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRun(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		wantCode   int
		wantStdout string
		wantStderr string
	}{
		{"no arguments prints usage", nil, 0, "Usage: bushi <command>", ""},
		{"help prints usage", []string{"help"}, 0, "Usage: bushi <command>", ""},
		{"version prints the version", []string{"version"}, 0, "bushi dev", ""},
		{"unknown command fails with usage", []string{"frobnicate"}, 2, "", "unknown command \"frobnicate\""},
		{"install rejects unknown flags", []string{"install", "--force"}, 2, "", "unknown flag \"--force\""},
		{"usage documents --no-context7", []string{"help"}, 0, "--no-context7", ""},
		{"uninstall without a terminal requires --yes", []string{"uninstall"}, 2, "", "confirm with --yes"},
		{"doctor rejects unknown flags", []string{"doctor", "--all"}, 2, "", "unknown flag \"--all\""},
		{"usage documents doctor", []string{"help"}, 0, "doctor [--json] [--offline]", ""},
		{"hook for a known event exits quietly", []string{"hook", "session-start"}, 0, "", ""},
		{"hook for an unknown event exits quietly", []string{"hook", "retired-event"}, 0, "", ""},
		{"hook without an event exits quietly", []string{"hook"}, 0, "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			stubTerminal(t, false, "")
			var stdout, stderr bytes.Buffer
			code := run(tt.args, &stdout, &stderr)
			if code != tt.wantCode {
				t.Errorf("exit code = %d, want %d", code, tt.wantCode)
			}
			if !strings.Contains(stdout.String(), tt.wantStdout) {
				t.Errorf("stdout = %q, want it to contain %q", stdout.String(), tt.wantStdout)
			}
			if tt.wantStderr == "" && stderr.Len() > 0 {
				t.Errorf("stderr = %q, want empty", stderr.String())
			}
			if !strings.Contains(stderr.String(), tt.wantStderr) {
				t.Errorf("stderr = %q, want it to contain %q", stderr.String(), tt.wantStderr)
			}
		})
	}
}

func TestDoctorExitCodes(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	var stdout, stderr bytes.Buffer
	if code := run([]string{"doctor", "--offline"}, &stdout, &stderr); code != 1 || !strings.Contains(stdout.String(), "Bushi is not installed") {
		t.Fatalf("doctor before install: exit %d, stdout:\n%s", code, stdout.String())
	}
	if code := run([]string{"install"}, &stdout, &stderr); code != 0 {
		t.Fatalf("install exit %d: %s", code, stderr.String())
	}
	stdout.Reset()
	if code := run([]string{"doctor", "--offline"}, &stdout, &stderr); code != 0 {
		t.Fatalf("doctor exit %d, stderr %q, stdout:\n%s", code, stderr.String(), stdout.String())
	}
	if !strings.Contains(stdout.String(), "existing-instructions") || !strings.Contains(stdout.String(), " fail\n") {
		t.Errorf("stdout lacks the check lines and the summary:\n%s", stdout.String())
	}
}

func TestDoctorJSON(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	var stdout, stderr bytes.Buffer
	code := run([]string{"doctor", "--json", "--offline"}, &stdout, &stderr)
	var report struct {
		Schema   int  `json:"schema"`
		Failed   bool `json:"failed"`
		Findings []struct {
			ID string `json:"id"`
		} `json:"findings"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, stdout.String())
	}
	if code != 1 || report.Schema != 1 || !report.Failed || len(report.Findings) == 0 || report.Findings[0].ID != "manifest" {
		t.Errorf("exit %d, report %+v", code, report)
	}
}

func stubTerminal(t *testing.T, terminal bool, input string) {
	t.Helper()
	oldIn, oldTerm := stdin, stdinIsTerminal
	stdin, stdinIsTerminal = strings.NewReader(input), func() bool { return terminal }
	t.Cleanup(func() { stdin, stdinIsTerminal = oldIn, oldTerm })
}

func TestUninstallConfirmsOnATerminal(t *testing.T) {
	tests := []struct {
		name        string
		answer      string
		wantCode    int
		wantRemoved bool
	}{
		{"yes uninstalls", "y\n", 0, true},
		{"no keeps everything", "n\n", 1, false},
		{"empty answer keeps everything", "\n", 1, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("CLAUDE_CONFIG_DIR", dir)
			stubTerminal(t, false, "")
			var stdout, stderr bytes.Buffer
			if code := run([]string{"install"}, &stdout, &stderr); code != 0 {
				t.Fatalf("install exit %d: %s", code, stderr.String())
			}
			stdout.Reset()
			stubTerminal(t, true, tt.answer)
			code := run([]string{"uninstall"}, &stdout, &stderr)
			if code != tt.wantCode {
				t.Errorf("exit code = %d, want %d (stderr %q)", code, tt.wantCode, stderr.String())
			}
			if !strings.Contains(stdout.String(), "[y/N]") {
				t.Errorf("no confirmation prompt in stdout:\n%s", stdout.String())
			}
			_, err := os.Stat(filepath.Join(dir, "output-styles", "bushi.md"))
			if removed := os.IsNotExist(err); removed != tt.wantRemoved {
				t.Errorf("output style removed = %v, want %v", removed, tt.wantRemoved)
			}
		})
	}
}
