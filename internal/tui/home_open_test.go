package tui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/pavp/bushi/internal/ops"
)

// onlyRecorded is a shell that names no config dir, its default without Bushi, and one install recorded elsewhere.
func onlyRecorded() *fakeOps {
	shell := ops.Status{ConfigDir: "/u/.claude", ShellDir: "/u/.claude", Version: "0.2.0", Recorded: []string{"/u/.claude-bushi"}}
	opened := ops.Status{ConfigDir: "/u/.claude-bushi", ShellDir: "/u/.claude", Version: "0.2.0", Installed: true, Current: true, Recorded: []string{}}
	return &fakeOps{status: shell, selectStatus: map[string]ops.Status{"/u/.claude-bushi": opened, "/u/.claude": shell}}
}

func TestHomeOpensTheOnlyRecordedInstallWhenTheShellNamesNone(t *testing.T) {
	f := onlyRecorded()
	m, _ := New(f).Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	if !slices.Equal(f.selected, []string{"/u/.claude-bushi"}) {
		t.Fatalf("selected %v, want only the recorded install", f.selected)
	}
	view := plain(m)
	for _, want := range []string{"/u/.claude-bushi  ● installed, current", "this shell uses /u/.claude; Claude Code started here", "does not load this", "Repair or re-render Bushi in /u/.claude-bushi"} {
		if !strings.Contains(view, want) {
			t.Errorf("home lacks %q:\n%s", want, view)
		}
	}
	for _, gone := range []string{"not installed", "CLAUDE_CONFIG_DIR="} {
		if strings.Contains(view, gone) {
			t.Errorf("home still shows %q:\n%s", gone, view)
		}
	}
}

func TestHomeKeepsTheShellsDirectoryWhenItIsNamedInstalledOrOneOfSeveral(t *testing.T) {
	for name, change := range map[string]func(*fakeOps){
		"shell names a dir":   func(f *fakeOps) { f.status.ShellNamesDir = true },
		"shell dir installed": func(f *fakeOps) { f.status.Installed, f.status.Current = true, true },
		"two recorded":        func(f *fakeOps) { f.status.Recorded = append(f.status.Recorded, "/u/.claude-work") },
		"none recorded":       func(f *fakeOps) { f.status.Recorded = nil },
	} {
		f := onlyRecorded()
		change(f)
		m, _ := New(f).Update(tea.WindowSizeMsg{Width: 100, Height: 40})
		if len(f.selected) != 0 || m.(Model).status.ConfigDir != "/u/.claude" {
			t.Errorf("%s: selected %v, target %s; want the shell's directory untouched", name, f.selected, m.(Model).status.ConfigDir)
		}
		if strings.Contains(plain(m), "this shell uses") {
			t.Errorf("%s: home says the shell uses another directory:\n%s", name, plain(m))
		}
	}
}

func TestHomeGoesBackToTheShellsDirectoryWhenTheRecordedInstallIsGone(t *testing.T) {
	f := onlyRecorded()
	f.selectStatus["/u/.claude-bushi"] = ops.Status{ConfigDir: "/u/.claude-bushi", ShellDir: "/u/.claude", Version: "0.2.0"}
	m, _ := New(f).Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	if !slices.Equal(f.selected, []string{"/u/.claude-bushi", "/u/.claude"}) || m.(Model).status.ConfigDir != "/u/.claude" {
		t.Fatalf("selected %v, target %s; want the shell's directory back", f.selected, m.(Model).status.ConfigDir)
	}
	if view := plain(m); !strings.Contains(view, "/u/.claude  ● not installed") || !strings.Contains(view, "▸ Install Bushi in /u/.claude") || strings.Contains(view, "this shell uses") {
		t.Errorf("home after a stale record entry:\n%s", view)
	}
}
