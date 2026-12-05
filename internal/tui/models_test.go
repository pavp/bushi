package tui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/pavp/bushi/internal/config"
	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/install"
	"github.com/pavp/bushi/internal/ops"
)

func modelsFake() *fakeOps {
	return &fakeOps{models: ops.Models{
		Agents: []ops.Agent{
			{Name: "bushi-writer", Role: "Bounded implementation worker."},
			{Name: "bushi-explorer", Override: config.AgentOverride{Effort: "low"}, Role: "Read-only explorer."},
			{Name: "bushi-verifier", Override: config.AgentOverride{Model: "opus", Effort: "high"}, Role: "Independent verifier."},
		},
		Catalog: []content.Model{
			{ID: "opus", Efforts: []string{"low", "medium", "high", "xhigh", "max"}, Alias: true},
			{ID: "claude-opus-4-6", Efforts: []string{"low", "medium", "high", "max"}},
			{ID: "claude-haiku-4-5"},
		},
		Warning: "CLAUDE_CODE_EFFORT_LEVEL in settings.json takes precedence over the agents' effort",
	}}
}

func typeText(m tea.Model, s string) tea.Model {
	for _, r := range s {
		m, _ = m.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
	return m
}

// pick opens the model picker on the selected agent and chooses a model, "" for the session model.
func pick(t *testing.T, m tea.Model, model string) tea.Model {
	t.Helper()
	m, _ = m.Update(key("enter"))
	mm := m.(Model)
	mm.pinnedOpen = true
	i := slices.Index(mm.options(), option{kind: modelOption, model: model})
	if i < 0 {
		t.Fatalf("no option for %q in %v", model, mm.options())
	}
	mm.sel = i
	out, _ := mm.Update(key("enter"))
	return out
}

// models opens the Models table with the cursor on the named agent.
func models(t *testing.T, f *fakeOps, agent string) tea.Model {
	t.Helper()
	m, _ := choose(t, New(f), "Models")
	for m.(Model).models.Agents[m.(Model).agent].Name != agent {
		m, _ = m.Update(key("down"))
	}
	return m
}

func TestTheModelsTableShowsEachAgentsModelKindAndEffort(t *testing.T) {
	m, _ := New(modelsFake()).Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m, _ = choose(t, m, "Models")
	view := plain(m)
	for _, want := range []string{
		"Agent           Model", "Effort",
		"▸ bushi-writer    session model  default", "Bounded implementation worker.",
		"bushi-explorer  session model  default", "‹ low ›",
		"bushi-verifier  opus  tracks latest", "‹ high ›",
		"warning: CLAUDE_CODE_EFFORT_LEVEL",
		"↑/↓ agent • enter model • ←/→ effort • r reset • R reset all • s save • esc back",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("table lacks %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "Read-only explorer.") || strings.Contains(view, "staged") {
		t.Errorf("table shows an unselected role or a staged count:\n%s", view)
	}
}

func TestArrowsCycleTheSelectedAgentsEffort(t *testing.T) {
	m := models(t, modelsFake(), "bushi-verifier")
	m, _ = press(t, m, "right")
	view := plain(m)
	if !strings.Contains(view, "‹ xhigh ›") || !strings.Contains(view, "● was opus · high") || !strings.Contains(view, "1 change staged") {
		t.Errorf("right did not stage the next effort:\n%s", view)
	}
	m, _ = press(t, m, "right", "right")
	if !strings.Contains(plain(m), "‹ low ›") {
		t.Errorf("effort does not wrap past max:\n%s", plain(m))
	}
	m, _ = press(t, m, "left", "left", "h", "l", "left")
	if v := plain(m); strings.Contains(v, "was opus") || strings.Contains(v, "staged") {
		t.Errorf("returning to the saved effort still counts as a change:\n%s", v)
	}
	m = models(t, modelsFake(), "bushi-writer")
	if m, _ = press(t, m, "right"); !strings.Contains(plain(m), "‹ high ›") {
		t.Errorf("an agent with no effort does not start at high:\n%s", plain(m))
	}
}

func TestAModelKeepsItsEffortWithinWhatItSupports(t *testing.T) {
	m := pick(t, models(t, modelsFake(), "bushi-verifier"), "claude-haiku-4-5")
	view := plain(m)
	if !strings.Contains(view, "claude-haiku-4-5  pinned") || !strings.Contains(view, "n/a") {
		t.Errorf("a model without effort:\n%s", view)
	}
	if m, _ = press(t, m, "right"); !strings.Contains(plain(m), "claude-haiku-4-5 has no effort setting") {
		t.Errorf("right on a model without effort says nothing:\n%s", plain(m))
	}
	m = models(t, modelsFake(), "bushi-verifier")
	m, _ = press(t, m, "right")
	if m = pick(t, m, "claude-opus-4-6"); m.(Model).current(2) != (config.AgentOverride{Model: "claude-opus-4-6", Effort: "high"}) {
		t.Errorf("xhigh on a model without it: %+v, want high", m.(Model).current(2))
	}
	if m = pick(t, models(t, modelsFake(), "bushi-writer"), "opus"); m.(Model).current(0) != (config.AgentOverride{Model: "opus", Effort: "high"}) {
		t.Errorf("a model chosen with no effort: %+v, want high", m.(Model).current(0))
	}
	if m = pick(t, models(t, modelsFake(), "bushi-verifier"), ""); m.(Model).current(2) != (config.AgentOverride{Effort: "high"}) {
		t.Errorf("session model: %+v, want the session model keeping high", m.(Model).current(2))
	}
}

func TestATypedModelIDIsStaged(t *testing.T) {
	m, _ := press(t, models(t, modelsFake(), "bushi-writer"), "enter", "up", "enter")
	m = typeText(m, "claude-x-9é")
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	m = typeText(m, "8")
	m, _ = m.Update(key("enter"))
	if got := m.(Model).current(0); got != (config.AgentOverride{Model: "claude-x-8", Effort: "high"}) || m.(Model).screen != agentsScreen {
		t.Errorf("typed ID staged as %+v on screen %v", got, m.(Model).screen)
	}
}

func TestResetStagesTheSessionModelForOneOrEveryAgent(t *testing.T) {
	m, _ := press(t, models(t, modelsFake(), "bushi-verifier"), "r")
	if v := plain(m); !strings.Contains(v, "● was opus · high") || !strings.Contains(v, "1 change staged") {
		t.Errorf("r did not stage a reset:\n%s", v)
	}
	m, _ = press(t, m, "R")
	if got := m.(Model).changes(); len(got) != 2 || got[0] != (install.AgentChange{Name: "bushi-explorer"}) || got[1] != (install.AgentChange{Name: "bushi-verifier"}) {
		t.Errorf("R staged %+v, want resets of explorer and verifier", got)
	}
}

func TestEscLeavesThePickerThenTheTable(t *testing.T) {
	m, _ := press(t, models(t, modelsFake(), "bushi-writer"), "enter")
	for _, want := range []screen{agentsScreen, menuScreen} {
		if m, _ = m.Update(key("esc")); m.(Model).screen != want {
			t.Fatalf("esc: screen %v, want %v", m.(Model).screen, want)
		}
	}
}

func TestTheTableFitsSixtyColumns(t *testing.T) {
	m, _ := New(modelsFake()).Update(tea.WindowSizeMsg{Width: 60, Height: 24})
	m, _ = choose(t, m, "Models")
	m, _ = press(t, m, "down", "down", "right")
	for _, l := range strings.Split(plain(m), "\n") {
		if lipgloss.Width(l) > 60 {
			t.Errorf("a %d-column line: %q", lipgloss.Width(l), l)
		}
	}
	if !strings.Contains(plain(m), "esc back") {
		t.Errorf("the footer lost a key:\n%s", plain(m))
	}
}

func TestRechoosingTheSessionModelOnADefaultAgentStagesNothing(t *testing.T) {
	m, _ := press(t, models(t, modelsFake(), "bushi-writer"), "enter", "enter")
	if got := m.(Model).changes(); len(got) != 0 {
		t.Errorf("re-choosing the session model on a default agent staged %+v", got)
	}
}

func TestRechoosingTheSessionModelKeepsItsEffort(t *testing.T) {
	m, _ := press(t, models(t, modelsFake(), "bushi-explorer"), "enter", "enter")
	if got := m.(Model).changes(); len(got) != 0 {
		t.Errorf("re-choosing the current session model staged %+v", got)
	}
}

func TestTheModelsScreensFitFortyColumns(t *testing.T) {
	screens := map[string][]string{
		"table":        {"right", "down", "right", "down", "right"},
		"leave prompt": {"right", "down", "right", "down", "right", "esc"},
		"picker":       {"enter"},
		"open picker":  {"enter", "down", "down", "right"},
	}
	for name, keys := range screens {
		m, _ := New(modelsFake()).Update(tea.WindowSizeMsg{Width: 46, Height: 30})
		m, _ = choose(t, m, "Models")
		m, _ = press(t, m, keys...)
		for _, l := range strings.Split(plain(m), "\n") {
			if lipgloss.Width(l) > 46 {
				t.Errorf("%s: a %d-column line: %q", name, lipgloss.Width(l), l)
			}
		}
		if name == "table" {
			// Below 60 columns the table is compact: short names marked when changed, no notes.
			v := plain(m)
			fitsTheTerminal(t, name, v, 46, 30)
			for _, want := range []string{"  writer ●", "  explorer ●", "▸ verifier ●", "‹ xhigh ›", "3 staged"} {
				if !strings.Contains(v, want) {
					t.Errorf("%s lacks %q:\n%s", name, want, v)
				}
			}
			for _, gone := range []string{"bushi-", "tracks latest", "default", "Independent verifier.", "● was", "changes staged"} {
				if strings.Contains(v, gone) {
					t.Errorf("%s shows %q:\n%s", name, gone, v)
				}
			}
		}
	}
	m, _ := New(modelsFake()).Update(tea.WindowSizeMsg{Width: 46, Height: 30})
	m, _ = choose(t, m, "Models")
	m, cmd := press(t, m, "right", "down", "right", "down", "right", "s")
	for _, l := range strings.Split(plain(settle(t, m, cmd)), "\n") {
		if lipgloss.Width(l) > 46 {
			t.Errorf("save confirmation: a %d-column line: %q", lipgloss.Width(l), l)
		}
	}
}
