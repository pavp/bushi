package tui

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestUninstallShowsTheDryRunPlanThenRunsWithTheSameChoice(t *testing.T) {
	f := &fakeOps{}
	m, _ := choose(t, New(f), "Uninstall")
	if !strings.Contains(m.View().Content, "[ ] also remove engram") {
		t.Fatalf("options lack the unchecked engram box:\n%s", m.View().Content)
	}
	m, _ = press(t, m, "space")
	if !strings.Contains(m.View().Content, "[x] also remove engram") {
		t.Fatalf("space did not check the box:\n%s", m.View().Content)
	}
	m, cmd := m.Update(key("enter"))
	m = settle(t, m, cmd)
	if len(f.uninstalls) != 1 || !f.uninstalls[0].DryRun || !f.uninstalls[0].RemoveEngram {
		t.Fatalf("first call %+v, want one dry run with RemoveEngram", f.uninstalls)
	}
	view := m.View().Content
	if !strings.Contains(view, "would remove agents") || !strings.Contains(view, "Proceed with this uninstall? [y/N]") {
		t.Fatalf("confirm screen lacks the plan or the question:\n%s", view)
	}
	m, cmd = m.Update(key("y"))
	m = settle(t, m, cmd)
	if len(f.uninstalls) != 2 || f.uninstalls[1].DryRun || !f.uninstalls[1].RemoveEngram {
		t.Fatalf("second call %+v, want a real run with RemoveEngram", f.uninstalls)
	}
	if !strings.Contains(m.View().Content, "uninstall finished") {
		t.Errorf("result lacks uninstall finished:\n%s", m.View().Content)
	}
}

func TestUninstallDeclinedChangesNothingAndTheBoxIsOneShot(t *testing.T) {
	for _, answer := range []string{"n", "esc", "enter"} {
		f := &fakeOps{}
		m, _ := choose(t, New(f), "Uninstall")
		m, _ = press(t, m, "space")
		m, cmd := m.Update(key("enter"))
		m = settle(t, m, cmd)
		m, _ = press(t, m, answer)
		if len(f.uninstalls) != 1 || m.(Model).screen != menuScreen {
			t.Fatalf("%s: %d calls, screen %v, want only the dry run and the menu", answer, len(f.uninstalls), m.(Model).screen)
		}
		m, _ = choose(t, m, "Uninstall")
		if !strings.Contains(m.View().Content, "[ ] also remove engram") {
			t.Errorf("%s: the engram box was kept:\n%s", answer, m.View().Content)
		}
	}
}

func TestUninstallConfirmAcceptsAnUppercaseY(t *testing.T) {
	f := &fakeOps{}
	m, _ := choose(t, New(f), "Uninstall")
	m, cmd := m.Update(key("enter"))
	m = settle(t, m, cmd)
	m, cmd = m.Update(tea.KeyPressMsg{Code: 'y', ShiftedCode: 'Y', Mod: tea.ModShift, Text: "Y"})
	settle(t, m, cmd)
	if len(f.uninstalls) != 2 || f.uninstalls[1].DryRun {
		t.Errorf("Y: calls %+v, want the real run after the plan", f.uninstalls)
	}
}

func TestUninstallOptionsGoBackWithEsc(t *testing.T) {
	m, _ := choose(t, New(&fakeOps{}), "Uninstall")
	if m, _ = press(t, m, "esc"); m.(Model).screen != menuScreen {
		t.Errorf("esc on the options: screen %v, want the menu", m.(Model).screen)
	}
}

func TestAFailedUninstallPlanAsksNothing(t *testing.T) {
	f := &fakeOps{planErr: errors.New("manifest is corrupt")}
	m, _ := choose(t, New(f), "Uninstall")
	m, cmd := m.Update(key("enter"))
	view := settle(t, m, cmd).View().Content
	if strings.Contains(view, "Proceed") || !strings.Contains(view, "uninstall failed: manifest is corrupt") {
		t.Errorf("failed plan:\n%s", view)
	}
}
