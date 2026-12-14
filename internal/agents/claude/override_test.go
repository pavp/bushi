package claude

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/check"
)

func modelOverrideOnly(fs []check.Finding) []check.Finding {
	var out []check.Finding
	for _, f := range fs {
		if f.ID == "model-override" {
			out = append(out, f)
		}
	}
	return out
}

func TestModelOverrideFindings(t *testing.T) {
	tests := []struct {
		name, agents, user, local string
		level                     check.Level
		mention                   string
	}{
		{"no override says nothing", "", `{"env": {"CLAUDE_CODE_SUBAGENT_MODEL_FORCE": "1"}}`, "", "", ""},
		{"override in effect", `{"bushi-verifier": {"model": "opus", "effort": "high"}}`, "{}", "", check.OK, "bushi-verifier: model opus, effort high"},
		{"forced subagent model ignores the model", `{"bushi-verifier": {"model": "opus", "effort": "high"}}`, `{"env": {"CLAUDE_CODE_SUBAGENT_MODEL_FORCE": "1"}}`, "", check.Warn, "CLAUDE_CODE_SUBAGENT_MODEL_FORCE"},
		{"force off keeps the model", `{"bushi-verifier": {"model": "opus", "effort": "high"}}`, `{"env": {"CLAUDE_CODE_SUBAGENT_MODEL_FORCE": "0"}}`, "", check.OK, "bushi-verifier"},
		{"effort-only override ignores the force", `{"bushi-writer": {"effort": "low"}}`, `{"env": {"CLAUDE_CODE_SUBAGENT_MODEL_FORCE": "1"}}`, "", check.OK, "bushi-writer"},
		{"effort level variable beats the effort", `{"bushi-writer": {"effort": "low"}}`, "{}", `{"env": {"CLAUDE_CODE_EFFORT_LEVEL": "max"}}`, check.Warn, "CLAUDE_CODE_EFFORT_LEVEL"},
		{"built-in override in effect", `{"general-purpose": {"model": "sonnet", "effort": "high"}}`, "{}", "", check.OK, "general-purpose: model sonnet, effort high"},
		{"forced subagent model ignores the built-in's model", `{"general-purpose": {"model": "sonnet", "effort": "high"}}`, `{"env": {"CLAUDE_CODE_SUBAGENT_MODEL_FORCE": "1"}}`, "", check.Warn, "CLAUDE_CODE_SUBAGENT_MODEL_FORCE"},
		{"effort level variable beats the built-in's effort", `{"general-purpose": {"effort": "low"}}`, "{}", `{"env": {"CLAUDE_CODE_EFFORT_LEVEL": "max"}}`, check.Warn, "CLAUDE_CODE_EFFORT_LEVEL"},
		{"model-only override ignores the effort variable", `{"bushi-explorer": {"model": "claude-haiku-4-5"}}`, `{"env": {"CLAUDE_CODE_EFFORT_LEVEL": "max"}}`, "", check.OK, "bushi-explorer"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newSettingsFixture(t)
			f.write(t, filepath.Join(f.config, "settings.json"), tt.user)
			if tt.local != "" {
				f.write(t, filepath.Join(f.project, ".claude", "settings.local.json"), tt.local)
			}
			if tt.agents != "" {
				f.write(t, filepath.Join(f.config, "bushi", "config.json"), `{"schema": 7, "agents": `+tt.agents+`}`)
			}
			got := modelOverrideOnly(f.adapter(f.project).RuntimeChecks("/opt/bin/bushi"))
			if tt.mention == "" {
				if len(got) != 0 {
					t.Fatalf("findings without an override: %+v", got)
				}
				return
			}
			if len(got) != 1 {
				t.Fatalf("model-override findings = %+v, want one", got)
			}
			if got[0].Level != tt.level || !strings.Contains(got[0].Text(), tt.mention) {
				t.Errorf("finding = %v %q, want %v mentioning %q", got[0].Level, got[0].Text(), tt.level, tt.mention)
			}
			if got[0].Level == check.Warn && len(check.For(got, check.Install)) != 1 {
				t.Error("the warning does not reach install")
			}
		})
	}
}
