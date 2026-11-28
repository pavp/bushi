package claude

import (
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/check"
)

func TestConfigDirSpelling(t *testing.T) {
	tests := []struct {
		name, raw, goos string
		level           check.Level
		remedy          string
	}{
		{"unset", "", "darwin", check.OK, ""},
		{"clean absolute", "/Users/u/.claude-bushi", "darwin", check.OK, ""},
		{"trailing slash", "/Users/u/.claude-bushi/", "darwin", check.Warn, "CLAUDE_CONFIG_DIR=/Users/u/.claude-bushi"},
		{"dot dot", "/Users/u/x/../.claude-bushi", "darwin", check.Warn, "CLAUDE_CONFIG_DIR=/Users/u/.claude-bushi"},
		{"doubled slash", "/Users/u//.claude-bushi", "darwin", check.Warn, "CLAUDE_CONFIG_DIR=/Users/u/.claude-bushi"},
		{"relative", ".claude-bushi", "darwin", check.Warn, "absolute path"},
		{"explicit default", "/Users/u/.claude", "darwin", check.Warn, "unset CLAUDE_CONFIG_DIR"},
		{"not macOS", "/Users/u/.claude-bushi/", "linux", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env := map[string]string{"CLAUDE_CONFIG_DIR": tt.raw}
			a := Adapter{Root: Root{Dir: t.TempDir()}, Getenv: func(k string) string { return env[k] }, Home: "/Users/u", GOOS: tt.goos}
			var got []check.Finding
			for _, f := range a.RuntimeChecks("/opt/bin/bushi") {
				if f.ID == "config-dir-spelling" {
					got = append(got, f)
				}
			}
			if tt.level == "" {
				if len(got) != 0 {
					t.Errorf("findings = %+v, want none off macOS", got)
				}
				return
			}
			if len(got) != 1 || got[0].Level != tt.level || !strings.Contains(got[0].Remedy, tt.remedy) {
				t.Fatalf("findings = %+v, want one %s with remedy containing %q", got, tt.level, tt.remedy)
			}
			if tt.level == check.Warn && !strings.Contains(got[0].Message, "logged out") {
				t.Errorf("message does not explain the login: %q", got[0].Message)
			}
			if len(got[0].Consumers) != 1 || got[0].Consumers[0] != check.Doctor {
				t.Errorf("consumers = %v, want doctor only", got[0].Consumers)
			}
		})
	}
}
