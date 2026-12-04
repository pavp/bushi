package tui

import (
	"image/color"
	"strings"
	"testing"
	"unicode"

	tea "charm.land/bubbletea/v2"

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
		"Upgrade       Replace bushi with the latest release",
		"Models        Model and effort for writer, explorer and verifier",
		"Doctor        Check the install, hooks, engram and Context7",
		"Uninstall     Remove Bushi from /c (shows the plan first)",
		"Quit",
		"↑/↓ move • enter select • q quit",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("home lacks %q:\n%s", want, view)
		}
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
