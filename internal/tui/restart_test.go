package tui

import (
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/pavp/bushi/internal/engram"
	"github.com/pavp/bushi/internal/ops"
	"github.com/pavp/bushi/internal/selfupdate"
)

func staleEngram() engram.Plan {
	return engram.Plan{Server: engram.Server{URL: "http://127.0.0.1:7437"}, Port: "7437", ServerVersion: "3.7.2", CLIVersion: "3.8.0",
		PID: 7552, Executable: "/opt/homebrew/Cellar/engram/3.7.2/bin/engram", Engram: "/opt/homebrew/bin/engram", InstanceID: "abc"}
}

func pickItem(t *testing.T, m tea.Model, item string) (tea.Model, tea.Cmd) {
	t.Helper()
	mm := m.(Model)
	i := slices.Index(mm.items(), item)
	if i < 0 {
		t.Fatalf("no menu item %s in %v", item, mm.items())
	}
	mm.cursor = i
	return mm.Update(key("enter"))
}

func TestTheMenuOffersToRestartAStaleEngramServer(t *testing.T) {
	f := installed()
	f.update = selfupdate.Report{Version: "0.3.0", Latest: selfupdate.Version{Minor: 3}, Installed: selfupdate.Installed{Method: selfupdate.Brew}}
	f.restartPlan = staleEngram()
	var m tea.Model = New(&f)
	m = settle(t, m, m.Init())
	view := plain(m)
	if !strings.Contains(view, "Suggested\n    ▸ Restart Engram: 3.7.2 → 3.8.0   enter") || !strings.Contains(view, "cannot save memory") {
		t.Errorf("home lacks the restart suggestion:\n%s", view)
	}
	if got := m.(Model).items()[m.(Model).cursor]; got != "Restart Engram" {
		t.Errorf("cursor on %s, want Restart Engram", got)
	}
	m, cmd := pickItem(t, m, "Restart Engram")
	m = settle(t, m, cmd)
	v := plain(m)
	if m.(Model).screen != confirmScreen || !strings.Contains(v, "would stop the Engram server 3.7.2 (pid 7552") || !strings.Contains(v, "Restart the Engram server? [y/N]") || len(f.restarts) != 0 {
		t.Fatalf("screen %v, restarts %d, view:\n%s", m.(Model).screen, len(f.restarts), v)
	}
	m, cmd = press(t, m, "y")
	m = settle(t, m, cmd)
	if len(f.restarts) != 1 || f.restarts[0].PID != 7552 || !strings.Contains(plain(m), "restarted the Engram server") {
		t.Fatalf("restarts %v, view:\n%s", f.restarts, plain(m))
	}
	probes := f.probes
	m, cmd = press(t, m, "enter")
	m = settle(t, m, cmd)
	if f.probes != probes+1 || slices.Contains(m.(Model).items(), "Restart Engram") {
		t.Errorf("probes %d -> %d, items %v; want a fresh probe that hides the item", probes, f.probes, m.(Model).items())
	}
}

func TestALateProbeKeepsTheCursorOnTheChosenItem(t *testing.T) {
	f := installed()
	var m tea.Model = New(&f)
	m, _ = press(t, m, "down", "down", "down", "down", "down", "down")
	if got := m.(Model).items()[m.(Model).cursor]; got != "Quit" {
		t.Fatalf("cursor on %s before the probe, want Quit", got)
	}
	m, _ = m.Update(engramMsg{staleEngram()})
	if got := m.(Model).items()[m.(Model).cursor]; got != "Quit" {
		t.Errorf("cursor on %s after the probe, want Quit", got)
	}
}

func TestTheMenuDeclinedRestartChangesNothing(t *testing.T) {
	f := installed()
	f.restartPlan = staleEngram()
	var m tea.Model = New(&f)
	m = settle(t, m, m.Init())
	m, cmd := pickItem(t, m, "Restart Engram")
	m = settle(t, m, cmd)
	m, _ = press(t, m, "n")
	if len(f.restarts) != 0 || m.(Model).screen != menuScreen {
		t.Errorf("restarts %d, screen %v", len(f.restarts), m.(Model).screen)
	}
}

func TestTheMenuHidesRestartWithoutAStaleServer(t *testing.T) {
	for name, p := range map[string]engram.Plan{
		"current": {Nothing: "the Engram server already runs 3.8.0"},
		"refused": {Refusal: "ENGRAM_URL points Engram at a server the Engram plugin treats as external"},
	} {
		t.Run(name, func(t *testing.T) {
			f := installed()
			f.restartPlan = p
			var m tea.Model = New(&f)
			m = settle(t, m, m.Init())
			if slices.Contains(m.(Model).items(), "Restart Engram") || strings.Contains(plain(m), "Restart Engram") {
				t.Errorf("items %v, view:\n%s", m.(Model).items(), plain(m))
			}
		})
	}
}

func TestUpgradeComesBeforeRestartingEngram(t *testing.T) {
	f := installed()
	f.update = selfupdate.Report{Version: "0.2.0", Latest: selfupdate.Version{Minor: 3}, Installed: selfupdate.Installed{Method: selfupdate.Brew}}
	f.restartPlan = staleEngram()
	var m tea.Model = New(&f)
	m = settle(t, m, m.Init())
	if v := plain(m); !strings.Contains(v, "Suggested\n    ▸ Upgrade to 0.3.0") {
		t.Errorf("want the upgrade suggested first:\n%s", v)
	}
}

func newerEngram() fakeOps {
	f := installed()
	f.update = selfupdate.Report{Version: "0.3.0", Latest: selfupdate.Version{Minor: 3}, Installed: selfupdate.Installed{Method: selfupdate.Brew},
		Engram: &selfupdate.EngramUpdate{From: "3.7.2", To: "3.8.0"}}
	return f
}

// assertRestartSuggested leaves an upgrade's result once engram is current and only its server is stale.
func assertRestartSuggested(t *testing.T, m tea.Model, f *fakeOps) {
	t.Helper()
	f.update.Engram, f.restartPlan = nil, staleEngram()
	m, cmd := press(t, m, "enter")
	m = settle(t, m, cmd)
	view := plain(m)
	if !strings.Contains(view, "Suggested\n    ▸ Restart Engram: 3.7.2 → 3.8.0   enter") || strings.Contains(view, "Upgrade engram") || strings.Contains(view, "engram 3.8.0 available") || !strings.Contains(view, "up to date") {
		t.Errorf("the menu after the upgrade does not move on to the restart:\n%s", view)
	}
	if got := m.(Model).items()[m.(Model).cursor]; got != "Restart Engram" {
		t.Errorf("cursor on %s, want Restart Engram", got)
	}
}

func TestAnEngramUpgradeIsNoLongerSuggestedOnceItRan(t *testing.T) {
	f := newerEngram()
	m, cmd := press(t, openUpgrade(t, &f, true, 0, 0), "enter")
	assertRestartSuggested(t, settle(t, m, cmd), &f)
}

func TestTheNewBinarysMenuChecksAgainAfterItUpgradedEngram(t *testing.T) {
	f := newerEngram()
	m := afterUpgrade(t, &f, converge(ops.Upgraded{From: "0.2.0", To: "0.3.0", EngramFrom: "3.7.2", EngramTo: "3.8.0"}, nil), 100, 40)
	assertRestartSuggested(t, m, &f)
}

func TestACheckStartedBeforeTheUpgradeIsIgnoredAfterIt(t *testing.T) {
	f := newerEngram()
	m := openUpgrade(t, &f, false, 0, 0)
	late := m.Init()().(tea.BatchMsg)[0]()
	m, cmd := press(t, m, "enter")
	m = settle(t, m, cmd)
	f.update.Engram = nil
	m, cmd = press(t, m, "enter")
	m, _ = m.Update(late)
	if m.(Model).update != updateChecking || m.(Model).check.Err() != nil {
		t.Errorf("the late check ended the new one: update %v", m.(Model).update)
	}
	m = settle(t, m, cmd)
	if view := plain(m); strings.Contains(view, "Upgrade engram") || !strings.Contains(view, "up to date") {
		t.Errorf("the menu shows the check from before the upgrade:\n%s", view)
	}
}
