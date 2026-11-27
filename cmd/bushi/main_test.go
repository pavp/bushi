package main

import (
	"bytes"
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
		{"uninstall requires confirmation", []string{"uninstall"}, 2, "", "confirm with --yes"},
		{"hook for a known event exits quietly", []string{"hook", "session-start"}, 0, "", ""},
		{"hook for an unknown event exits quietly", []string{"hook", "retired-event"}, 0, "", ""},
		{"hook without an event exits quietly", []string{"hook"}, 0, "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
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
