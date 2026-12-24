package tui

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/pavp/bushi/internal/ops"
)

// confirmInstall chooses Install, lets its plan finish and answers y, returning the real run.
func confirmInstall(t *testing.T, m tea.Model) (tea.Model, tea.Cmd) {
	t.Helper()
	m, cmd := choose(t, m, "Install")
	m = settle(t, m, cmd)
	if m.(Model).screen != confirmScreen {
		t.Fatalf("Install shows no plan to confirm:\n%s", plain(m))
	}
	return m.Update(key("y"))
}

func TestInstallShowsTheDryRunPlanThenInstalls(t *testing.T) {
	f := &fakeOps{status: ops.Status{ConfigDir: "/c"}}
	m, cmd := choose(t, New(f), "Install")
	m = settle(t, m, cmd)
	if len(f.installs) != 1 || !f.installs[0].DryRun {
		t.Fatalf("first calls %+v, want one dry run", f.installs)
	}
	m = showLog(m)
	view := plain(m)
	for _, w := range []string{"Install  Claude Code · /c", "would write agents/bushi-writer.md", "Proceed with this install? [y/N]", "y proceed • l summary • any other key cancels"} {
		if !strings.Contains(view, w) {
			t.Errorf("plan lacks %q:\n%s", w, view)
		}
	}
	m, cmd = m.Update(key("y"))
	m = settle(t, m, cmd)
	if len(f.installs) != 2 || f.installs[1].DryRun {
		t.Fatalf("calls %+v, want the real install after the plan", f.installs)
	}
	if !strings.Contains(plain(m), "Install finished in") {
		t.Errorf("result lacks Install finished:\n%s", plain(m))
	}
}

func TestTheInstallConfirmScreenReadsAsBefore(t *testing.T) {
	m, _ := New(&fakeOps{status: ops.Status{ConfigDir: "/c"}}).Update(tea.WindowSizeMsg{Width: 80, Height: 20})
	m, cmd := choose(t, m, "Install")
	want := "\n   Install  Claude Code · /c                                                 \n   \n   Proceed with this install? [y/N]\n   ╭────────────────────────────────────────────────────────────────────────╮\n   │ would write agents/bushi-writer.md                                     │\n   ╰────────────────────────────────────────────────────────────────────────╯\n   \n   ──────────────────────────────────────────────────────────────────────────\n   y proceed • l summary • any other key cancels"
	if got := plain(showLog(settle(t, m, cmd))); got != want {
		t.Errorf("the Install confirm screen changed:\n%q\nwant\n%q", got, want)
	}
}

func TestInstallDeclinedChangesNothing(t *testing.T) {
	for _, answer := range []string{"n", "esc", "enter"} {
		f := &fakeOps{}
		m, cmd := choose(t, New(f), "Install")
		m, _ = press(t, settle(t, m, cmd), answer)
		if len(f.installs) != 1 || m.(Model).screen != menuScreen {
			t.Errorf("%s: %d calls, screen %v, want only the dry run and the menu", answer, len(f.installs), m.(Model).screen)
		}
	}
}

func TestAFailedInstallPlanAsksNothing(t *testing.T) {
	f := &fakeOps{planErr: errors.New("manifest is corrupt")}
	m, cmd := choose(t, New(f), "Install")
	view := plain(settle(t, m, cmd))
	if strings.Contains(view, "Proceed") || !strings.Contains(view, "Install failed: manifest is corrupt") || len(f.installs) != 1 {
		t.Errorf("failed plan, %d calls:\n%s", len(f.installs), view)
	}
}

func TestTheInstallPlanFitsSixtyByTwenty(t *testing.T) {
	m, _ := New(&fakeOps{status: ops.Status{ConfigDir: "/c"}}).Update(tea.WindowSizeMsg{Width: 60, Height: 20})
	m, cmd := choose(t, m, "Install")
	v := plain(settle(t, m, cmd))
	if lines := strings.Count(v, "\n") + 1; lines > 20 {
		t.Errorf("%d lines:\n%s", lines, v)
	}
	for _, l := range strings.Split(v, "\n") {
		if lipgloss.Width(l) > 60 {
			t.Errorf("a %d-column line: %q", lipgloss.Width(l), l)
		}
	}
}
