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

func reviewOpus(t *testing.T, f *fakeOps) tea.Model {
	t.Helper()
	m, _ := choose(t, New(f), "Models")
	return pick(t, pick(t, pick(t, m, "bushi-writer"), "opus"), "high")
}

func TestApplyingAModelShowsThePlanThenRunsInstallWithTheChange(t *testing.T) {
	f := modelsFake()
	m, cmd := reviewOpus(t, f).Update(key("enter"))
	m = settle(t, m, cmd)
	want := install.AgentChange{Name: "bushi-writer", Override: config.AgentOverride{Model: "opus", Effort: "high"}}
	if len(f.installs) != 1 || !f.installs[0].DryRun || !slices.Equal(f.installs[0].Agents, []install.AgentChange{want}) {
		t.Fatalf("first call %+v, want a dry run with %+v", f.installs, want)
	}
	view := plain(m)
	if !strings.Contains(view, "would write agents/bushi-writer.md") || !strings.Contains(view, "Apply this change? [y/N]") {
		t.Fatalf("confirm lacks the plan or the question:\n%s", view)
	}
	m, cmd = m.Update(key("y"))
	m = settle(t, m, cmd)
	if len(f.installs) != 2 || f.installs[1].DryRun || !slices.Equal(f.installs[1].Agents, []install.AgentChange{want}) {
		t.Fatalf("second call %+v, want a real run with the same change", f.installs[1:])
	}
	if !strings.Contains(plain(m), "bushi-writer: model opus, effort high") {
		t.Errorf("result lacks the applied override:\n%s", plain(m))
	}
}

func TestInheritResetsTheOverride(t *testing.T) {
	f := modelsFake()
	m, _ := choose(t, New(f), "Models")
	m = pick(t, pick(t, m, "bushi-verifier"), "inherit (reset the override)")
	m, cmd := m.Update(key("enter"))
	m = settle(t, m, cmd)
	m, cmd = m.Update(key("y"))
	settle(t, m, cmd)
	if len(f.installs) != 2 || !slices.Equal(f.installs[1].Agents, []install.AgentChange{{Name: "bushi-verifier"}}) {
		t.Errorf("calls %+v, want a reset of bushi-verifier", f.installs)
	}
}

func TestDecliningOrAFailedPlanAppliesNothing(t *testing.T) {
	f := modelsFake()
	m, cmd := reviewOpus(t, f).Update(key("enter"))
	m, _ = press(t, settle(t, m, cmd), "n")
	if len(f.installs) != 1 || m.(Model).screen != menuScreen {
		t.Errorf("declined: %d calls, screen %v; want only the dry run and the menu", len(f.installs), m.(Model).screen)
	}
	f = modelsFake()
	f.planErr = errors.New(`bushi-writer: model "opus" needs an effort`)
	m, cmd = reviewOpus(t, f).Update(key("enter"))
	view := settle(t, m, cmd).View().Content
	if strings.Contains(view, "Apply this change") || !strings.Contains(view, "needs an effort") || len(f.installs) != 1 {
		t.Errorf("failed plan asked or ran again:\n%s", view)
	}
}
