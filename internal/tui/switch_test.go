package tui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/pavp/bushi/internal/config"
	"github.com/pavp/bushi/internal/doctor"
	"github.com/pavp/bushi/internal/ops"
)

// switchMenu is the home screen's items when the selector has another install to offer.
var switchMenu = []string{"Install", "Upgrade", "Models", "Doctor", "Uninstall", "Switch install", "Quit"}

// openedFromSeveral is the menu on ~/.claude-bushi after the startup selector opened it.
func openedFromSeveral(t *testing.T) (*fakeOps, string, tea.Model) {
	t.Helper()
	f, h := severalRecorded(t)
	m, _ := press(t, New(f), "enter")
	return f, h, m
}

func chooseItem(t *testing.T, m tea.Model, item string) (tea.Model, tea.Cmd) {
	t.Helper()
	mm := m.(Model)
	mm.cursor = slices.Index(switchMenu, item)
	return mm.Update(key("enter"))
}

func TestTheMenuOffersSwitchInstallInTheDesignsOrder(t *testing.T) {
	f, _ := severalRecorded(t)
	f.models = ops.Models{Agents: []ops.Agent{
		{Name: "bushi-writer"}, {Name: "bushi-explorer"},
		{Name: "bushi-verifier", Override: config.AgentOverride{Model: "opus", Effort: "high"}},
	}}
	m, _ := press(t, New(f), "enter")
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	view := plain(m)
	at := 0
	for _, want := range []string{
		"bushi 0.12.1",
		"Target        ~/.claude-bushi  ● installed, current",
		"this shell uses ~/.claude; Claude Code started here does not load this install",
		"Install         Repair or re-render Bushi in ~/.claude-bushi",
		"Upgrade         Update the binary, then this bushi's 2 installs",
		"Models          Model and effort for each agent, general-purpose included",
		"Doctor          Check this install; a toggle checks all installs",
		"Uninstall       Remove Bushi from ~/.claude-bushi (shows the plan first)",
		"Switch install  3 installs recorded; choose another",
		"Quit",
		"↑/↓ move • enter select • q quit",
	} {
		i := strings.Index(view[at:], want)
		if i < 0 {
			t.Fatalf("home lacks %q after the previous line:\n%s", want, view)
		}
		at += i + len(want)
	}
}

func TestOneCandidateLeavesTheMenuAsToday(t *testing.T) {
	one, today := installed(), installed()
	one.status.Candidates = []ops.Candidate{{Dir: "/c", Installed: true, Current: true, Recorded: true, Shell: true}}
	if got, want := plain(New(&one)), plain(New(&today)); got != want || strings.Contains(got, "Switch install") {
		t.Errorf("one candidate changes the menu:\n%s\nwant\n%s", got, want)
	}
}

func TestSwitchInstallNeedsTwoRecordedInstalls(t *testing.T) {
	f, _ := severalRecorded(t)
	c := f.status.Candidates
	f.status.Candidates = []ops.Candidate{c[0], c[3]}
	f.status.ShellNamesDir = true
	if view := plain(New(f)); strings.Contains(view, "Switch install") || !strings.Contains(view, "Quit") {
		t.Errorf("one recorded install and the shell's target offer a switch:\n%s", view)
	}
	f.status.Candidates = []ops.Candidate{c[0], c[2], c[3]}
	if view := plain(New(f)); !strings.Contains(view, "Switch install  2 installs recorded; choose another") {
		t.Errorf("two recorded installs offer no switch:\n%s", view)
	}
}

func TestSwitchInstallOpensTheSelectorAndClearsStagedChanges(t *testing.T) {
	f, h, m := openedFromSeveral(t)
	mm := m.(Model)
	mm.staged = map[string]config.AgentOverride{"bushi-writer": {Model: "opus"}}
	m, _ = chooseItem(t, mm, "Switch install")
	if got := m.(Model); got.screen != selectScreen || got.staged != nil {
		t.Fatalf("Switch install: screen %v, staged %v; want the selector and no staged changes", got.screen, got.staged)
	}
	view := plain(m)
	for _, want := range []string{"Choose an install", "▸ ~/.claude-bushi", "↑/↓ move • enter open • u refresh installs • esc back"} {
		if !strings.Contains(view, want) {
			t.Errorf("the selector from the menu lacks %q:\n%s", want, view)
		}
	}
	m, _ = press(t, m, "down", "enter")
	if !slices.Equal(f.selected, []string{h + "/.claude-bushi", h + "/.claude2"}) {
		t.Fatalf("selected %v, want the startup choice then %s/.claude2", f.selected, h)
	}
	if view := plain(m); m.(Model).screen != menuScreen || !strings.Contains(view, "~/.claude2  ● installed by another bushi version") {
		t.Errorf("enter does not open the other install in the menu:\n%s", view)
	}
}

func TestEscOrQOnASwitchReturnsToTheMenuWithoutSwitching(t *testing.T) {
	for _, k := range []string{"esc", "q"} {
		f, _, m := openedFromSeveral(t)
		m, _ = chooseItem(t, m, "Switch install")
		m, cmd := press(t, m, "down", k)
		if quits(cmd) || m.(Model).screen != menuScreen || len(f.selected) != 1 {
			t.Errorf("%s: quits %v, screen %v, selected %v; want the menu on the same install", k, quits(cmd), m.(Model).screen, f.selected)
		}
		if view := plain(m); !strings.Contains(view, "~/.claude-bushi  ● installed, current") {
			t.Errorf("%s: the menu changed install:\n%s", k, view)
		}
	}
}

func TestSwitchInstallWaitsForADoctorCheck(t *testing.T) {
	_, _, m := openedFromSeveral(t)
	m, check := chooseItem(t, m, "Doctor")
	m, _ = press(t, m, "esc")
	if m, _ = chooseItem(t, m, "Switch install"); m.(Model).screen != menuScreen {
		t.Fatalf("Switch install opened screen %v while a doctor check runs", m.(Model).screen)
	}
	m = settle(t, m, check)
	if m, _ = chooseItem(t, m, "Switch install"); m.(Model).screen != selectScreen {
		t.Errorf("Switch install after the check: screen %v, want the selector", m.(Model).screen)
	}
}

func TestSwitchInstallWaitsForASupersededDoctorCheck(t *testing.T) {
	_, _, m := openedFromSeveral(t)
	m, first := chooseItem(t, m, "Doctor")
	m = rerun(t, m, "o")
	m, _ = press(t, m, "esc")
	if m, _ = chooseItem(t, m, "Switch install"); m.(Model).screen != menuScreen {
		t.Fatalf("Switch install opened screen %v while the replaced doctor check runs", m.(Model).screen)
	}
	m = settle(t, m, first)
	if m, _ = chooseItem(t, m, "Switch install"); m.(Model).screen != selectScreen {
		t.Errorf("Switch install after every check answered: screen %v, want the selector", m.(Model).screen)
	}
}

func TestALateDoctorResultDoesNotShowThePreviousInstall(t *testing.T) {
	f, _, m := openedFromSeveral(t)
	f.doctor = doctorFake().doctor
	m, cmd := chooseItem(t, m, "Doctor")
	late := cmd().(tea.BatchMsg)[0]()
	m = rerun(t, m, "r")
	m, _ = press(t, m, "esc")
	m, _ = m.Update(late)
	m, _ = chooseItem(t, m, "Switch install")
	m, _ = press(t, m, "down", "enter")
	f.doctor = doctor.Report{}
	m, _ = chooseItem(t, m, "Doctor")
	if view := plain(m); strings.Contains(view, "engram-tools") || !strings.Contains(view, "Checking") {
		t.Errorf("a check started before the switch shows its result:\n%s", view)
	}
}

func TestALateRunResultAfterASwitchIsDropped(t *testing.T) {
	_, _, m := openedFromSeveral(t)
	m, _ = m.Update(doneMsg{summary: "from the previous install"})
	if m.(Model).screen != menuScreen || strings.Contains(plain(m), "from the previous install") {
		t.Errorf("a late result: screen %v:\n%s", m.(Model).screen, plain(m))
	}
}

func TestTheMenuIsUnreachableWhileAnOperationRuns(t *testing.T) {
	f, _, m := openedFromSeveral(t)
	m, _ = chooseItem(t, m, "Install")
	m, _ = press(t, m, "up", "esc", "enter")
	if m.(Model).screen != runScreen || len(f.selected) != 1 {
		t.Errorf("keys during a run: screen %v, selected %v", m.(Model).screen, f.selected)
	}
}

func TestSwitchInstallFitsNarrowTerminals(t *testing.T) {
	for _, size := range [][2]int{{60, 20}, {40, 15}, {40, 30}, {60, 30}} {
		w, h := size[0], size[1]
		_, _, m := openedFromSeveral(t)
		m, _ = m.Update(tea.WindowSizeMsg{Width: w, Height: h})
		view := plain(m)
		if lines := strings.Count(view, "\n") + 1; lines > h {
			t.Errorf("%dx%d: %d lines:\n%s", w, h, lines, view)
		}
		for _, l := range strings.Split(view, "\n") {
			if lipgloss.Width(l) > w {
				t.Errorf("%dx%d: a %d-column line: %q", w, h, lipgloss.Width(l), l)
			}
		}
		for _, item := range append(switchMenu, "↑/↓ move • enter select • q quit") {
			if !strings.Contains(view, item) {
				t.Errorf("%dx%d: %s is missing:\n%s", w, h, item, view)
			}
		}
	}
}
