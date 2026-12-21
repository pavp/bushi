package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/pavp/bushi/internal/agents/pi"
	"github.com/pavp/bushi/internal/globalrecord"
)

func TestNewAdapterBuildsThePiAdapterOnItsAgentDirectory(t *testing.T) {
	dir := t.TempDir()
	home := t.TempDir()
	a, err := newAdapter(pi.RuntimeID, recordedEnv(pi.RuntimeID, dir), home, false)
	if err != nil {
		t.Fatal(err)
	}
	want, _ := filepath.EvalSymlinks(dir)
	if a.RuntimeID() != pi.RuntimeID || a.ConfigDir() != want {
		t.Fatalf("adapter = %s on %q, want %s on %q", a.RuntimeID(), a.ConfigDir(), pi.RuntimeID, want)
	}
	if cwd, _ := os.Getwd(); a.(pi.Adapter).Home != home || a.(pi.Adapter).Cwd != cwd {
		t.Errorf("adapter checks home %q and project %q, want %q and %q", a.(pi.Adapter).Home, a.(pi.Adapter).Cwd, home, cwd)
	}
	if got := dirEnv(pi.RuntimeID); got != "PI_CODING_AGENT_DIR" {
		t.Fatalf("dirEnv(pi) = %q, want PI_CODING_AGENT_DIR", got)
	}
}

func TestARecordedPiInstallReadsTheSameWebSettingsAsThePiThatUsesIt(t *testing.T) {
	home, xdg := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", xdg)
	agent, custom := filepath.Join(home, ".pi", "agent"), t.TempDir()
	if err := os.MkdirAll(agent, 0o755); err != nil {
		t.Fatal(err)
	}
	inXDG := filepath.Join(xdg, "pi", "web-search.json")
	for _, tc := range []struct{ name, shell, recorded, want string }{
		{"default directory", "", agent, inXDG},
		{"default directory, shell on another", custom, agent, inXDG},
		{"default directory named by the shell", agent, agent, filepath.Join(agent, "web-search.json")},
		{"another directory", "", custom, filepath.Join(custom, "web-search.json")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Setenv("PI_CODING_AGENT_DIR", tc.shell)
			a, err := newAdapter(pi.RuntimeID, recordedEnv(pi.RuntimeID, tc.recorded), home, false)
			if err != nil {
				t.Fatal(err)
			}
			got := a.(pi.Adapter).WebSettings
			if !globalrecord.SameDir(filepath.Dir(got), filepath.Dir(tc.want)) || !globalrecord.SameDir(a.ConfigDir(), tc.recorded) {
				t.Errorf("web settings = %s in %s, want %s in %s", got, a.ConfigDir(), tc.want, tc.recorded)
			}
		})
	}
}
