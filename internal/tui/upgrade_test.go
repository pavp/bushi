package tui

import (
	"errors"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/pavp/bushi/internal/ops"
	"github.com/pavp/bushi/internal/selfupdate"
)

func TestUpgradeRunsInTheMenuAndStreamsItsOutput(t *testing.T) {
	f := brewUpdate()
	f.upgradeOut = []string{"bushi 0.10.0 (brew at /opt/homebrew/Cellar/bushi/0.10.0/bin/bushi)", "==> Upgrading pavp/tap/bushi"}
	m, cmd := press(t, openUpgrade(t, f, true, 100, 30), "enter")
	if quits(cmd) || m.(Model).screen != runScreen {
		t.Fatalf("Upgrade now left the menu or did not run:\n%s", plain(m))
	}
	assertLines(t, "run screen", plain(m), []string{"Upgrade  this bushi", "Upgrading", "waits for the run to end"}, nil)
	m, cmd = m.Update(key("ctrl+c"))
	if quits(cmd) {
		t.Fatal("ctrl+c stopped the upgrade")
	}
	assertLines(t, "ctrl+c", plain(m), []string{"ctrl+c: the upgrade cannot be stopped safely; it ends on its own"}, nil)
	m = settle(t, m, cmd)
	m = settle(t, m, m.(Model).op.next())
	if m.(Model).screen != resultScreen || m.(Model).Handoff() != nil {
		t.Fatalf("the upgrade did not end on its result:\n%s", plain(m))
	}
	assertLines(t, "log", plain(showLog(m)), []string{"==> Upgrading pavp/tap/bushi"}, nil)
	if strings.Join(f.calls, ",") != "check-update,upgrade" {
		t.Errorf("calls %v, want the check and one upgrade", f.calls)
	}
	for _, keys := range [][]string{{"esc"}, {"right", "enter"}} {
		f := brewUpdate()
		if m, _ := press(t, openUpgrade(t, f, true, 0, 0), keys...); m.(Model).screen != menuScreen || slices.Contains(f.calls, "upgrade") {
			t.Errorf("%v: screen %v, calls %v; want the menu and no upgrade", keys, m.(Model).screen, f.calls)
		}
	}
}

func TestAReplacedBinaryLeavesTheMenuForTheNewOne(t *testing.T) {
	f := brewUpdate()
	handed := false
	f.upgraded = ops.Upgraded{From: "0.10.0", To: "0.11.0", Handoff: func() error { handed = true; return nil }}
	m, cmd := press(t, openUpgrade(t, f, true, 0, 0), "enter")
	final, quit := m, false
	for cmd != nil {
		msg := cmd()
		if _, ok := msg.(tea.QuitMsg); ok {
			quit = true
			break
		}
		if batch, ok := msg.(tea.BatchMsg); ok {
			cmd = batch[0]
			continue
		}
		final, cmd = final.Update(msg)
	}
	if !quit || final.(Model).Handoff() == nil {
		t.Fatalf("quit %v, handoff %v; want the menu to close for the new binary", quit, final.(Model).Handoff() != nil)
	}
	if final.(Model).Handoff()(); !handed {
		t.Error("Handoff is not the upgrade's")
	}
	if New(f).Handoff() != nil {
		t.Error("a new menu has a handoff")
	}
}

// upgradeResult runs Upgrade at the given size with f's outcome and returns its result screen.
func upgradeResult(t *testing.T, f *fakeOps, w, h int) tea.Model {
	t.Helper()
	m, cmd := press(t, openUpgrade(t, f, true, w, h), "enter")
	m = settle(t, m, cmd)
	if m.(Model).screen != resultScreen {
		t.Fatalf("the upgrade did not end on its result:\n%s", plain(m))
	}
	return m
}

func TestASkippedInstallReadsDimInTheUpgradeResult(t *testing.T) {
	t.Setenv("HOME", "/h")
	f := brewUpdate()
	f.upgraded = ops.Upgraded{From: "0.16.0", To: "0.17.0", Converged: []string{"/h/.claude-bushi"}, Skipped: []selfupdate.Skipped{{Dir: "/h/.claude-bushi-dev", Binary: "/h/.bushi-dev/bin/bushi"}}}
	m := upgradeResult(t, f, 100, 30).(Model)
	for _, l := range m.upgradeLines() {
		if strings.Contains(l.text, "skipped") {
			if l.style.Render(l.text) != m.st.dim.Render(l.text) {
				t.Errorf("the skipped line is not dim: %q", l.style.Render(l.text))
			}
			return
		}
	}
	t.Errorf("no skipped line:\n%s", plain(m))
}

func TestTheUpgradeResultSaysWhatHappened(t *testing.T) {
	t.Setenv("HOME", "/h")
	restart := "Restart your Claude Code sessions: running ones keep the old hooks and engram."
	for _, c := range []struct {
		name            string
		upgraded        ops.Upgraded
		err             error
		present, absent []string
		head            string
	}{
		{"upgraded", ops.Upgraded{From: "0.10.0", To: "0.11.0", Converged: []string{"/h/.claude", "/h/.claude-bushi"}, EngramFrom: "1.4.0", EngramTo: "1.5.0"}, nil,
			[]string{"✓ Upgraded bushi 0.10.0 → 0.11.0", "2 installs updated: ~/.claude, ~/.claude-bushi", "engram 1.4.0 → 1.5.0", restart}, []string{"✗"}, "✓ Upgraded bushi 0.10.0 → 0.11.0"},
		{"one install failed", ops.Upgraded{From: "0.10.0", To: "0.11.0", Converged: []string{"/h/.claude"}, Failed: []ops.InstallFailure{{Dir: "/h/.claude-work", Err: errors.New("locked")}}}, nil,
			[]string{"✗ Upgraded bushi 0.10.0 → 0.11.0; 1 of 2 installs failed", "✗ ~/.claude-work: locked", "1 install updated: ~/.claude", restart}, []string{"engram 1"}, "✗ Upgraded bushi 0.10.0 → 0.11.0; 1 of 2 installs failed"},
		{"another bushi's install skipped", ops.Upgraded{From: "0.16.0", To: "0.17.0", Converged: []string{"/h/.claude-bushi"}, Skipped: []selfupdate.Skipped{{Dir: "/h/.claude-bushi-dev", Binary: "/h/.bushi-dev/bin/bushi"}}}, nil,
			[]string{"✓ Upgraded bushi 0.16.0 → 0.17.0", "1 install updated: ~/.claude-bushi", "1 install skipped: ~/.claude-bushi-dev (hooks run ~/.bushi-dev/bin/bushi)", restart}, []string{"✗"}, "✓ Upgraded bushi 0.16.0 → 0.17.0"},
		{"refresh installs", ops.Upgraded{Converged: []string{"/h/.claude", "/h/.claude-bushi"}, EngramFrom: "", EngramTo: ""}, nil,
			[]string{"✓ Installs refreshed in 0 s", "2 installs updated: ~/.claude, ~/.claude-bushi"}, []string{"engram 1", "Restart", "Upgraded"}, "✓ Installs refreshed in 0 s"},
		{"failed before replacing", ops.Upgraded{}, errors.New("bushi upgrade failed: brew upgrade: exit 1: Error: pinned"), []string{"✗ Upgrade failed: bushi upgrade failed: brew upgrade: exit 1: Error: pinned", "bushi stays at 0.10.0."},
			[]string{"installs updated", "Restart"}, "✗ Upgrade failed: bushi upgrade failed: brew upgrade: exit 1: Error: pinned"},
		{"installed by hand", ops.Upgraded{Reason: "bushi is managed by mise", Command: "mise upgrade bushi"}, nil,
			[]string{"● Bushi cannot upgrade this install: bushi is managed by mise", "Run: mise upgrade bushi"}, []string{"✓", "✗", "installs updated"}, "● Bushi cannot upgrade this install: bushi is managed by mise"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f := brewUpdate()
			f.upgradeOut, f.upgraded, f.upgradeErr = []string{"converged /h/.claude"}, c.upgraded, c.err
			m := upgradeResult(t, f, 100, 30)
			v := plain(m)
			assertLines(t, "summary", v, append(c.present, "Upgrade  this bushi", "enter back to the menu • l log"), append(c.absent, "converged /h/.claude"))
			if !strings.Contains(strings.Split(v, "\n")[3], c.head) {
				t.Errorf("the status line is not first:\n%s", v)
			}
			m = showLog(m)
			assertLines(t, "log", plain(m), []string{c.head, "converged /h/.claude", "enter back to the menu • l summary"}, c.present[1:])
			m, _ = showLog(m).Update(key("enter"))
			if m.(Model).screen != menuScreen || m.(Model).showLog {
				t.Errorf("enter did not return to the menu with the summary reset")
			}
		})
	}
}

func TestTheUpgradeResultFitsFortyByFifteen(t *testing.T) {
	t.Setenv("HOME", "/h")
	f := brewUpdate()
	f.upgraded = ops.Upgraded{From: "0.12.1", To: "0.13.0", Converged: []string{"/h/.claude"}, Failed: []ops.InstallFailure{{Dir: "/h/.claude-work", Err: errors.New("locked")}}}
	v := plain(upgradeResult(t, f, 40, 15))
	want := []string{"Upgrade", "", "✗ Upgraded bushi 0.12.1 → 0.13.0;", "1 of 2 installs failed", "✗ ~/.claude-work: locked", "1 install updated",
		"Restart your Claude Code sessions:", "running ones keep the old hooks", "and engram."}
	lines := strings.Split(v, "\n")
	if len(lines) > 15 {
		t.Errorf("%d lines:\n%s", len(lines), v)
	}
	for i, w := range want {
		if i+1 >= len(lines) || strings.TrimSpace(lines[i+1]) != w {
			t.Errorf("line %d is not %q:\n%s", i+1, w, v)
			break
		}
	}
	if !strings.Contains(lines[len(lines)-1], "enter back to the menu") {
		t.Errorf("the footer does not end the screen:\n%s", v)
	}
	for _, l := range lines {
		if lipgloss.Width(l) > 40 {
			t.Errorf("a %d-column line: %q", lipgloss.Width(l), l)
		}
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
		"Bushi upgrades here and reopens this menu on the new version.",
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
		if quits(cmd) || m.(Model).screen != menuScreen {
			t.Errorf("%v: quit %v, screen %v; want the menu", keys, quits(cmd), m.(Model).screen)
		}
	}
	m, cmd := press(t, openUpgrade(t, brewUpdate(), true, 0, 0), "right", "left", "enter")
	if quits(cmd) || m.(Model).screen != runScreen {
		t.Errorf("Upgrade now after moving: quit %v, screen %v; want the upgrade run", quits(cmd), m.(Model).screen)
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
		runs     bool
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
			note := "Bushi upgrades here and reopens this menu on the new version."
			if tt.name == "current" {
				note = "Bushi is up to date. Refresh installs runs here and shows its result in this menu."
			}
			if !strings.Contains(strings.Join(strings.Fields(v), " "), note) {
				t.Errorf("lacks the note %q:\n%s", note, v)
			}
			if got := strings.Contains(v, "Refresh installs"); got != (tt.name == "current") {
				t.Errorf("Refresh installs shown %v:\n%s", got, v)
			}
			if m2, cmd := press(t, m, "enter"); quits(cmd) || (m2.(Model).screen == runScreen) != tt.runs {
				t.Errorf("enter: quit %v, screen %v; want a run %v", quits(cmd), m2.(Model).screen, tt.runs)
			}
		})
	}
	m, cmd := press(t, openUpgrade(t, current, true, 0, 0), "left", "enter")
	if quits(cmd) || m.(Model).screen != runScreen || m.(Model).running != "upgrade" {
		t.Errorf("Refresh installs: quit %v, screen %v; want the upgrade run", quits(cmd), m.(Model).screen)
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

func TestUpgradeNamesTheInstallsItRefreshesAndSkipsInEachState(t *testing.T) {
	t.Setenv("HOME", "/h")
	withInstalls := func(f *fakeOps) *fakeOps {
		f.status.Candidates = []ops.Candidate{
			{Dir: "/h/.claude", Installed: true, Current: true, Recorded: true},
			{Dir: "/h/.claude-dev", Installed: true, Recorded: true, Foreign: "/h/.bushi-dev/bin/bushi"},
			{Dir: "/h/.claude-gone", Recorded: true},
		}
		return f
	}
	current := brewUpdate()
	current.update.Version = "0.11.0"
	for name, f := range map[string]*fakeOps{"available": withInstalls(brewUpdate()), "current": withInstalls(current)} {
		assertLines(t, name, plain(openUpgrade(t, f, true, 0, 0)),
			[]string{"Refreshes   ~/.claude", "Skips       ~/.claude-dev  hooks run ~/.bushi-dev/bin/bushi"}, []string{"Then", "all installs", ".claude-gone"})
	}
}
