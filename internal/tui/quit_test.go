package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestCtrlCQuitsFromEveryScreenButARunningOperation(t *testing.T) {
	typing := func(t *testing.T) tea.Model {
		mm := picker(t, "bushi-writer").(Model)
		mm.sel = len(mm.options()) - 1
		m, _ := mm.Update(key("enter"))
		if m.(Model).screen != typeScreen {
			t.Fatalf("Other model ID does not open the text field:\n%s", plain(m))
		}
		return typeText(m, "claude-x")
	}
	screens := map[string]func(t *testing.T) tea.Model{
		"Models table with staged changes": func(t *testing.T) tea.Model { return stagedTwo(t, modelsFake()) },
		"model picker":                     func(t *testing.T) tea.Model { return picker(t, "bushi-writer") },
		"Other model ID":                   typing,
		"leave prompt": func(t *testing.T) tea.Model {
			m, _ := stagedTwo(t, modelsFake()).Update(key("esc"))
			return m
		},
		"Models save confirmation": func(t *testing.T) tea.Model {
			m, cmd := stagedTwo(t, modelsFake()).Update(key("s"))
			return settle(t, m, cmd)
		},
		"Install confirmation": func(t *testing.T) tea.Model {
			m, cmd := choose(t, New(&fakeOps{}), "Install")
			return settle(t, m, cmd)
		},
		"Install result": func(t *testing.T) tea.Model {
			m, cmd := confirmInstall(t, New(&fakeOps{}))
			return settle(t, m, cmd)
		},
		"Uninstall": func(t *testing.T) tea.Model {
			m, _ := choose(t, New(&fakeOps{}), "Uninstall")
			return m
		},
		"Uninstall confirmation": func(t *testing.T) tea.Model {
			m, _ := choose(t, New(&fakeOps{}), "Uninstall")
			m, cmd := m.Update(key("enter"))
			return settle(t, m, cmd)
		},
		"Upgrade": func(t *testing.T) tea.Model { return openUpgrade(t, &fakeOps{}, false, 0, 0) },
		"Doctor":  func(t *testing.T) tea.Model { return openDoctor(t, doctorFake(), 100, 40) },
	}
	for name, open := range screens {
		t.Run(name, func(t *testing.T) {
			m := open(t)
			before := m.(Model)
			out, cmd := m.Update(key("ctrl+c"))
			if !quits(cmd) {
				t.Fatalf("ctrl+c does not quit:\n%s", plain(out))
			}
			if out.(Model).Handoff() != nil {
				t.Error("ctrl+c handed over to an upgrade")
			}
			if out.(Model).typed != before.typed {
				t.Errorf("ctrl+c typed into the model ID: %q, was %q", out.(Model).typed, before.typed)
			}
		})
	}
}
