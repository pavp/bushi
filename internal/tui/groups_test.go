package tui

import (
	"os"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/pavp/bushi/internal/ops"
	"github.com/pavp/bushi/internal/selfupdate"
)

// byBinary is the canvas board SelectByBinary: two installs of this bushi, one current and one written by
// an older version, one whose hooks run a development bushi, a recorded directory that is gone and the
// shell's default without Bushi, with 0.17.0 out.
func byBinary(t *testing.T) (f *fakeOps, h string) {
	t.Helper()
	h, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home directory")
	}
	bushi, one, dev, old, def := h+"/.claude-bushi", h+"/.claude-bushi-1", h+"/.claude-bushi-dev", h+"/.claude-old", h+"/.claude"
	shell := ops.Status{ConfigDir: def, ShellDir: def, Version: "0.16.0", Binary: "/opt/homebrew/bin/bushi", Recorded: []string{bushi, one, dev, old},
		RecordPath: h + "/.bushi/installs.json", Candidates: []ops.Candidate{
			{Dir: bushi, Installed: true, Current: true, Recorded: true},
			{Dir: one, Installed: true, Recorded: true},
			{Dir: dev, Installed: true, Current: true, Recorded: true, Foreign: h + "/.bushi-dev/bin/bushi"},
			{Dir: old, Recorded: true},
			{Dir: def, Shell: true},
		}}
	statuses := map[string]ops.Status{def: shell}
	for _, c := range shell.Candidates {
		if c.Installed {
			s := shell
			s.ConfigDir, s.Installed, s.Current = c.Dir, true, c.Current
			statuses[c.Dir] = s
		}
	}
	return &fakeOps{status: shell, selectStatus: statuses, update: selfupdate.Report{
		Version:   "0.16.0",
		Installed: selfupdate.Installed{Method: selfupdate.Brew, Resolved: "/opt/homebrew/Cellar/bushi/0.16.0/bin/bushi"},
		Latest:    selfupdate.Version{Minor: 17},
	}}, h
}

// checkedSelector is the selector on f once the update check has answered.
func checkedSelector(t *testing.T, f *fakeOps) tea.Model {
	t.Helper()
	var m tea.Model = New(f)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	return settle(t, m, m.Init())
}

func TestTheSelectorGroupsInstallsByTheBushiTheirHooksRun(t *testing.T) {
	f, _ := byBinary(t)
	view := plain(checkedSelector(t, f))
	want := []string{
		"bushi 0.16.0",
		"Choose an install",
		"4 installs recorded in ~/.bushi/installs.json. This shell uses ~/.claude for Claude Code.",
		"this bushi 0.16.0 · /opt/homebrew/bin/bushi",
		"▸ ~/.claude-bushi Claude Code ● installed, current",
		"~/.claude-bushi-1 Claude Code ● installed · written by an older bushi; u refreshes it",
		"other bushi ~/.bushi-dev/bin/bushi",
		"~/.claude-bushi-dev Claude Code ● installed · hooks run another bushi",
		"without Bushi",
		"~/.claude Claude Code not installed · this shell · install here",
		"~/.claude-old Claude Code ○ directory missing; doctor can prune it",
		"u upgrades this bushi and refreshes its installs. Installs of another bushi are never changed.",
		"↑/↓ move • enter open • u upgrade to 0.17.0 • q quit",
	}
	words, at := flat(view), 0
	for _, w := range want {
		i := strings.Index(words[at:], w)
		if i < 0 {
			t.Fatalf("the selector lacks %q after the previous line:\n%s", w, view)
		}
		at += i + len(w)
	}
	lines := strings.Split(view, "\n")
	for _, head := range []string{"this bushi  0.16.0 · /opt/homebrew/bin/bushi", "other bushi  ~/.bushi-dev/bin/bushi", "without Bushi"} {
		i := slices.IndexFunc(lines, func(l string) bool { return strings.TrimRight(l, " ") == "     "+head })
		if i < 0 {
			t.Errorf("no header line %q indented past the cursor column:\n%s", head, view)
			continue
		}
		if head != "this bushi  0.16.0 · /opt/homebrew/bin/bushi" && strings.TrimSpace(lines[i-1]) != "" {
			t.Errorf("no blank line before %q:\n%s", head, view)
		}
	}
	if !strings.Contains(view, "▸ ~/.claude-bushi"+strings.Repeat(" ", 26-len("~/.claude-bushi"))+"Claude Code   ● installed, current") {
		t.Errorf("the status does not follow the directory column:\n%s", view)
	}
}

func TestTheSelectorsGroupsUseTheBoardsColours(t *testing.T) {
	f, _ := byBinary(t)
	m := checkedSelector(t, f)
	s, view := m.(Model).st, m.View().Content
	for _, want := range []string{
		s.bold.Render("this bushi") + s.dim.Render("  0.16.0 · /opt/homebrew/bin/bushi"),
		s.dim.Bold(true).Render("other bushi") + s.dim.Render("  ~/.bushi-dev/bin/bushi"),
		s.dim.Bold(true).Render("without Bushi"),
		s.warn.Render("● installed · written by an older bushi; u refreshes it"),
		s.other.Render("● installed · hooks run another bushi"),
		s.dim.Render("○ directory missing; doctor can prune it"),
	} {
		if !strings.Contains(view, want) {
			t.Errorf("the selector lacks the styled %q", want)
		}
	}
}

// devFirst lists another bushi's install first in the record, so the selector's groups reorder it.
func devFirst(f *fakeOps) *fakeOps {
	c := f.status.Candidates
	f.status.Candidates = []ops.Candidate{c[2], c[3], c[0], c[1], c[4]}
	return f
}

func TestTheSelectorsCursorSkipsTheGroupHeaders(t *testing.T) {
	f, h := byBinary(t)
	m, _ := press(t, checkedSelector(t, devFirst(f)), "up")
	if !strings.Contains(plain(m), "▸ ~/.claude-bushi ") {
		t.Fatalf("up from the first install left it:\n%s", plain(m))
	}
	for _, step := range []string{"~/.claude-bushi-1", "~/.claude-bushi-dev", "~/.claude ", "~/.claude-old"} {
		m, _ = press(t, m, "down")
		if !strings.Contains(plain(m), "▸ "+step) {
			t.Fatalf("down does not reach %s:\n%s", step, plain(m))
		}
	}
	m, _ = press(t, m, "down", "up", "enter")
	if !slices.Equal(f.selected, []string{h + "/.claude"}) {
		t.Errorf("selected %v, want the shell's %s/.claude above the missing directory", f.selected, h)
	}
	f, _ = byBinary(t)
	press(t, checkedSelector(t, devFirst(f)), "down", "down", "enter")
	if !slices.Equal(f.selected, []string{h + "/.claude-bushi-dev"}) {
		t.Errorf("selected %v, want another bushi's install to open", f.selected)
	}
}

func TestTheHighlightStartsOnThisBushisFirstInstall(t *testing.T) {
	f, _ := byBinary(t)
	c := f.status.Candidates
	f.status.Candidates = []ops.Candidate{c[3], c[2], c[1], c[0], c[4]}
	if view := plain(New(f)); !strings.Contains(view, "▸ ~/.claude-bushi-1") {
		t.Errorf("the highlight is not on this bushi's first listed install:\n%s", view)
	}
}

func TestTheSelectorsFooterOffersARefreshWithoutAnUpdate(t *testing.T) {
	f, _ := byBinary(t)
	f.update.Version, f.update.Latest = "0.17.0", selfupdate.Version{Minor: 17}
	if v := flat(plain(checkedSelector(t, f))); !strings.Contains(v, "↑/↓ move • enter open • u refresh installs • q quit") {
		t.Errorf("the footer does not offer u refresh installs:\n%s", v)
	}
	f, _ = byBinary(t)
	m, _ := press(t, checkedSelector(t, f), "enter")
	m, _ = chooseItem(t, m, "Switch install")
	if v := flat(plain(m)); !strings.Contains(v, "↑/↓ move • enter open • u upgrade to 0.17.0 • esc back") {
		t.Errorf("the selector from the menu lacks u before esc back:\n%s", v)
	}
}

func TestUOnTheSelectorOpensTheUpgradeConfirmWithWhatItRefreshesAndSkips(t *testing.T) {
	f, _ := byBinary(t)
	m, cmd := press(t, checkedSelector(t, f), "u")
	if quits(cmd) || m.(Model).screen != upgradeScreen {
		t.Fatalf("u did not open the Upgrade confirm:\n%s", plain(m))
	}
	v := plain(m)
	assertLines(t, "confirm", v, []string{"Upgrade bushi",
		"Installed   0.16.0  via Homebrew · /opt/homebrew/bin/bushi",
		"Latest      0.17.0",
		"Refreshes   ~/.claude-bushi, ~/.claude-bushi-1",
		"Skips       ~/.claude-bushi-dev  hooks run ~/.bushi-dev/bin/bushi",
		"Bushi upgrades here and reopens this menu on the new version.",
		"▸ Upgrade now", "Cancel", "←/→ choose • enter confirm • esc back"}, []string{"Then", "all installs"})
	s := m.(Model).st
	if !strings.Contains(m.View().Content, s.dim.Render("hooks run ~/.bushi-dev/bin/bushi")) {
		t.Errorf("the skipped install's binary is not dim")
	}
	for _, keys := range [][]string{{"esc"}, {"right", "enter"}} {
		back, _ := press(t, m, keys...)
		if back.(Model).screen != selectScreen || slices.Contains(f.calls, "upgrade") {
			t.Errorf("%v: screen %v, calls %v; want the selector back and no upgrade", keys, back.(Model).screen, f.calls)
		}
	}
	m, cmd = press(t, m, "enter")
	if m.(Model).screen != runScreen || m.(Model).running != "upgrade" {
		t.Fatalf("Upgrade now from the selector did not run the upgrade:\n%s", plain(m))
	}
	assertLines(t, "run screen", plain(m), []string{"Upgrade  this bushi", "Upgrading"}, []string{"all installs"})
	m = settle(t, m, cmd)
	if m.(Model).screen != resultScreen {
		t.Fatalf("the upgrade did not end on its result:\n%s", plain(m))
	}
	if m, _ = press(t, m, "enter"); m.(Model).screen != selectScreen || len(f.selected) != 0 {
		t.Errorf("leaving the result: screen %v, selected %v; want the selector it started from", m.(Model).screen, f.selected)
	}
}

func TestTheUpgradeConfirmOmitsSkipsWithoutAnotherBushisInstall(t *testing.T) {
	f, _ := byBinary(t)
	f.status.Candidates[2].Foreign = ""
	m, _ := press(t, checkedSelector(t, f), "u")
	assertLines(t, "confirm", plain(m), []string{"Refreshes   ~/.claude-bushi, ~/.claude-bushi-1, ~/.claude-bushi-dev"}, []string{"Skips"})
}

func TestHomeOffersUpgradeHoweverManyInstallsThisBushiOwns(t *testing.T) {
	want := []string{"Install", "Upgrade", "Models", "Doctor", "Uninstall", "Switch install", "Quit"}
	for _, c := range []struct {
		name, foreign, row, idle string
	}{
		{"two installs", "", "0.16.0 → 0.17.0 via Homebrew; refreshes this bushi's 2 installs", "Update the binary, then this bushi's 2 installs"},
		{"one install", "/elsewhere/bushi", "0.16.0 → 0.17.0 via Homebrew; the menu reopens on the new version", "Update the binary, then this bushi's install (this bushi)"},
	} {
		t.Run(c.name, func(t *testing.T) {
			f, _ := byBinary(t)
			f.status.Candidates[1].Foreign = c.foreign
			m, _ := press(t, checkedSelector(t, f), "enter")
			if items := m.(Model).items(); !slices.Equal(items, want) {
				t.Errorf("items %v, want %v", items, want)
			}
			assertLines(t, "home", plain(m), []string{"▸ Upgrade to 0.17.0", c.row}, nil)
			m, _ = press(t, m, "enter")
			if m.(Model).screen != upgradeScreen {
				t.Errorf("enter on the suggestion did not open the Upgrade confirm:\n%s", plain(m))
			}
			m, _ = press(t, m, "esc")
			if m.(Model).screen != menuScreen {
				t.Errorf("esc left the Upgrade confirm for screen %v, want the menu", m.(Model).screen)
			}
			idle := m.(Model)
			idle.update = updateCurrent
			assertLines(t, "home without a release", plain(idle), []string{c.idle}, []string{"Upgrade to"})
		})
	}
}
