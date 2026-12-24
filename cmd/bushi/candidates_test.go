package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/pavp/bushi/internal/agents/claude"
	"github.com/pavp/bushi/internal/globalrecord"
	"github.com/pavp/bushi/internal/ops"
	"github.com/pavp/bushi/internal/tui"
)

func TestStatusListsEveryRecordedInstallThenTheShellsTarget(t *testing.T) {
	home, def, other := installHome(t)
	work, gone := filepath.Join(home, ".claude-work"), filepath.Join(home, ".claude-gone")
	for _, d := range []string{other, gone, work} {
		installInto(t, d)
	}
	if err := os.RemoveAll(gone); err != nil {
		t.Fatal(err)
	}
	s, err := operations.Status()
	if err != nil {
		t.Fatal(err)
	}
	want := []ops.Candidate{
		{Dir: other, Runtime: claude.RuntimeID, Installed: true, Current: true, Recorded: true},
		{Dir: gone, Runtime: claude.RuntimeID, Recorded: true},
		{Dir: work, Runtime: claude.RuntimeID, Installed: true, Current: true, Recorded: true},
		{Dir: def, Runtime: claude.RuntimeID, Shell: true},
	}
	if !slices.Equal(s.Candidates, want) {
		t.Errorf("candidates %+v\nwant %+v", s.Candidates, want)
	}
	if p := globalrecord.Path(filepath.Join(home, ".bushi")); s.RecordPath != p {
		t.Errorf("record path %q, want %q", s.RecordPath, p)
	}
	if _, err := os.Stat(def); err == nil {
		t.Errorf("Status created %s", def)
	}
}

func TestTheSelectorLeavesOutARuntimeItDoesNotKnow(t *testing.T) {
	home, def, other := installHome(t)
	installInto(t, other)
	recordDir := filepath.Join(home, ".bushi")
	r, err := globalrecord.Load(recordDir)
	if err != nil {
		t.Fatal(err)
	}
	r.Add(filepath.Join(home, ".other"), "other-runtime")
	if err := globalrecord.Save(recordDir, r); err != nil {
		t.Fatal(err)
	}
	s, err := operations.Status()
	if err != nil {
		t.Fatal(err)
	}
	want := []ops.Candidate{
		{Dir: other, Runtime: claude.RuntimeID, Installed: true, Current: true, Recorded: true},
		{Dir: def, Runtime: claude.RuntimeID, Shell: true},
	}
	if !slices.Equal(s.Candidates, want) {
		t.Errorf("candidates %+v\nwant %+v", s.Candidates, want)
	}
	if !slices.Equal(s.Recorded, []string{other}) {
		t.Errorf("recorded %v, want only %s", s.Recorded, other)
	}
}

func TestTheShellsRecordedTargetIsListedOnce(t *testing.T) {
	home, _, other := installHome(t)
	installInto(t, other)
	shellConfigDir = other + string(filepath.Separator)
	t.Setenv("CLAUDE_CONFIG_DIR", shellConfigDir)
	s, err := operations.Status()
	if err != nil {
		t.Fatal(err)
	}
	if want := []ops.Candidate{{Dir: other, Runtime: claude.RuntimeID, Installed: true, Current: true, Recorded: true, Shell: true}}; !slices.Equal(s.Candidates, want) {
		t.Errorf("candidates %+v, want %+v (home %s)", s.Candidates, want, home)
	}
}

func TestTheSelectorOpensTheChosenInstallAndTheShellsDirComesBack(t *testing.T) {
	home, _, other := installHome(t)
	work := filepath.Join(home, ".claude-work")
	installInto(t, other)
	installInto(t, work)
	m, _ := tea.Model(tui.New(operations)).Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	if v := ansi.Strip(m.View().Content); !strings.Contains(v, "Choose an install") || !strings.Contains(v, "▸ ~/.claude-bushi") {
		t.Fatalf("the selector does not open on ~/.claude-bushi:\n%s", v)
	}
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if got := os.Getenv("CLAUDE_CONFIG_DIR"); got != work {
		t.Errorf("CLAUDE_CONFIG_DIR=%q after choosing %s", got, work)
	}
	if v := ansi.Strip(m.View().Content); !strings.Contains(v, "~/.claude-work  ● installed, current") {
		t.Errorf("home does not show the chosen install:\n%s", v)
	}
	var stderr bytes.Buffer
	afterTUI(m, &stderr)
	if v, set := os.LookupEnv("CLAUDE_CONFIG_DIR"); set {
		t.Errorf("after the TUI CLAUDE_CONFIG_DIR=%q; want the shell's unset variable", v)
	}
}
