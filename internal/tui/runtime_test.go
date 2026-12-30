package tui

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/pavp/bushi/internal/config"
	"github.com/pavp/bushi/internal/ops"
)

// bothRuntimes is the design's selector: installs of Claude Code and OpenCode, of this bushi and another.
func bothRuntimes(t *testing.T) *fakeOps {
	t.Helper()
	f, h := byBinary(t)
	oc, other := h+"/.config/opencode", h+"/.bushi-dev/bin/bushi"
	f.status.Candidates = []ops.Candidate{
		{Dir: h + "/.claude-bushi", Runtime: "claude-code", Installed: true, Current: true, Recorded: true},
		{Dir: h + "/.claude-bushi-1", Runtime: "claude-code", Installed: true, Recorded: true},
		{Dir: oc, Runtime: "opencode", Installed: true, Current: true, Recorded: true, Shell: true},
		{Dir: h + "/.claude-bushi-dev", Runtime: "claude-code", Installed: true, Recorded: true, Foreign: other},
		{Dir: h + "/.opencode-dev", Runtime: "opencode", Installed: true, Recorded: true, Foreign: other},
		{Dir: h + "/.claude-old", Runtime: "claude-code", Recorded: true},
		{Dir: h + "/.claude", Runtime: "claude-code", Shell: true},
	}
	opened := f.status
	opened.ConfigDir, opened.ShellDir, opened.Runtime, opened.RuntimeVersion, opened.Installed, opened.Current = oc, oc, "opencode", "2.6.7", true, true
	f.selectStatus[oc] = opened
	f.models.Agents = []ops.Agent{
		{Name: "bushi-writer", Override: config.AgentOverride{Model: "claude-agent/sonnet"}},
		{Name: "bushi-explorer", Override: config.AgentOverride{Model: "opencode/deepseek", Effort: "low"}},
		{Name: "bushi-verifier"},
	}
	return f
}

func onOpenCode(t *testing.T, w, h int) (*fakeOps, tea.Model) {
	t.Helper()
	f := bothRuntimes(t)
	m, _ := press(t, checkedSelector(t, f), "down", "down", "enter")
	m, _ = m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	return f, m
}

func TestTheSelectorNamesEachInstallsRuntime(t *testing.T) {
	for _, tt := range []struct {
		w, h int
		want []string
	}{
		{120, 40, []string{
			"6 installs recorded in ~/.bushi/installs.json. This shell uses ~/.claude for Claude Code and ~/.config/opencode for OpenCode.",
			"▸ ~/.claude-bushi           Claude Code   ● installed, current",
			"  ~/.claude-bushi-1         Claude Code   ● installed · written by an older bushi; u refreshes it",
			"  ~/.config/opencode        OpenCode      ● installed, current",
			"  ~/.claude-bushi-dev       Claude Code   ● installed · hooks run another bushi",
			"  ~/.opencode-dev           OpenCode      ● installed · plugin runs another bushi",
			"  ~/.claude                 Claude Code   not installed · this shell · install here",
			"  ~/.claude-old             Claude Code   ○ directory missing; doctor can prune it",
		}},
		{80, 24, []string{
			"This shell uses ~/.claude for Claude Code and ~/.config/opencode for OpenCode.",
			"▸ ~/.claude-bushi      Claude Code  ● installed, current",
			"  ~/.claude-bushi-1    Claude Code  ● older bushi; u refreshes it",
			"  ~/.config/opencode   OpenCode     ● installed, current",
			"  ~/.claude-bushi-dev  Claude Code  ● hooks run another bushi",
			"  ~/.opencode-dev      OpenCode     ● plugin runs another bushi",
			"  ~/.claude            Claude Code  not installed · install here",
			"  ~/.claude-old        Claude Code  ○ missing; doctor can prune it",
		}},
	} {
		m, _ := checkedSelector(t, bothRuntimes(t)).Update(tea.WindowSizeMsg{Width: tt.w, Height: tt.h})
		view := plain(m)
		words, at := flat(view), 0
		for i, w := range tt.want {
			if i > 0 && !strings.Contains(view, w) {
				t.Errorf("%dx%d: the selector lacks the row %q:\n%s", tt.w, tt.h, w, view)
				continue
			}
			k := strings.Index(words[at:], flat(w))
			if k < 0 {
				t.Errorf("%dx%d: %q is missing or out of order:\n%s", tt.w, tt.h, w, view)
				continue
			}
			at += k + len(flat(w))
		}
	}
}

func TestANarrowSelectorTellsTheDirectoriesApart(t *testing.T) {
	m, _ := checkedSelector(t, bothRuntimes(t)).Update(tea.WindowSizeMsg{Width: 40, Height: 30})
	view := plain(m)
	for _, want := range []string{"…ude-bushi  Claude    ●", "…e-bushi-1  Claude    ●", "…/opencode  OpenCode  ●", "…ncode-dev  OpenCode  ●"} {
		if !strings.Contains(view, want) {
			t.Errorf("the selector lacks %q:\n%s", want, view)
		}
	}
}

func TestOpeningAnInstallSelectsItsRuntime(t *testing.T) {
	f, m := onOpenCode(t, 120, 40)
	if len(f.selectedRuntimes) != 1 || f.selectedRuntimes[0] != "opencode" {
		t.Fatalf("selected %v of runtimes %v, want the OpenCode install", f.selected, f.selectedRuntimes)
	}
	view := plain(m)
	for _, want := range []string{
		"bushi 0.16.0 · OpenCode",
		"Runtime       OpenCode 2.6.7",
		"Target        ~/.config/opencode  ● installed, current",
		"Agents        writer    claude-agent/sonnet",
		"              explorer  opencode/deepseek·low",
		"              verifier  session model",
		"Model and effort for writer, explorer, verifier and reviewer on OpenCode",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("home lacks %q:\n%s", want, view)
		}
	}
	if s := m.(Model).st; !strings.Contains(m.View().Content, s.pinned.Render("claude-agent/sonnet")) || strings.Contains(view, "experimental") {
		t.Errorf("home does not use the board's colour for the model, or calls OpenCode experimental:\n%s", view)
	}
	rest := strings.Replace(view, "Repair Bushi in ~/.config/opencode, or install it for Claude Code", "", 1)
	if rest == view || strings.Contains(rest, "Claude Code") || strings.Contains(view, "general-purpose") {
		t.Errorf("home on OpenCode speaks of Claude Code:\n%s", view)
	}
	m, _ = pickItem(t, m, "Uninstall")
	if view := plain(m); !strings.Contains(view, "Uninstall  OpenCode · ~/.config/opencode") {
		t.Errorf("the uninstall title does not name the runtime:\n%s", view)
	}
}

func TestHomeOnOpenCodeFitsShortTerminals(t *testing.T) {
	for _, size := range [][2]int{{40, 15}, {60, 20}, {80, 24}} {
		_, m := onOpenCode(t, size[0], size[1])
		fitsWithFooterLast(t, "OpenCode", plain(m), size[0], size[1], "↑/↓ move • enter select • q quit")
	}
}

func TestClaudeCodesHomeNamesItAndShowsNoRuntimeRow(t *testing.T) {
	f := installed()
	m, _ := New(&f).Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	if view := plain(m); !strings.Contains(view, " · Claude Code") || strings.Contains(view, "experimental") || strings.Contains(view, "OpenCode") {
		t.Errorf("home on Claude Code:\n%s", view)
	}
}

func TestAnUpgradeSaysWhatEachRefreshedRuntimeNeeds(t *testing.T) {
	const (
		claude  = "Restart your Claude Code sessions: running ones keep the old hooks and engram."
		loads   = "A running OpenCode loads the new version by itself."
		service = "To use the new engram in OpenCode, run opencode service restart; it ends the sessions running in it."
	)
	for _, tt := range []struct {
		runtimes     []string
		from, engram string
		want         []string
	}{
		{nil, "1", "1", []string{claude}},
		{nil, "1", "2", []string{claude}},
		{[]string{"opencode"}, "1", "1", []string{loads}},
		{[]string{"opencode"}, "1", "2", []string{loads, service}},
		{[]string{"claude-code", "opencode"}, "1", "1", []string{claude, loads}},
		{[]string{"claude-code", "opencode"}, "1", "2", []string{claude, loads, service}},
		{[]string{"claude-code", "opencode"}, "", "2", []string{service}},
		{[]string{"claude-code", "opencode"}, "", "1", nil},
		{nil, "", "2", nil},
	} {
		u := ops.Upgraded{From: tt.from, To: "2", Runtimes: tt.runtimes, EngramFrom: "1", EngramTo: tt.engram}
		if got := UpgradeNotes(u); !slices.Equal(got, tt.want) {
			t.Errorf("runtimes %v, bushi from %q, engram 1 to %s: %q, want %q", tt.runtimes, tt.from, tt.engram, got, tt.want)
		}
		if s := upgradeSummary(u, time.Second); len(tt.want) > 0 && !strings.HasSuffix(s, "\n"+strings.Join(tt.want, "\n")) {
			t.Errorf("the result does not end with %q:\n%s", tt.want, s)
		}
	}
}
