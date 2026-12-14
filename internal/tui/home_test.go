package tui

import (
	"image/color"
	"os"
	"strings"
	"testing"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/pavp/bushi/internal/config"
	"github.com/pavp/bushi/internal/ops"
	"github.com/pavp/bushi/internal/selfupdate"
)

func installed() fakeOps {
	return fakeOps{status: ops.Status{ConfigDir: "/c", Version: "0.2.0", Installed: true, Current: true}}
}

func TestHomeDescribesEveryItemAndItsKeys(t *testing.T) {
	f := installed()
	view := plain(New(&f))
	for _, want := range []string{
		"Install       Repair or re-render Bushi in /c",
		"Upgrade       Update the binary, then this bushi's install (this bushi)",
		"Models        Model and effort for each agent, general-purpose included",
		"Doctor        Check this install; a toggle checks all installs",
		"Uninstall     Remove Bushi from /c (shows the plan first)",
		"Quit",
		"↑/↓ move • enter select • q quit",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("home lacks %q:\n%s", want, view)
		}
	}
}

func TestHomeSuggestsTheActionTheStateCallsFor(t *testing.T) {
	stale := installed()
	stale.status.Current = false
	tests := []struct {
		name   string
		fake   fakeOps
		update bool
		want   string
		cursor string
	}{
		{"not installed", fakeOps{status: ops.Status{ConfigDir: "/c", Version: "0.2.0"}}, false, "▸ Install Bushi in /c", "Install"},
		{"another version", stale, false, "▸ Re-install: written by another bushi version", "Install"},
		{"update available", installed(), true, "▸ Upgrade to 0.3.0", "Upgrade"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tt.fake.update = selfupdate.Report{Version: "0.2.0", Latest: selfupdate.Version{Minor: 3}, Installed: selfupdate.Installed{Method: selfupdate.Brew}}
			var m tea.Model = New(&tt.fake)
			if tt.update {
				m = settle(t, m, m.Init())
			}
			view := plain(m)
			if !strings.Contains(view, "Suggested\n    "+tt.want+"   enter") {
				t.Errorf("home lacks the suggestion %q:\n%s", tt.want, view)
			}
			if got := menu[m.(Model).cursor]; got != tt.cursor {
				t.Errorf("cursor on %s, want %s", got, tt.cursor)
			}
			if tt.update && !strings.Contains(view, "0.2.0 → 0.3.0 via Homebrew; the menu reopens on the new version") {
				t.Errorf("Upgrade lacks the version change and method:\n%s", view)
			}
		})
	}
}

func TestHomeIgnoresTheRecordWhenTheTargetIsInstalled(t *testing.T) {
	f := installed()
	f.status.Recorded = []string{"/elsewhere"}
	f.update = selfupdate.Report{Version: "0.2.0", Latest: selfupdate.Version{Minor: 3}, Installed: selfupdate.Installed{Method: selfupdate.Brew}}
	want := installed()
	want.update = f.update
	got, base := New(&f), New(&want)
	if g, w := plain(settle(t, got, got.Init())), plain(settle(t, base, base.Init())); g != w {
		t.Errorf("an installed target changes with the record:\n%s\nwant\n%s", g, w)
	}
}

func TestHomeShowsNoSuggestionWhenNothingIsDue(t *testing.T) {
	f := installed()
	f.update = selfupdate.Report{Version: "0.3.0", Latest: selfupdate.Version{Minor: 3}}
	m := New(&f)
	view := plain(settle(t, m, m.Init()))
	if strings.Contains(view, "Suggested") || !strings.Contains(view, "up to date") {
		t.Errorf("current install:\n%s", view)
	}
}

func TestALateUpdateCheckLeavesAMovedCursor(t *testing.T) {
	f := installed()
	f.update = selfupdate.Report{Version: "0.2.0", Latest: selfupdate.Version{Minor: 3}}
	m := New(&f)
	cmd := m.Init()
	moved, _ := press(t, m, "down", "down")
	if got := menu[settle(t, moved, cmd).(Model).cursor]; got != "Models" {
		t.Errorf("cursor on %s after the check, want Models where the user left it", got)
	}
}

func TestHomeSummarizesEachAgentsModel(t *testing.T) {
	f := installed()
	f.models = ops.Models{Agents: []ops.Agent{
		{Name: "bushi-writer"},
		{Name: "bushi-explorer", Override: config.AgentOverride{Effort: "low"}},
		{Name: "bushi-verifier", Override: config.AgentOverride{Model: "opus", Effort: "high"}},
	}}
	m, _ := New(&f).Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	view := plain(m)
	if !strings.Contains(view, "Agents        writer session model   explorer session model·low   verifier opus·high") {
		t.Errorf("home lacks the agents line:\n%s", view)
	}
	if !strings.Contains(view, "Target        /c  ● installed, current") {
		t.Errorf("home lacks the target line:\n%s", view)
	}
}

func TestANarrowTerminalWrapsTheAgentsUnderTheirColumn(t *testing.T) {
	f := installed()
	f.models = ops.Models{Agents: []ops.Agent{
		{Name: "bushi-writer"}, {Name: "bushi-explorer"},
		{Name: "bushi-verifier", Override: config.AgentOverride{Model: "claude-sonnet-5-5", Effort: "medium"}},
	}}
	view := plain(New(&f))
	if !strings.Contains(view, "│ Agents        writer session model   explorer session model   verifier       │\n"+
		"   │               claude-sonnet-5-5·medium                                       │") {
		t.Errorf("an 80-column home does not wrap the agents under their column:\n%s", view)
	}
}

func TestHomeUsesNoCJKOrEmojiGlyphs(t *testing.T) {
	f := installed()
	f.update = selfupdate.Report{Version: "0.2.0", Latest: selfupdate.Version{Minor: 3}}
	m := New(&f)
	for _, r := range plain(settle(t, m, m.Init())) {
		if unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul) || r >= 0x1F000 {
			t.Errorf("home shows %q (U+%04X)", r, r)
		}
	}
}

func TestHomeFollowsTheTerminalWidthAndBackground(t *testing.T) {
	f := installed()
	m, _ := New(&f).Update(tea.WindowSizeMsg{Width: 60, Height: 40})
	if view := plain(m); !strings.Contains(view, "   "+strings.Repeat("─", 54)+"\n") {
		t.Errorf("a 60-column terminal: the footer rule is not 54 columns:\n%s", view)
	}
	dark := m.View().Content
	m, _ = m.Update(tea.BackgroundColorMsg{Color: color.White})
	if m.View().Content == dark || m.(Model).st.p.ink != newPalette(false).ink {
		t.Error("a light background keeps the dark palette")
	}
}

func TestANarrowHomeStaysWithinTheTerminal(t *testing.T) {
	f := installed()
	f.update = selfupdate.Report{Version: "0.2.0", Latest: selfupdate.Version{Minor: 3}, Installed: selfupdate.Installed{Method: selfupdate.Brew}}
	f.models = ops.Models{Agents: []ops.Agent{{Name: "bushi-writer"}, {Name: "bushi-explorer"}, {Name: "bushi-verifier"}}}
	for _, width := range []int{40, 60} {
		m, _ := New(&f).Update(tea.WindowSizeMsg{Width: width, Height: 30})
		m = settle(t, m, m.Init())
		for _, l := range strings.Split(plain(m), "\n") {
			if w := lipgloss.Width(l); w > width {
				t.Errorf("%d columns: a %d-column line: %q", width, w, l)
			}
		}
	}
}

// shortStates are the home screens the verifier found too tall at 60x20: a real-looking config dir,
// three agents and an update available.
func shortStates(t *testing.T) map[string]fakeOps {
	t.Helper()
	h, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home directory")
	}
	agents := ops.Models{Agents: []ops.Agent{
		{Name: "bushi-writer"}, {Name: "bushi-explorer"},
		{Name: "bushi-verifier", Override: config.AgentOverride{Model: "opus", Effort: "high"}},
	}}
	update := selfupdate.Report{Version: "0.2.0", Latest: selfupdate.Version{Minor: 3}, Installed: selfupdate.Installed{Method: selfupdate.Brew}}
	state := func(installed, current bool) fakeOps {
		return fakeOps{status: ops.Status{ConfigDir: h + "/.claude", Version: "0.2.0", Installed: installed, Current: current}, models: agents, update: update}
	}
	elsewhere := state(false, false)
	elsewhere.status.Recorded, elsewhere.status.ShellNamesDir = []string{h + "/.claude-bushi", h + "/.claude-work"}, true
	return map[string]fakeOps{"current": state(true, true), "another version": state(true, false), "missing": state(false, false), "elsewhere": elsewhere}
}

func TestHomeFitsShortTerminals(t *testing.T) {
	for _, size := range [][2]int{{60, 20}, {40, 15}} {
		w, h := size[0], size[1]
		for name, f := range shortStates(t) {
			m, _ := New(&f).Update(tea.WindowSizeMsg{Width: w, Height: h})
			view := plain(settle(t, m, m.Init()))
			if lines := strings.Count(view, "\n") + 1; lines > h {
				t.Errorf("%dx%d %s: %d lines:\n%s", w, h, name, lines, view)
			}
			if !strings.Contains(view, "↑/↓ move • enter select • q quit") {
				t.Errorf("%dx%d %s: the footer is missing:\n%s", w, h, name, view)
			}
			for _, l := range strings.Split(view, "\n") {
				if lipgloss.Width(l) > w {
					t.Errorf("%dx%d %s: a %d-column line: %q", w, h, name, lipgloss.Width(l), l)
				}
			}
			for _, item := range menu {
				if !strings.Contains(view, item) {
					t.Errorf("%dx%d %s: %s is missing:\n%s", w, h, name, item, view)
				}
			}
		}
	}
}

// fitsWithFooterLast checks a view against a terminal: no more lines than its height, none wider than
// its width, and the footer's keys on the last line.
func fitsWithFooterLast(t *testing.T, name, view string, w, h int, keys string) {
	t.Helper()
	lines := strings.Split(view, "\n")
	if len(lines) > h {
		t.Errorf("%dx%d %s: %d lines:\n%s", w, h, name, len(lines), view)
	}
	if last := strings.TrimSpace(lines[len(lines)-1]); last != keys {
		t.Errorf("%dx%d %s: the last line is %q, want the footer %q:\n%s", w, h, name, last, keys, view)
	}
	for _, l := range lines {
		if lipgloss.Width(l) > w {
			t.Errorf("%dx%d %s: a %d-column line: %q", w, h, name, lipgloss.Width(l), l)
		}
	}
}

func TestHomeWithSeveralInstallsKeepsItsFooterOnShortTerminals(t *testing.T) {
	agents := ops.Models{Agents: []ops.Agent{
		{Name: "bushi-writer"}, {Name: "bushi-explorer"},
		{Name: "bushi-verifier", Override: config.AgentOverride{Model: "opus", Effort: "high"}},
	}}
	for name, update := range map[string]selfupdate.Report{
		"development build": {},
		"update available":  {Version: "0.12.1", Latest: selfupdate.Version{Minor: 13}, Installed: selfupdate.Installed{Method: selfupdate.Brew}},
	} {
		for _, size := range [][2]int{{40, 15}, {60, 20}} {
			f, _ := severalRecorded(t)
			f.models, f.update = agents, update
			m, _ := press(t, New(f), "enter")
			m, _ = m.Update(tea.WindowSizeMsg{Width: size[0], Height: size[1]})
			view := plain(settle(t, m, m.Init()))
			fitsWithFooterLast(t, name, view, size[0], size[1], "↑/↓ move • enter select • q quit")
			for _, item := range switchMenu {
				if !strings.Contains(view, item) {
					t.Errorf("%dx%d %s: %s is missing:\n%s", size[0], size[1], name, item, view)
				}
			}
			if !strings.Contains(view, "this shell uses") {
				t.Errorf("%dx%d %s: the shell's directory notice is gone:\n%s", size[0], size[1], name, view)
			}
		}
	}
}

func TestHomeShortensOnlyTheHomeDirectory(t *testing.T) {
	h, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home directory")
	}
	if got := home(h + "/.claude"); got != "~/.claude" {
		t.Errorf("home(%q) = %q, want ~/.claude", h+"/.claude", got)
	}
	if got := home(h + "2/.claude"); got != h+"2/.claude" {
		t.Errorf("home(%q) = %q, want it unchanged", h+"2/.claude", got)
	}
}
