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

var twoChanges = []install.AgentChange{
	{Name: "bushi-writer", Override: config.AgentOverride{Model: "opus", Effort: "high"}},
	{Name: "bushi-verifier"},
}

func TestSaveRunsOneDryRunThenOneInstallWithEveryStagedChange(t *testing.T) {
	f := modelsFake()
	m, cmd := stagedTwo(t, f).Update(key("s"))
	m = settle(t, m, cmd)
	if len(f.installs) != 1 || !f.installs[0].DryRun || !slices.Equal(f.installs[0].Agents, twoChanges) {
		t.Fatalf("first call %+v, want a dry run with %+v", f.installs, twoChanges)
	}
	view := plain(m)
	if !strings.Contains(view, "would write agents/bushi-writer.md") || !strings.Contains(view, "Save these changes? [y/N]") || !strings.Contains(view, "y save • any other key cancels") {
		t.Fatalf("confirm lacks the plan, the question or its keys:\n%s", view)
	}
	m, cmd = m.Update(key("y"))
	m = settle(t, m, cmd)
	if len(f.installs) != 2 || f.installs[1].DryRun || !slices.Equal(f.installs[1].Agents, twoChanges) {
		t.Fatalf("second call %+v, want a real run with the same changes", f.installs[1:])
	}
	view = plain(m)
	for _, s := range []string{"✓ Models updated in 0 s", "Restart open Claude Code sessions so they load the new agent models.", "enter back to Models • esc home"} {
		if !strings.Contains(view, s) {
			t.Errorf("result lacks %q:\n%s", s, view)
		}
	}
	if m, _ = m.Update(key("enter")); m.(Model).screen != agentsScreen || len(m.(Model).staged) != 0 {
		t.Errorf("enter after saving: screen %v, staged %v; want a fresh table", m.(Model).screen, m.(Model).staged)
	}
}

func TestSaveWithNothingStagedRunsNothing(t *testing.T) {
	f := modelsFake()
	m, cmd := models(t, f, "bushi-writer").Update(key("s"))
	if cmd != nil || len(f.installs) != 0 || !strings.Contains(plain(m), "nothing to save yet") {
		t.Errorf("s with nothing staged: %d calls:\n%s", len(f.installs), plain(m))
	}
}

func TestDecliningKeepsTheChangesAndAFailedPlanSavesNothing(t *testing.T) {
	f := modelsFake()
	m, cmd := stagedTwo(t, f).Update(key("s"))
	m, _ = press(t, settle(t, m, cmd), "n")
	if len(f.installs) != 1 || m.(Model).screen != agentsScreen || len(m.(Model).changes()) != 2 {
		t.Errorf("declined: %d calls, screen %v, %d staged; want only the dry run and the table with both changes", len(f.installs), m.(Model).screen, len(m.(Model).changes()))
	}
	f = modelsFake()
	f.planErr = errors.New(`bushi-writer: model "opus" needs an effort`)
	m, cmd = stagedTwo(t, f).Update(key("s"))
	view := settle(t, m, cmd).View().Content
	if strings.Contains(view, "Save these changes") || !strings.Contains(view, "needs an effort") || len(f.installs) != 1 {
		t.Errorf("failed plan asked or ran again:\n%s", view)
	}
}

func TestLeavingWithStagedChangesAsksToSaveDiscardOrStay(t *testing.T) {
	for _, leave := range []string{"esc", "q"} {
		f := modelsFake()
		f.status.ConfigDir = "/c"
		wide, _ := stagedTwo(t, f).Update(tea.WindowSizeMsg{Width: 120, Height: 40})
		m, cmd := wide.Update(key(leave))
		view := plain(m)
		for _, want := range []string{
			"Save 2 changes before leaving?",
			"bushi-writer    session model  →  opus · high",
			"bushi-verifier  opus · high  →  session model",
			"✓ Every override is valid for the catalog",
			"Saving rewrites the agent files in /c/agents and saves /c/bushi/config.json.",
			"s save • d discard • esc stay",
		} {
			if !strings.Contains(view, want) {
				t.Errorf("%s: the leave prompt lacks %q:\n%s", leave, want, view)
			}
		}
		if cmd != nil || len(f.installs) != 0 {
			t.Errorf("%s: the leave prompt ran install %d times", leave, len(f.installs))
		}
		if stay, _ := m.Update(key("esc")); stay.(Model).screen != agentsScreen || len(stay.(Model).changes()) != 2 {
			t.Errorf("%s then esc: screen %v, %d staged; want the table with both changes", leave, stay.(Model).screen, len(stay.(Model).changes()))
		}
		if gone, _ := m.Update(key("d")); gone.(Model).screen != menuScreen || len(gone.(Model).staged) != 0 || len(f.installs) != 0 {
			t.Errorf("%s then d: screen %v, staged %v, %d installs; want the menu with nothing saved", leave, gone.(Model).screen, gone.(Model).staged, len(f.installs))
		}
	}
	m := pick(t, models(t, modelsFake(), "bushi-writer"), "claude-haiku-4-5")
	m, _ = press(t, m, "right")
	mm := m.(Model)
	mm.staged["bushi-writer"] = config.AgentOverride{Model: "claude-haiku-4-5", Effort: "low"}
	m, _ = mm.Update(key("esc"))
	if v := plain(m); !strings.Contains(v, "● bushi-writer: model \"claude-haiku-4-5\" does not support effort") || strings.Contains(v, "Every override is valid") {
		t.Errorf("the leave prompt does not show the catalog warning:\n%s", v)
	}
}

func TestSavingFromTheLeavePromptEndsOnTheMenu(t *testing.T) {
	f := modelsFake()
	m, _ := press(t, stagedTwo(t, f), "esc")
	m, cmd := m.Update(key("s"))
	m, cmd = settle(t, m, cmd).Update(key("y"))
	m = settle(t, m, cmd)
	if len(f.installs) != 2 || !f.installs[0].DryRun || f.installs[1].DryRun || !slices.Equal(f.installs[1].Agents, twoChanges) {
		t.Fatalf("calls %+v, want a dry run then a real run with both changes", f.installs)
	}
	if v := plain(m); !strings.Contains(v, "enter back to the menu") || strings.Contains(v, "back to Models") {
		t.Errorf("result after saving on the way out does not lead to the menu:\n%s", v)
	}
	if m, _ = m.Update(key("enter")); m.(Model).screen != menuScreen {
		t.Errorf("enter after saving on the way out: screen %v, want the menu", m.(Model).screen)
	}
	m, _ = press(t, stagedTwo(t, modelsFake()), "esc")
	m, cmd = m.Update(key("s"))
	m, _ = press(t, settle(t, m, cmd), "n")
	if m.(Model).screen != agentsScreen || len(m.(Model).changes()) != 2 {
		t.Errorf("declining the save on the way out: screen %v, %d staged; want the table with both changes", m.(Model).screen, len(m.(Model).changes()))
	}
}

func TestLeavingWithNothingStagedLeavesAtOnce(t *testing.T) {
	for _, leave := range []string{"esc", "q"} {
		if m, _ := press(t, models(t, modelsFake(), "bushi-writer"), leave); m.(Model).screen != menuScreen {
			t.Errorf("%s with nothing staged: screen %v, want the menu", leave, m.(Model).screen)
		}
	}
}

func TestTheLeavePromptKeepsTheNewValueOnASixtyColumnScreen(t *testing.T) {
	f := modelsFake()
	f.models.Catalog = append(f.models.Catalog, content.Model{ID: "claude-sonnet-5-5", Efforts: content.EffortLevels})
	m, _ := models(t, f, "bushi-writer").Update(tea.WindowSizeMsg{Width: 60, Height: 20})
	m = pick(t, m, "claude-sonnet-5-5")
	m, _ = press(t, m, "down", "right", "down", "r", "esc")
	view := plain(m)
	for _, want := range []string{"claude-sonnet-5-5 · high", "session model · medium", "→  session model"} {
		if !strings.Contains(view, want) {
			t.Errorf("leave prompt lacks %q:\n%s", want, view)
		}
	}
	for _, l := range strings.Split(view, "\n") {
		if lipgloss.Width(l) > 60 {
			t.Errorf("a %d-column line: %q", lipgloss.Width(l), l)
		}
	}
}
