package claude

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/check"
)

// problems drops ok results, which only doctor prints.
func problems(findings []check.Finding) []check.Finding {
	var out []check.Finding
	for _, f := range findings {
		if f.Level != check.OK {
			out = append(out, f)
		}
	}
	return out
}

func stubVersion(out string, err error) func(context.Context) (string, error) {
	return func(context.Context) (string, error) { return out, err }
}

func TestVersionFinding(t *testing.T) {
	tests := []struct {
		name    string
		version func(context.Context) (string, error)
		want    string
	}{
		{"at the minimum", stubVersion("2.1.328 (Claude Code)\n", nil), ""},
		{"above the minimum", stubVersion("2.10.0 (Claude Code)", nil), ""},
		{"below the minimum", stubVersion("2.1.327 (Claude Code)", nil), "older than 2.1.328"},
		{"claude missing", stubVersion("", errors.New("executable file not found")), "could not read the Claude Code version"},
		{"unparseable", stubVersion("garbage", nil), "could not parse"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := problems(Adapter{Root: Root{Dir: t.TempDir()}, Version: tt.version}.RuntimeChecks("/opt/bin/bushi"))
			if tt.want == "" {
				if len(got) != 0 {
					t.Errorf("findings = %+v, want none", got)
				}
				return
			}
			if len(got) != 1 || !strings.Contains(got[0].Message, tt.want) {
				t.Errorf("findings = %+v, want one mentioning %q", got, tt.want)
			}
		})
	}
}

func TestSamePurposeSkillsAreReported(t *testing.T) {
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "skills", "slice-plan"), 0o755)
	os.MkdirAll(filepath.Join(dir, "skills", "bushi-slice-plan"), 0o755)
	got := problems(Adapter{Root: Root{Dir: dir}}.RuntimeChecks("/opt/bin/bushi"))
	if len(got) != 1 || !strings.Contains(got[0].Message, filepath.Join(dir, "skills", "slice-plan")) || !strings.Contains(got[0].Message, "bushi-slice-plan") {
		t.Errorf("findings = %+v, want one naming skills/slice-plan and bushi-slice-plan", got)
	}
}

func TestFindingsCarryAStableIDALevelAndARemedy(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".claude")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "CLAUDE.md"), []byte("Always use tabs."), 0o644)
	os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"hooks": {"PreToolUse": [{"hooks": [{"type": "command", "command": "other-tool"}]}]}}`), 0o644)
	os.MkdirAll(filepath.Join(dir, "skills", "slice-plan"), 0o755)
	got := problems(Adapter{Root: Root{Dir: dir}, Home: home, Version: stubVersion("2.0.1", nil)}.RuntimeChecks("/opt/bin/bushi"))
	// Another tool's hook is reported as ok: it is not a problem.
	want := []string{"claude-version", "existing-instructions", "same-purpose-skill"}
	if len(got) != len(want) {
		t.Fatalf("findings = %+v, want %v", got, want)
	}
	for i, f := range got {
		if f.ID != want[i] || f.Level != check.Warn || f.Remedy == "" || strings.Contains(f.Message, f.Remedy) {
			t.Errorf("finding %d = %+v, want id %q, level warn and a remedy apart from the message", i, f, want[i])
		}
	}
}

func TestEveryCheckReportsOKWhenNothingIsWrong(t *testing.T) {
	got := Adapter{Root: Root{Dir: t.TempDir()}, Version: stubVersion("2.1.332 (Claude Code)", nil)}.RuntimeChecks("/opt/bin/bushi")
	want := []string{"claude-version", "existing-instructions", "foreign-hooks", "same-purpose-skill"}
	if len(got) != len(want) {
		t.Fatalf("findings = %+v, want ok for %v", got, want)
	}
	for i, f := range got {
		if f.ID != want[i] || f.Level != check.OK || len(f.Consumers) != 1 || f.Consumers[0] != check.Doctor {
			t.Errorf("finding %d = %+v, want ok %q for doctor only", i, f, want[i])
		}
	}
	if got[0].Message != "Claude Code 2.1.332" {
		t.Errorf("version ok message = %q", got[0].Message)
	}
}

func TestNilVersionSkipsTheCheck(t *testing.T) {
	if got := problems((Adapter{Root: Root{Dir: t.TempDir()}}).RuntimeChecks("/opt/bin/bushi")); len(got) != 0 {
		t.Errorf("findings = %+v", got)
	}
}

func TestExistingConfigurationFindings(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".claude")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "CLAUDE.md"), []byte(strings.Repeat("x", 4000)), 0o644)
	os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"hooks": {
		"SessionStart": [{"hooks": [{"type": "command", "command": "/opt/bin/bushi hook session-start"}]}],
		"PreToolUse": [{"matcher": "Bash", "hooks": [{"type": "command", "command": "other-tool check"}]}]
	}}`), 0o644)
	got := problems(Adapter{Root: Root{Dir: dir}, Home: home}.RuntimeChecks("/opt/bin/bushi"))
	if len(got) != 1 {
		t.Fatalf("findings = %+v, want only CLAUDE.md: another tool's hook is not a problem", got)
	}
	if !strings.Contains(got[0].Message, "about 1000 tokens") || !strings.Contains(got[0].Text(), "CLAUDE_CONFIG_DIR") {
		t.Errorf("CLAUDE.md finding = %q", got[0].Message)
	}
	hooks := only(Adapter{Root: Root{Dir: dir}}.RuntimeChecks("/opt/bin/bushi"), "foreign-hooks")
	if len(hooks) != 1 || !strings.Contains(hooks[0].Message, "1 hook command(s) from other tools") {
		t.Errorf("hook finding = %+v", hooks)
	}
}

func TestExistingInstructionsAdviseIsolationOnlyInTheDefaultDirectory(t *testing.T) {
	home := t.TempDir()
	dir := filepath.Join(home, ".claude-bushi")
	os.MkdirAll(dir, 0o755)
	os.WriteFile(filepath.Join(dir, "CLAUDE.md"), []byte("my own rules"), 0o644)
	got := only(Adapter{Root: Root{Dir: dir}, Home: home}.RuntimeChecks("/opt/bin/bushi"), "existing-instructions")
	if len(got) != 1 || got[0].Level != check.Warn {
		t.Fatalf("findings = %+v, want one existing-instructions warning", got)
	}
	if got[0].Remedy != "" || strings.Contains(got[0].Text(), "CLAUDE_CONFIG_DIR") {
		t.Errorf("finding = %q, want no advice to move into an isolated directory: it already is one", got[0].Text())
	}
}

func TestOnlyBushiHooksAndNoInstructionsFindNothing(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, "CLAUDE.md"), []byte("\n  \n"), 0o644)
	os.WriteFile(filepath.Join(dir, "settings.json"), []byte(`{"hooks": {"SessionStart": [{"hooks": [{"type": "command", "command": "/opt/bin/bushi hook session-start"}]}]}}`), 0o644)
	if got := problems((Adapter{Root: Root{Dir: dir}}).RuntimeChecks("/opt/bin/bushi")); len(got) != 0 {
		t.Errorf("findings = %+v", got)
	}
}
