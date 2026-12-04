package main

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/pavp/bushi/internal/globalrecord"
	"github.com/pavp/bushi/internal/tui"
)

// selectHome gives the test a home with a default config dir and another one, and restores shellConfigDir.
func selectHome(t *testing.T, shell string) (def, other string) {
	t.Helper()
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	def, other = filepath.Join(home, ".claude"), filepath.Join(home, ".claude-bushi")
	for _, d := range []string{def, other} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("HOME", home)
	t.Setenv(globalrecord.HomeEnv, t.TempDir())
	t.Setenv("CLAUDE_CONFIG_DIR", shell)
	prev := shellConfigDir
	shellConfigDir = shell
	t.Cleanup(func() { shellConfigDir = prev })
	return def, other
}

func TestSelectSetsTheConfigDirAndUnsetsItForTheDefault(t *testing.T) {
	def, other := selectHome(t, "")
	if err := operations.Select(other); err != nil || os.Getenv("CLAUDE_CONFIG_DIR") != other {
		t.Fatalf("Select(%s): err %v, CLAUDE_CONFIG_DIR=%q", other, err, os.Getenv("CLAUDE_CONFIG_DIR"))
	}
	s, err := operations.Status()
	if err != nil || s.ConfigDir != other || s.ShellDir != def || s.ShellNamesDir {
		t.Errorf("after Select: %+v, %v; want the target %s and the shell's %s, not named", s, err, other, def)
	}
	if err := operations.Select(def); err != nil {
		t.Fatal(err)
	}
	if v, set := os.LookupEnv("CLAUDE_CONFIG_DIR"); set {
		t.Errorf("Select(default) left CLAUDE_CONFIG_DIR=%q; want it unset, as the shell spells the default", v)
	}
}

func TestStatusSaysWhenTheShellNamesTheConfigDir(t *testing.T) {
	_, other := selectHome(t, "")
	shellConfigDir = other
	t.Setenv("CLAUDE_CONFIG_DIR", other)
	s, err := operations.Status()
	if err != nil || !s.ShellNamesDir || s.ShellDir != other || s.ConfigDir != other {
		t.Errorf("status %+v, %v; want the shell naming %s", s, err, other)
	}
}

func TestTheShellsConfigDirIsBackBeforeTheUpgradeRuns(t *testing.T) {
	_, other := selectHome(t, "")
	if err := operations.Select(other); err != nil {
		t.Fatal(err)
	}
	prev := applyUpgrade
	t.Cleanup(func() { applyUpgrade = prev })
	seen, set := "", true
	applyUpgrade = func(stdout, stderr io.Writer) int { seen, set = os.LookupEnv("CLAUDE_CONFIG_DIR"); return 0 }
	m := tea.Model(tui.New(&fakeOps{}))
	for _, k := range []tea.KeyPressMsg{{Code: tea.KeyDown}, {Code: tea.KeyEnter}, {Code: tea.KeyEnter}} {
		m, _ = m.Update(k)
	}
	var stdout, stderr bytes.Buffer
	afterTUI(m, &stdout, &stderr)
	if set {
		t.Errorf("the upgrade ran with CLAUDE_CONFIG_DIR=%q; want the shell's unset variable", seen)
	}
}
