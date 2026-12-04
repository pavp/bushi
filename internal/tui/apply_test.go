package tui

import (
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/pavp/bushi/internal/config"
	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/install"
)

// stagedTwo stages opus for the writer and a reset of the verifier.
func stagedTwo(t *testing.T, f *fakeOps) tea.Model {
	t.Helper()
	m := pick(t, models(t, f, "bushi-writer"), "opus")
	m, _ = press(t, m, "down", "down", "r")
	return m
}

func TestReviewShowsEachChangeOldToNewAndChecksTheCatalog(t *testing.T) {
	f := modelsFake()
	f.status.ConfigDir = "/c"
	wide, _ := stagedTwo(t, f).Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m, cmd := wide.Update(key("a"))
	view := plain(m)
	for _, want := range []string{
		"Review changes", "2 staged",
		"bushi-writer    session model  →  opus · high",
		"bushi-verifier  opus · high  →  session model",
		"✓ Every override is valid for the catalog",
		"One install run rewrites the agent files in /c/agents and saves /c/bushi/config.json.",
		"enter dry run • esc back to the table",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("review lacks %q:\n%s", want, view)
		}
	}
	if cmd != nil || len(f.installs) != 0 {
		t.Errorf("the review ran install %d times", len(f.installs))
	}
	if m, _ = m.Update(key("esc")); m.(Model).screen != agentsScreen || len(m.(Model).changes()) != 2 {
		t.Errorf("esc from the review: screen %v, %d staged", m.(Model).screen, len(m.(Model).changes()))
	}
	m = pick(t, models(t, modelsFake(), "bushi-writer"), "claude-haiku-4-5")
	m, _ = press(t, m, "right")
	mm := m.(Model)
	mm.staged["bushi-writer"] = config.AgentOverride{Model: "claude-haiku-4-5", Effort: "low"}
	m, _ = mm.Update(key("a"))
	if v := plain(m); !strings.Contains(v, "● bushi-writer: model \"claude-haiku-4-5\" does not support effort") || strings.Contains(v, "Every override is valid") {
		t.Errorf("review does not show the catalog warning:\n%s", v)
	}
}

func TestApplyRunsOneDryRunThenOneInstallWithEveryStagedChange(t *testing.T) {
	f := modelsFake()
	m, _ := stagedTwo(t, f).Update(key("a"))
	m, cmd := m.Update(key("enter"))
	m = settle(t, m, cmd)
	want := []install.AgentChange{
		{Name: "bushi-writer", Override: config.AgentOverride{Model: "opus", Effort: "high"}},
		{Name: "bushi-verifier"},
	}
	if len(f.installs) != 1 || !f.installs[0].DryRun || !slices.Equal(f.installs[0].Agents, want) {
		t.Fatalf("first call %+v, want a dry run with %+v", f.installs, want)
	}
	view := plain(m)
	if !strings.Contains(view, "would write agents/bushi-writer.md") || !strings.Contains(view, "Apply these changes? [y/N]") || !strings.Contains(view, "y apply • any other key cancels") {
		t.Fatalf("confirm lacks the plan, the question or its keys:\n%s", view)
	}
	m, cmd = m.Update(key("y"))
	m = settle(t, m, cmd)
	if len(f.installs) != 2 || f.installs[1].DryRun || !slices.Equal(f.installs[1].Agents, want) {
		t.Fatalf("second call %+v, want a real run with the same changes", f.installs[1:])
	}
	view = plain(m)
	for _, s := range []string{"✓ Models updated in 0 s", "Restart open Claude Code sessions so they load the new agent models.", "enter back to Models • esc home"} {
		if !strings.Contains(view, s) {
			t.Errorf("result lacks %q:\n%s", s, view)
		}
	}
	if m, _ = m.Update(key("enter")); m.(Model).screen != agentsScreen || len(m.(Model).staged) != 0 {
		t.Errorf("enter after applying: screen %v, staged %v; want a fresh table", m.(Model).screen, m.(Model).staged)
	}
}

func TestApplyWithNothingStagedRunsNothing(t *testing.T) {
	f := modelsFake()
	m, cmd := models(t, f, "bushi-writer").Update(key("a"))
	if cmd != nil || len(f.installs) != 0 || !strings.Contains(plain(m), "nothing to apply yet") {
		t.Errorf("a with nothing staged: %d calls:\n%s", len(f.installs), plain(m))
	}
}

func TestDecliningKeepsTheChangesAndAFailedPlanAppliesNothing(t *testing.T) {
	f := modelsFake()
	m, _ := stagedTwo(t, f).Update(key("a"))
	m, cmd := m.Update(key("enter"))
	m, _ = press(t, settle(t, m, cmd), "n")
	if len(f.installs) != 1 || m.(Model).screen != agentsScreen || len(m.(Model).changes()) != 2 {
		t.Errorf("declined: %d calls, screen %v, %d staged; want only the dry run and the table with both changes", len(f.installs), m.(Model).screen, len(m.(Model).changes()))
	}
	f = modelsFake()
	f.planErr = errors.New(`bushi-writer: model "opus" needs an effort`)
	m, _ = stagedTwo(t, f).Update(key("a"))
	m, cmd = m.Update(key("enter"))
	view := settle(t, m, cmd).View().Content
	if strings.Contains(view, "Apply these changes") || !strings.Contains(view, "needs an effort") || len(f.installs) != 1 {
		t.Errorf("failed plan asked or ran again:\n%s", view)
	}
}

func TestEscWarnsBeforeDroppingStagedChanges(t *testing.T) {
	m, _ := press(t, stagedTwo(t, modelsFake()), "esc")
	if m.(Model).screen != agentsScreen || !strings.Contains(plain(m), "esc: 2 staged change(s) would be lost; press esc again to leave") {
		t.Fatalf("first esc left or said nothing:\n%s", plain(m))
	}
	if m, _ = press(t, m, "esc"); m.(Model).screen != menuScreen {
		t.Errorf("second esc: screen %v, want the menu", m.(Model).screen)
	}
	m, _ = press(t, stagedTwo(t, modelsFake()), "esc", "down", "esc")
	if m.(Model).screen != agentsScreen {
		t.Errorf("an esc after another key left without a new warning")
	}
}

func TestTheReviewKeepsTheNewValueOnASixtyColumnScreen(t *testing.T) {
	f := modelsFake()
	f.models.Catalog = append(f.models.Catalog, content.Model{ID: "claude-sonnet-5-5", Efforts: content.EffortLevels})
	m, _ := models(t, f, "bushi-writer").Update(tea.WindowSizeMsg{Width: 60, Height: 20})
	m = pick(t, m, "claude-sonnet-5-5")
	m, _ = press(t, m, "down", "right", "down", "r", "a")
	view := plain(m)
	for _, want := range []string{"claude-sonnet-5-5 · high", "session model · medium", "→  session model"} {
		if !strings.Contains(view, want) {
			t.Errorf("review lacks %q:\n%s", want, view)
		}
	}
	for _, l := range strings.Split(view, "\n") {
		if lipgloss.Width(l) > 60 {
			t.Errorf("a %d-column line: %q", lipgloss.Width(l), l)
		}
	}
}
