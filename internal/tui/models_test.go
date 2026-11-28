package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/pavp/bushi/internal/config"
	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/ops"
)

func modelsFake() *fakeOps {
	return &fakeOps{models: ops.Models{
		Agents: []ops.Agent{
			{Name: "bushi-writer"},
			{Name: "bushi-verifier", Override: config.AgentOverride{Model: "opus", Effort: "high"}},
		},
		Catalog: []content.Model{
			{ID: "opus", Efforts: []string{"low", "high", "max"}},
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

func pick(t *testing.T, m tea.Model, label string) tea.Model {
	t.Helper()
	mm := m.(Model)
	for i, c := range mm.choices() {
		if c == label {
			mm.sel = i
			out, _ := mm.Update(key("enter"))
			return out
		}
	}
	t.Fatalf("no choice %q in %v", label, mm.choices())
	return nil
}

func TestModelsListsTheAgentsTheirOverrideAndTheWarning(t *testing.T) {
	m, _ := choose(t, New(modelsFake()), "Models")
	view := m.View().Content
	for _, w := range []string{"bushi-writer", "inherits the session model and effort", "bushi-verifier", "model opus, effort high", "CLAUDE_CODE_EFFORT_LEVEL"} {
		if !strings.Contains(view, w) {
			t.Errorf("models view lacks %q:\n%s", w, view)
		}
	}
}

func TestChoosingAModelAndEffortBuildsTheOverride(t *testing.T) {
	tests := []struct {
		name  string
		steps func(t *testing.T, m tea.Model) tea.Model
		want  string
	}{
		{"catalog model with effort", func(t *testing.T, m tea.Model) tea.Model {
			return pick(t, pick(t, m, "opus"), "high")
		}, "bushi-writer: model opus, effort high"},
		{"catalog model without effort", func(t *testing.T, m tea.Model) tea.Model {
			return pick(t, m, "claude-haiku-4-5")
		}, "bushi-writer: model claude-haiku-4-5, no effort setting"},
		{"free model ID offers every level", func(t *testing.T, m tea.Model) tea.Model {
			m = pick(t, m, "other model ID")
			m = typeText(m, "claude-x-9")
			m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
			m = typeText(m, "8")
			m, _ = m.Update(key("enter"))
			if got := strings.Join(m.(Model).choices(), ","); got != "low,medium,high,xhigh,max,no effort" {
				t.Errorf("efforts for a free ID: %s", got)
			}
			return pick(t, m, "no effort")
		}, "bushi-writer: model claude-x-8, no effort setting"},
		{"inherit resets", func(t *testing.T, m tea.Model) tea.Model {
			return pick(t, m, "inherit (reset the override)")
		}, "bushi-writer: inherits the session model and effort"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, _ := choose(t, New(modelsFake()), "Models")
			m = pick(t, m, "bushi-writer")
			m = tt.steps(t, m)
			if m.(Model).screen != reviewScreen || !strings.Contains(m.View().Content, tt.want) {
				t.Errorf("screen %v, view lacks %q:\n%s", m.(Model).screen, tt.want, m.View().Content)
			}
		})
	}
}

func TestBackspaceRemovesAWholeCharacterAndDownOnTheReviewKeepsTheCursor(t *testing.T) {
	m, _ := choose(t, New(modelsFake()), "Models")
	m = pick(t, pick(t, m, "bushi-writer"), "other model ID")
	m = typeText(m, "modé")
	m, _ = m.Update(tea.KeyPressMsg{Code: tea.KeyBackspace})
	if got := m.(Model).typed; got != "mod" {
		t.Errorf("after backspace: %q, want mod", got)
	}
	m, _ = choose(t, New(modelsFake()), "Models")
	m = pick(t, pick(t, m, "bushi-writer"), "claude-haiku-4-5")
	if m, _ = press(t, m, "down"); m.(Model).sel != 0 {
		t.Errorf("down on the review: sel %d, want 0", m.(Model).sel)
	}
}

func TestEscGoesBackOneModelsScreen(t *testing.T) {
	m, _ := choose(t, New(modelsFake()), "Models")
	m = pick(t, pick(t, m, "bushi-writer"), "opus")
	for _, want := range []screen{modelScreen, agentsScreen, menuScreen} {
		m, _ = m.Update(key("esc"))
		if m.(Model).screen != want {
			t.Fatalf("esc: screen %v, want %v", m.(Model).screen, want)
		}
	}
}
