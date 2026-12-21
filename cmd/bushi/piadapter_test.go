package main

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/pavp/bushi/internal/agents/pi"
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
