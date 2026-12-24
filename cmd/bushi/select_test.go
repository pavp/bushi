package main

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/pavp/bushi/internal/globalrecord"
	"github.com/pavp/bushi/internal/ops"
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
	if err := operations.Select(ops.Candidate{Dir: other}); err != nil || os.Getenv("CLAUDE_CONFIG_DIR") != other {
		t.Fatalf("Select(%s): err %v, CLAUDE_CONFIG_DIR=%q", other, err, os.Getenv("CLAUDE_CONFIG_DIR"))
	}
	s, err := operations.Status()
	if err != nil || s.ConfigDir != other || s.ShellDir != def || s.ShellNamesDir {
		t.Errorf("after Select: %+v, %v; want the target %s and the shell's %s, not named", s, err, other, def)
	}
	if err := operations.Select(ops.Candidate{Dir: def}); err != nil {
		t.Fatal(err)
	}
	if v, set := os.LookupEnv("CLAUDE_CONFIG_DIR"); set {
		t.Errorf("Select(default) left CLAUDE_CONFIG_DIR=%q; want it unset, as the shell spells the default", v)
	}
}

func TestSelectGoesBackToTheConfigDirAsTheShellSpellsIt(t *testing.T) {
	def, other := selectHome(t, "")
	for _, shell := range []string{def, def + "/", other + "/"} {
		shellConfigDir = shell
		t.Setenv("CLAUDE_CONFIG_DIR", shell)
		for _, away := range []ops.Candidate{{Dir: filepath.Join(filepath.Dir(def), "opencode"), Runtime: "opencode"}, {Dir: filepath.Join(filepath.Dir(def), ".claude-x")}} {
			if err := operations.Select(away); err != nil {
				t.Fatal(err)
			}
			if err := operations.Select(ops.Candidate{Dir: filepath.Clean(shell), Runtime: "claude-code"}); err != nil {
				t.Fatal(err)
			}
			if got := os.Getenv("CLAUDE_CONFIG_DIR"); got != shell {
				t.Errorf("back from %s, CLAUDE_CONFIG_DIR=%q; want the shell's %q", away.Dir, got, shell)
			}
		}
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

func TestTheShellsConfigDirIsBackBeforeTheHandoffRuns(t *testing.T) {
	_, other := selectHome(t, "")
	if err := operations.Select(ops.Candidate{Dir: other}); err != nil {
		t.Fatal(err)
	}
	seen, set := "", true
	m := upgradeInTUI(t, &fakeOps{upgraded: ops.Upgraded{Handoff: func() error {
		seen, set = os.LookupEnv("CLAUDE_CONFIG_DIR")
		return errors.New("no exec")
	}}})
	var stderr bytes.Buffer
	afterTUI(m, &stderr)
	if set {
		t.Errorf("the new binary would start with CLAUDE_CONFIG_DIR=%q; want the shell's unset variable", seen)
	}
}
