package claude

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/check"
)

type settingsFixture struct {
	config, project, managed string
}

func newSettingsFixture(t *testing.T) settingsFixture {
	t.Helper()
	base := t.TempDir()
	f := settingsFixture{filepath.Join(base, "config"), filepath.Join(base, "repo"), filepath.Join(base, "managed")}
	for _, d := range []string{f.config, filepath.Join(f.project, ".claude"), f.managed} {
		os.MkdirAll(d, 0o755)
	}
	return f
}

func (f settingsFixture) write(t *testing.T, path, data string) {
	t.Helper()
	os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (f settingsFixture) adapter(cwd string) Adapter {
	return Adapter{Root: Root{Dir: f.config}, Cwd: cwd, ManagedDir: f.managed}
}

func only(findings []check.Finding, id string) []check.Finding {
	var out []check.Finding
	for _, f := range findings {
		if f.ID == id {
			out = append(out, f)
		}
	}
	return out
}

func TestEffectiveOutputStyleFollowsSettingsPrecedence(t *testing.T) {
	tests := []struct {
		name                         string
		user, shared, local, managed string
		level                        check.Level
		mention                      string
	}{
		{"user sets Bushi", `{"outputStyle": "Bushi"}`, "", "", "", check.OK, "user settings"},
		{"not set anywhere", "{}", "", "", "", check.Warn, "not set"},
		{"shared project overrides user", `{"outputStyle": "Bushi"}`, `{"outputStyle": "Explanatory"}`, "", "", check.Warn, filepath.Join(".claude", "settings.json")},
		{"local overrides shared", `{"outputStyle": "Bushi"}`, `{"outputStyle": "Bushi"}`, `{"outputStyle": "Learning"}`, "", check.Warn, "settings.local.json"},
		{"managed overrides everything", `{"outputStyle": "Bushi"}`, "", `{"outputStyle": "Bushi"}`, `{"outputStyle": "Corp"}`, check.Warn, "managed-settings.json"},
		{"local can restore Bushi over a shared style", `{}`, `{"outputStyle": "Explanatory"}`, `{"outputStyle": "Bushi"}`, "", check.OK, "settings.local.json"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newSettingsFixture(t)
			f.write(t, filepath.Join(f.config, "settings.json"), tt.user)
			if tt.shared != "" {
				f.write(t, filepath.Join(f.project, ".claude", "settings.json"), tt.shared)
			}
			if tt.local != "" {
				f.write(t, filepath.Join(f.project, ".claude", "settings.local.json"), tt.local)
			}
			if tt.managed != "" {
				f.write(t, filepath.Join(f.managed, "managed-settings.json"), tt.managed)
			}
			got := only(f.adapter(f.project).RuntimeChecks("/opt/bin/bushi"), "output-style")
			if len(got) != 1 || got[0].Level != tt.level || !strings.Contains(got[0].Message, tt.mention) {
				t.Fatalf("output-style = %+v, want %s mentioning %q", got, tt.level, tt.mention)
			}
			if !hasConsumer(got[0], check.Doctor) || !hasConsumer(got[0], check.SessionStart) {
				t.Errorf("consumers = %v, want doctor and session-start", got[0].Consumers)
			}
		})
	}
}

func hasConsumer(f check.Finding, c check.Consumer) bool {
	for _, x := range f.Consumers {
		if x == c {
			return true
		}
	}
	return false
}

func TestLocalSettingsAreReadAtTheRepositoryRoot(t *testing.T) {
	f := newSettingsFixture(t)
	os.MkdirAll(filepath.Join(f.project, ".git"), 0o755)
	sub := filepath.Join(f.project, "pkg", "deep")
	os.MkdirAll(sub, 0o755)
	f.write(t, filepath.Join(f.config, "settings.json"), `{"outputStyle": "Bushi"}`)
	f.write(t, filepath.Join(f.project, ".claude", "settings.local.json"), `{"outputStyle": "Learning"}`)
	got := only(f.adapter(sub).RuntimeChecks("/opt/bin/bushi"), "output-style")
	if len(got) != 1 || got[0].Level != check.Warn {
		t.Errorf("output-style from a subdirectory = %+v, want the root's local style to win", got)
	}
}

func TestProjectAgentsThatShadowBushisAreReported(t *testing.T) {
	f := newSettingsFixture(t)
	f.write(t, filepath.Join(f.project, ".claude", "agents", "bushi-writer.md"), "---\nname: bushi-writer\n---\n")
	f.write(t, filepath.Join(f.project, ".claude", "agents", "reviewer.md"), "---\nname: reviewer\n---\n")
	got := only(f.adapter(f.project).RuntimeChecks("/opt/bin/bushi"), "agent-shadowing")
	if len(got) != 1 || got[0].Level != check.Warn || !strings.Contains(got[0].Message, "bushi-writer") || got[0].Remedy == "" {
		t.Fatalf("agent-shadowing = %+v, want one warn for bushi-writer", got)
	}
	if !hasConsumer(got[0], check.SessionStart) {
		t.Errorf("consumers = %v, want session-start too", got[0].Consumers)
	}
	f2 := newSettingsFixture(t)
	if got := only(f2.adapter(f2.project).RuntimeChecks("/opt/bin/bushi"), "agent-shadowing"); len(got) != 1 || got[0].Level != check.OK {
		t.Errorf("no project agents = %+v, want ok", got)
	}
}

func TestMalformedProjectSettingsAreReportedAndSkipped(t *testing.T) {
	f := newSettingsFixture(t)
	f.write(t, filepath.Join(f.config, "settings.json"), `{"outputStyle": "Bushi"}`)
	f.write(t, filepath.Join(f.project, ".claude", "settings.json"), "{broken")
	got := f.adapter(f.project).RuntimeChecks("/opt/bin/bushi")
	if s := only(got, "settings-files"); len(s) != 1 || s[0].Level != check.Warn || !strings.Contains(s[0].Message, filepath.Join(f.project, ".claude", "settings.json")) {
		t.Errorf("settings-files = %+v, want one warn naming the broken file", s)
	}
	if s := only(got, "output-style"); len(s) != 1 || s[0].Level != check.OK {
		t.Errorf("output-style = %+v, want ok from user settings", s)
	}
}

func TestDisabledHooksFail(t *testing.T) {
	tests := []struct {
		name, user, managed string
		level               check.Level
		mention             string
	}{
		{"hooks enabled", `{}`, "", check.OK, ""},
		{"disableAllHooks in user settings", `{"disableAllHooks": true}`, "", check.Fail, "disableAllHooks"},
		{"allowManagedHooksOnly in managed settings", `{}`, `{"allowManagedHooksOnly": true}`, check.Fail, "allowManagedHooksOnly"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			f := newSettingsFixture(t)
			f.write(t, filepath.Join(f.config, "settings.json"), tt.user)
			if tt.managed != "" {
				f.write(t, filepath.Join(f.managed, "managed-settings.json"), tt.managed)
			}
			got := only(f.adapter(f.project).RuntimeChecks("/opt/bin/bushi"), "hooks-enabled")
			if len(got) != 1 || got[0].Level != tt.level || !strings.Contains(got[0].Message, tt.mention) {
				t.Errorf("hooks-enabled = %+v, want %s mentioning %q", got, tt.level, tt.mention)
			}
		})
	}
}

func TestABushiHookFromAnotherPathIsNotForeign(t *testing.T) {
	f := newSettingsFixture(t)
	f.write(t, filepath.Join(f.config, "settings.json"), `{"hooks": {"SessionStart": [{"hooks": [{"type": "command", "command": "/old/prefix/bin/bushi hook session-start"}]}]}}`)
	if got := only(f.adapter(f.project).RuntimeChecks("/opt/bin/bushi"), "foreign-hooks"); len(got) != 1 || got[0].Level != check.OK {
		t.Errorf("foreign-hooks = %+v, want ok", got)
	}
}

func TestAllowsShadowedByBushiAsks(t *testing.T) {
	f := newSettingsFixture(t)
	f.write(t, filepath.Join(f.config, "settings.json"), `{"permissions": {"allow": ["Bash(git push *)", "Bash(go test ./...)", "Bash(*)"]}}`)
	f.write(t, filepath.Join(f.project, ".claude", "settings.local.json"), `{"permissions": {"allow": ["Bash(git push origin main)", "Bash(git push:*)"]}}`)
	got := only(f.adapter(f.project).RuntimeChecks("/opt/bin/bushi"), "permissions-allow")
	if len(got) != 2 {
		t.Fatalf("permissions-allow = %+v, want the equal rule and the covered literal", got)
	}
	for i, want := range []string{"Bash(git push origin main)", "Bash(git push *)"} {
		if got[i].Level != check.Warn || !strings.Contains(got[i].Message, want) || !strings.Contains(got[i].Message, "Bash(git push *)") || got[i].Remedy == "" {
			t.Errorf("finding %d = %+v, want a warn about %s", i, got[i], want)
		}
	}
	clean := newSettingsFixture(t)
	clean.write(t, filepath.Join(clean.config, "settings.json"), `{"permissions": {"allow": ["Bash(go test ./...)"]}}`)
	if got := only(clean.adapter(clean.project).RuntimeChecks("/opt/bin/bushi"), "permissions-allow"); len(got) != 1 || got[0].Level != check.OK {
		t.Errorf("no shadowed allow = %+v, want ok", got)
	}
}

func TestDontAskModeIsReported(t *testing.T) {
	for _, tt := range []struct {
		settings string
		level    check.Level
	}{
		{`{"permissions": {"defaultMode": "dontAsk"}}`, check.Warn},
		{`{"permissions": {"defaultMode": "acceptEdits"}}`, check.OK},
		{`{}`, check.OK},
	} {
		f := newSettingsFixture(t)
		f.write(t, filepath.Join(f.config, "settings.json"), tt.settings)
		got := only(f.adapter(f.project).RuntimeChecks("/opt/bin/bushi"), "permissions-mode")
		if len(got) != 1 || got[0].Level != tt.level || !strings.Contains(got[0].Message, "claude -p") {
			t.Errorf("%s: permissions-mode = %+v, want %s mentioning claude -p", tt.settings, got, tt.level)
		}
	}
}

func TestWithoutAWorkingDirectorySettingsChecksAreSkipped(t *testing.T) {
	f := newSettingsFixture(t)
	got := f.adapter("").RuntimeChecks("/opt/bin/bushi")
	if len(only(got, "output-style"))+len(only(got, "agent-shadowing")) != 0 {
		t.Errorf("findings = %+v, want no settings checks", got)
	}
}
