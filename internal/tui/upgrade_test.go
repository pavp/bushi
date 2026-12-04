package tui

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/pavp/bushi/internal/ops"
	"github.com/pavp/bushi/internal/selfupdate"
)

func TestUpgradeLeavesTheTUIForTheUpgradeCommand(t *testing.T) {
	f := &fakeOps{}
	m := New(f)
	if m.UpgradeRequested() {
		t.Fatal("a new menu requests an upgrade")
	}
	m2, cmd := choose(t, m, "Upgrade")
	m2, cmd = m2.Update(key("enter"))
	if !quits(cmd) || !m2.(Model).UpgradeRequested() {
		t.Fatalf("Upgrade: quit %v, requested %v; want both", quits(cmd), m2.(Model).UpgradeRequested())
	}
	if len(f.calls) != 0 {
		t.Errorf("Upgrade called %v inside the TUI; the upgrade runs after it exits", f.calls)
	}
	if m3, _ := press(t, New(f), "q"); m3.(Model).UpgradeRequested() {
		t.Error("q requests an upgrade")
	}
}

// openUpgrade opens Upgrade at the given size once the update check has answered, unless checked is false.
func openUpgrade(t *testing.T, f *fakeOps, checked bool, w, h int) tea.Model {
	t.Helper()
	var m tea.Model = New(f)
	if checked {
		m = settle(t, m, m.Init())
	}
	if w > 0 {
		m, _ = m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	}
	m, cmd := choose(t, m, "Upgrade")
	if quits(cmd) {
		t.Fatal("Upgrade quit before asking")
	}
	return m
}

func brewUpdate() *fakeOps {
	return &fakeOps{status: ops.Status{ConfigDir: "/c", Version: "0.10.0"}, update: selfupdate.Report{
		Version:   "0.10.0",
		Installed: selfupdate.Installed{Method: selfupdate.Brew, Resolved: "/opt/homebrew/Cellar/bushi/0.10.0/bin/bushi"},
		Latest:    selfupdate.Version{Minor: 11},
	}}
}

func TestUpgradeShowsTheInstalledVersionMethodAndLatestFirst(t *testing.T) {
	v := plain(openUpgrade(t, brewUpdate(), true, 0, 0))
	for _, w := range []string{"Upgrade bushi", "Installed", "0.10.0  via Homebrew · /opt/homebrew/bin/bushi", "Latest", "0.11.0",
		"Bushi closes this menu and runs the upgrade in the terminal;",
		"▸ Upgrade now", "Cancel", "←/→ choose • enter confirm • esc back"} {
		if !strings.Contains(v, w) {
			t.Errorf("upgrade screen lacks %q:\n%s", w, v)
		}
	}
}

func TestUpgradeShowsTheLatestInEachCheckState(t *testing.T) {
	failed := brewUpdate()
	failed.updateErr = errors.New("offline")
	for name, tt := range map[string]struct {
		f       *fakeOps
		checked bool
		want    string
	}{
		"known": {brewUpdate(), true, "Latest      0.11.0"}, "checking": {brewUpdate(), false, "Latest      checking"},
		"failed": {failed, true, "Latest      could not verify"},
	} {
		if v := plain(openUpgrade(t, tt.f, tt.checked, 0, 0)); !strings.Contains(v, tt.want) {
			t.Errorf("%s: lacks %q:\n%s", name, tt.want, v)
		}
	}
}

func TestEscAndCancelLeaveUpgradeForTheMenu(t *testing.T) {
	for _, keys := range [][]string{{"esc"}, {"right", "enter"}, {"right", "left", "right", "enter"}} {
		m, cmd := press(t, openUpgrade(t, brewUpdate(), true, 0, 0), keys...)
		if quits(cmd) || m.(Model).UpgradeRequested() || m.(Model).screen != menuScreen {
			t.Errorf("%v: quit %v, requested %v, screen %v; want the menu", keys, quits(cmd), m.(Model).UpgradeRequested(), m.(Model).screen)
		}
	}
	m, cmd := press(t, openUpgrade(t, brewUpdate(), true, 0, 0), "right", "left", "enter")
	if !quits(cmd) || !m.(Model).UpgradeRequested() {
		t.Errorf("Upgrade now after moving: quit %v, requested %v; want both", quits(cmd), m.(Model).UpgradeRequested())
	}
}

func TestTheUpgradeScreenFitsSixtyByTwenty(t *testing.T) {
	v := plain(openUpgrade(t, brewUpdate(), true, 60, 20))
	if lines := strings.Count(v, "\n") + 1; lines > 20 {
		t.Errorf("%d lines:\n%s", lines, v)
	}
	for _, l := range strings.Split(v, "\n") {
		if lipgloss.Width(l) > 60 {
			t.Errorf("a %d-column line: %q", lipgloss.Width(l), l)
		}
	}
}

func TestUpgradeOffersTheActionEachUpdateStateCallsFor(t *testing.T) {
	current := brewUpdate()
	current.update.Version, current.update.Latest = "0.11.0", selfupdate.Version{Minor: 11}
	current.status.Version = "0.11.0"
	failed := brewUpdate()
	failed.updateErr = errors.New("offline")
	release := brewUpdate()
	release.update.Installed = selfupdate.Installed{Method: selfupdate.Release, Resolved: "/home/u/.local/bin/bushi"}
	const brewPath = "0.10.0  via Homebrew · /opt/homebrew/bin/bushi"
	for _, tt := range []struct {
		name     string
		f        *fakeOps
		checked  bool
		selected string
		other    string
		path     string
		latest   string
		quits    bool
	}{
		{"current", current, true, "▸ Cancel", "Refresh installs", "0.11.0  via Homebrew · /opt/homebrew/bin/bushi", "0.11.0  up to date", false},
		{"available", brewUpdate(), true, "▸ Upgrade now", "Cancel", brewPath, "Latest      0.11.0", true},
		{"available by release", release, true, "▸ Upgrade now", "Cancel", "0.10.0  via a release download · /home/u/.local/bin/bushi", "Latest      0.11.0", true},
		{"checking", brewUpdate(), false, "▸ Upgrade now", "Cancel", "Installed   0.10.0 ", "Latest      checking", true},
		{"could not verify", failed, true, "▸ Upgrade now", "Cancel", brewPath, "Latest      could not verify", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			m := openUpgrade(t, tt.f, tt.checked, 0, 0)
			v := plain(m)
			for _, w := range []string{tt.selected, tt.other, tt.path, tt.latest} {
				if !strings.Contains(v, w) {
					t.Errorf("lacks %q:\n%s", w, v)
				}
			}
			if strings.Contains(v, "Cellar") || tt.name == "checking" && strings.Contains(v, "via") {
				t.Errorf("shows the resolved Cellar path, or a method before the check:\n%s", v)
			}
			note := "Bushi closes this menu and runs the upgrade in the terminal; run bushi again to reopen the menu."
			if tt.name == "current" {
				note = "Bushi is up to date. Refresh installs closes this menu and runs in the terminal; run bushi again to reopen the menu."
			}
			if !strings.Contains(strings.Join(strings.Fields(v), " "), note) {
				t.Errorf("lacks the note %q:\n%s", note, v)
			}
			if got := strings.Contains(v, "Refresh installs"); got != (tt.name == "current") {
				t.Errorf("Refresh installs shown %v:\n%s", got, v)
			}
			if m2, cmd := press(t, m, "enter"); quits(cmd) != tt.quits || m2.(Model).UpgradeRequested() != tt.quits {
				t.Errorf("enter: quit %v, requested %v; want %v", quits(cmd), m2.(Model).UpgradeRequested(), tt.quits)
			}
		})
	}
	m, cmd := press(t, openUpgrade(t, current, true, 0, 0), "left", "enter")
	if !quits(cmd) || !m.(Model).UpgradeRequested() {
		t.Errorf("Refresh installs: quit %v, requested %v; want both", quits(cmd), m.(Model).UpgradeRequested())
	}
}

func TestTheUpgradeScreenFitsSixtyByTwentyInEachState(t *testing.T) {
	current := brewUpdate()
	current.update.Version = "0.11.0"
	failed := brewUpdate()
	failed.updateErr = errors.New("offline")
	for name, tt := range map[string]struct {
		f       *fakeOps
		checked bool
	}{"current": {current, true}, "checking": {brewUpdate(), false}, "failed": {failed, true}} {
		v := plain(openUpgrade(t, tt.f, tt.checked, 60, 20))
		if lines := strings.Count(v, "\n") + 1; lines > 20 {
			t.Errorf("%s: %d lines:\n%s", name, lines, v)
		}
		for _, l := range strings.Split(v, "\n") {
			if lipgloss.Width(l) > 60 {
				t.Errorf("%s: a %d-column line: %q", name, lipgloss.Width(l), l)
			}
		}
	}
}

func TestUpgradeSaysItUpdatesAllInstalls(t *testing.T) {
	current := brewUpdate()
	current.update.Version = "0.11.0"
	for f, want := range map[*fakeOps]string{
		brewUpdate(): "Then        re-renders every recorded install (all installs)",
		current:      "Then        updates engram and every recorded install (all installs)",
	} {
		if v := plain(openUpgrade(t, f, true, 0, 0)); !strings.Contains(v, want) {
			t.Errorf("the upgrade screen lacks %q:\n%s", want, v)
		}
	}
}
