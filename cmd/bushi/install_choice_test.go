package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/pavp/bushi/internal/check"
	"github.com/pavp/bushi/internal/config"
	"github.com/pavp/bushi/internal/globalrecord"
	"github.com/pavp/bushi/internal/install"
	"github.com/pavp/bushi/internal/ops"
	"github.com/pavp/bushi/internal/tui"
)

// installHome gives the test an empty home, without creating the default config dir, and restores shellConfigDir.
func installHome(t *testing.T) (home, def, other string) {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	tmp := filepath.Join(home, "tmp")
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	t.Setenv(globalrecord.HomeEnv, filepath.Join(home, ".bushi"))
	t.Setenv("TMPDIR", tmp)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	os.Unsetenv("CLAUDE_CONFIG_DIR")
	prev := shellConfigDir
	shellConfigDir = ""
	t.Cleanup(func() { shellConfigDir = prev })
	return home, filepath.Join(home, ".claude"), filepath.Join(home, ".claude-bushi")
}

// installInto installs Bushi in dir and leaves CLAUDE_CONFIG_DIR unset, as a shell that never set it.
func installInto(t *testing.T, dir string) {
	t.Helper()
	os.Setenv("CLAUDE_CONFIG_DIR", dir)
	defer os.Unsetenv("CLAUDE_CONFIG_DIR")
	var out bytes.Buffer
	if err := operations.Install(install.Options{NoEngram: true, NoContext7: true, Out: &out}); err != nil {
		t.Fatalf("install %s: %v\n%s", dir, err, out.String())
	}
}

func homeView(m tea.Model) string {
	m, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	return ansi.Strip(m.View().Content)
}

func TestModelsSaveReachesTheOnlyRecordedInstallWhenTheShellNamesNoConfigDir(t *testing.T) {
	_, def, other := installHome(t)
	installInto(t, other)
	m := tui.New(operations)
	v := homeView(m)
	if !strings.Contains(v, "~/.claude-bushi") || !strings.Contains(v, "this shell uses ~/.claude;") {
		t.Errorf("home does not show the recorded install and the shell's notice:\n%s", v)
	}
	var out bytes.Buffer
	agents := []install.AgentChange{{Name: "bushi-writer", Override: config.AgentOverride{Model: "sonnet", Effort: "medium"}}}
	if err := operations.Install(install.Options{Agents: agents, Out: &out}); err != nil {
		t.Fatalf("models save: %v\n%s", err, out.String())
	}
	cfg, err := config.Load(other)
	if err != nil || cfg.Agents["bushi-writer"].Model != "sonnet" {
		t.Errorf("config in %s: %+v, %v; want bushi-writer on sonnet", other, cfg.Agents, err)
	}
	if _, err := os.Stat(def); err == nil {
		t.Errorf("%s was created", def)
	}
	var stderr bytes.Buffer
	afterTUI(m, &stderr)
	if v, set := os.LookupEnv("CLAUDE_CONFIG_DIR"); set {
		t.Errorf("after the TUI CLAUDE_CONFIG_DIR=%q; want the shell's unset variable", v)
	}
}

func TestUninstallAndDoctorTargetTheOpenedInstall(t *testing.T) {
	_, _, other := installHome(t)
	installInto(t, other)
	tui.New(operations)
	var out bytes.Buffer
	if err := operations.Uninstall(install.Options{DryRun: true, Out: &out}); err != nil {
		t.Fatalf("uninstall dry run: %v\n%s", err, out.String())
	}
	if !strings.Contains(out.String(), ".claude-bushi") {
		t.Errorf("uninstall dry run does not name .claude-bushi:\n%s", out.String())
	}
	r, err := operations.Doctor(true)
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range r.Findings {
		if f.ID == "manifest" && f.Level == check.Fail {
			t.Errorf("doctor checked a dir without Bushi: %s", f.Text())
		}
	}
}

func TestAStaleRecordedInstallIsNotOpened(t *testing.T) {
	_, _, other := installHome(t)
	installInto(t, other)
	if err := os.RemoveAll(other); err != nil {
		t.Fatal(err)
	}
	v := homeView(tui.New(operations))
	if e, set := os.LookupEnv("CLAUDE_CONFIG_DIR"); set {
		t.Errorf("CLAUDE_CONFIG_DIR=%q; want it unset for a stale record", e)
	}
	if strings.Contains(v, "this shell uses") {
		t.Errorf("home shows the shell's notice for a stale record:\n%s", v)
	}
}

func TestTheShellsNamedConfigDirWinsOverTheRecordedInstall(t *testing.T) {
	home, _, other := installHome(t)
	installInto(t, other)
	x := filepath.Join(home, ".claude-x")
	shellConfigDir = x
	t.Setenv("CLAUDE_CONFIG_DIR", x)
	v := homeView(tui.New(operations))
	if got := os.Getenv("CLAUDE_CONFIG_DIR"); got != x {
		t.Errorf("CLAUDE_CONFIG_DIR=%q; want the shell's %s", got, x)
	}
	if strings.Contains(v, "this shell uses") || !strings.Contains(v, "~/.claude-x") {
		t.Errorf("home does not target the shell's dir without a notice:\n%s", v)
	}
}

func TestAnInstalledDefaultDirWinsOverAnotherRecordedInstall(t *testing.T) {
	_, def, other := installHome(t)
	installInto(t, other)
	installInto(t, def)
	v := homeView(tui.New(operations))
	if e, set := os.LookupEnv("CLAUDE_CONFIG_DIR"); set {
		t.Errorf("CLAUDE_CONFIG_DIR=%q; want it unset for the default dir", e)
	}
	if strings.Contains(v, "this shell uses") {
		t.Errorf("home shows the shell's notice for the default dir:\n%s", v)
	}
}

func TestTwoRecordedInstallsOpenNeitherWithoutAChoice(t *testing.T) {
	home, _, other := installHome(t)
	installInto(t, other)
	installInto(t, filepath.Join(home, ".claude-work"))
	tui.New(operations)
	if e, set := os.LookupEnv("CLAUDE_CONFIG_DIR"); set {
		t.Errorf("CLAUDE_CONFIG_DIR=%q; want it unset with two recorded installs", e)
	}
}

func TestTheShellsNamedConfigDirIsRestoredAfterTheTUI(t *testing.T) {
	home, _, other := installHome(t)
	installInto(t, other)
	shellConfigDir = other
	t.Setenv("CLAUDE_CONFIG_DIR", other)
	m := tui.New(operations)
	if err := operations.Select(ops.Candidate{Dir: filepath.Join(home, "elsewhere")}); err != nil {
		t.Fatal(err)
	}
	var stderr bytes.Buffer
	afterTUI(m, &stderr)
	if got := os.Getenv("CLAUDE_CONFIG_DIR"); got != other {
		t.Errorf("after the TUI CLAUDE_CONFIG_DIR=%q; want the shell's %s", got, other)
	}
}
