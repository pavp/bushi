package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/pavp/bushi/internal/config"
	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/install"
	"github.com/pavp/bushi/internal/ops"
)

// selected is the picker's highlighted line.
func selected(view string) string {
	for _, l := range strings.Split(view, "\n") {
		if strings.HasPrefix(strings.TrimLeft(l, " "), "▸ ") {
			return l
		}
	}
	return ""
}

func picker(t *testing.T, agent string) tea.Model {
	t.Helper()
	m, _ := models(t, modelsFake(), agent).Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	m, _ = m.Update(key("enter"))
	return m
}

func TestThePickerListsTheSessionModelAliasesFoldedPinnedAndOther(t *testing.T) {
	view := plain(picker(t, "bushi-writer"))
	for _, want := range []string{
		"Model for bushi-writer  now: session model",
		"▸ ● Session model", "what you run Claude Code with (default)",
		"Aliases · follow the newest release", "  ○ opus",
		"▸ Pinned versions (2) · never move",
		"Other model ID…", "checked against the catalog as you type",
		"↑/↓ move • enter choose • →/← open/close pinned • esc back",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("picker lacks %q:\n%s", want, view)
		}
	}
	if strings.Contains(view, "claude-opus-4-6") {
		t.Errorf("pinned versions are not folded:\n%s", view)
	}
}

func TestArrowsOpenAndFoldThePinnedVersions(t *testing.T) {
	m, _ := press(t, picker(t, "bushi-writer"), "down", "down", "right")
	view := plain(m)
	for _, want := range []string{"▾ Pinned versions (2) · never move", "○ claude-opus-4-6", "no xhigh", "○ claude-haiku-4-5", "no effort setting"} {
		if !strings.Contains(view, want) {
			t.Errorf("open pinned list lacks %q:\n%s", want, view)
		}
	}
	m, _ = press(t, m, "down", "left")
	if v := plain(m); strings.Contains(v, "claude-opus-4-6") || !strings.Contains(selected(v), "▸ Pinned versions") {
		t.Errorf("left does not fold the list onto its toggle:\n%s", v)
	}
	if m, _ = press(t, m, "enter"); !strings.Contains(plain(m), "claude-opus-4-6") {
		t.Errorf("enter on the toggle does not open it:\n%s", plain(m))
	}
	if m, _ = press(t, m, "up", "up", "up"); !strings.Contains(selected(plain(m)), "Other model ID…") {
		t.Errorf("up from the first row does not wrap to the last:\n%s", plain(m))
	}
}

func TestThePickerPreselectsTheCurrentModel(t *testing.T) {
	if v := plain(picker(t, "bushi-verifier")); !strings.Contains(v, "now: opus · high") || !strings.Contains(selected(v), "● opus") {
		t.Errorf("opus is not marked and selected:\n%s", v)
	}
	m := pick(t, models(t, modelsFake(), "bushi-verifier"), "claude-opus-4-6")
	m, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	if m, _ = press(t, m, "enter"); !strings.Contains(selected(plain(m)), "● claude-opus-4-6") {
		t.Errorf("a pinned current model is not shown selected:\n%s", plain(m))
	}
}

func TestTypingAModelIDChecksTheCatalogAsYouType(t *testing.T) {
	m, _ := press(t, picker(t, "bushi-writer"), "up", "enter")
	m = typeText(m, "claude-opus-4-6")
	if v := plain(m); !strings.Contains(v, "Model ID for bushi-writer") || !strings.Contains(v, "✓ claude-opus-4-6 is in the catalog") || !strings.Contains(v, "enter choose • esc back") {
		t.Errorf("a catalog ID:\n%s", v)
	}
	if m = typeText(m, "x"); !strings.Contains(plain(m), "● claude-opus-4-6x is not in the catalog; it is written as given and its effort is not checked") {
		t.Errorf("an unknown ID:\n%s", plain(m))
	}
}

func TestALongPinnedListScrollsToTheSelection(t *testing.T) {
	f := modelsFake()
	for i := range 15 {
		f.models.Catalog = append(f.models.Catalog, content.Model{ID: fmt.Sprintf("claude-test-%02d", i), Efforts: content.EffortLevels})
	}
	f.models.Agents[0].Override = config.AgentOverride{Model: "claude-test-14", Effort: "high"}
	m, _ := models(t, f, "bushi-writer").Update(tea.WindowSizeMsg{Width: 60, Height: 15})
	m, _ = m.Update(key("enter"))
	view := plain(m)
	if lines := strings.Count(view, "\n") + 1; lines > 15 || !strings.Contains(selected(view), "● claude-test-14") || !strings.Contains(view, "esc back") {
		t.Errorf("%d lines; the selection or the footer is off screen:\n%s", lines, view)
	}
	for _, l := range strings.Split(view, "\n") {
		if lipgloss.Width(l) > 60 {
			t.Errorf("a %d-column line: %q", lipgloss.Width(l), l)
		}
	}
}

func TestTheGeneralPurposeRowOffersTheSessionModelAndAliasesOnly(t *testing.T) {
	f := modelsFake()
	f.models.Agents = append(f.models.Agents, ops.Agent{Name: "general-purpose", Role: "Claude Code's built-in agent."})
	m, _ := models(t, f, "general-purpose").Update(tea.WindowSizeMsg{Width: 100, Height: 40})
	if view := plain(m); !strings.Contains(view, "▸ general-purpose") || !strings.Contains(view, "Claude Code's built-in agent.") {
		t.Errorf("table lacks the selected general-purpose row:\n%s", view)
	}
	m, _ = m.Update(key("enter"))
	view := plain(m)
	if !strings.Contains(view, "● Session model") || !strings.Contains(view, "○ opus") {
		t.Errorf("picker lacks the session model or the alias:\n%s", view)
	}
	for _, absent := range []string{"Pinned versions", "Other model ID", "open/close pinned"} {
		if strings.Contains(view, absent) {
			t.Errorf("picker offers %q, which a general-purpose launch cannot take:\n%s", absent, view)
		}
	}
	m = pick(t, m.(Model).backToModels(), "opus")
	if got := m.(Model).changes(); len(got) != 1 || got[0] != (install.AgentChange{Name: "general-purpose", Override: config.AgentOverride{Model: "opus", Effort: "high"}}) {
		t.Errorf("staged changes = %+v, want general-purpose on opus, effort high", got)
	}
}
