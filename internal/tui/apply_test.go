package tui

import (
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/pavp/bushi/internal/config"
	"github.com/pavp/bushi/internal/install"
)

// stagedTwo stages opus for the writer and a reset of the verifier.
func stagedTwo(t *testing.T, f *fakeOps) tea.Model {
	t.Helper()
	m := pick(t, models(t, f, "bushi-writer"), "opus")
	m, _ = press(t, m, "down", "down", "r")
	return m
}

func TestApplyRunsOneDryRunThenOneInstallWithEveryStagedChange(t *testing.T) {
	f := modelsFake()
	m, cmd := stagedTwo(t, f).Update(key("a"))
	m = settle(t, m, cmd)
	want := []install.AgentChange{
		{Name: "bushi-writer", Override: config.AgentOverride{Model: "opus", Effort: "high"}},
		{Name: "bushi-verifier"},
	}
	if len(f.installs) != 1 || !f.installs[0].DryRun || !slices.Equal(f.installs[0].Agents, want) {
		t.Fatalf("first call %+v, want a dry run with %+v", f.installs, want)
	}
	view := plain(m)
	if !strings.Contains(view, "would write agents/bushi-writer.md") || !strings.Contains(view, "Apply these changes? [y/N]") {
		t.Fatalf("confirm lacks the plan or the question:\n%s", view)
	}
	m, cmd = m.Update(key("y"))
	m = settle(t, m, cmd)
	if len(f.installs) != 2 || f.installs[1].DryRun || !slices.Equal(f.installs[1].Agents, want) {
		t.Fatalf("second call %+v, want a real run with the same changes", f.installs[1:])
	}
	if !strings.Contains(plain(m), "bushi-writer: model opus, effort high; bushi-verifier: inherits the session model and effort") {
		t.Errorf("result lacks the applied overrides:\n%s", plain(m))
	}
}

func TestApplyWithNothingStagedRunsNothing(t *testing.T) {
	f := modelsFake()
	m, cmd := models(t, f, "bushi-writer").Update(key("a"))
	if cmd != nil || len(f.installs) != 0 || !strings.Contains(plain(m), "nothing to apply yet") {
		t.Errorf("a with nothing staged: %d calls:\n%s", len(f.installs), plain(m))
	}
}

func TestDecliningOrAFailedPlanAppliesNothing(t *testing.T) {
	f := modelsFake()
	m, cmd := stagedTwo(t, f).Update(key("a"))
	m, _ = press(t, settle(t, m, cmd), "n")
	if len(f.installs) != 1 || m.(Model).screen != menuScreen {
		t.Errorf("declined: %d calls, screen %v; want only the dry run and the menu", len(f.installs), m.(Model).screen)
	}
	f = modelsFake()
	f.planErr = errors.New(`bushi-writer: model "opus" needs an effort`)
	m, cmd = stagedTwo(t, f).Update(key("a"))
	view := settle(t, m, cmd).View().Content
	if strings.Contains(view, "Apply these changes") || !strings.Contains(view, "needs an effort") || len(f.installs) != 1 {
		t.Errorf("failed plan asked or ran again:\n%s", view)
	}
}
