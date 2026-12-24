package tui

import (
	"fmt"
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/pavp/bushi/internal/install"
	"github.com/pavp/bushi/internal/ops"
)

// devInstall is the canvas board ConfirmInstallForeign: the menu on ~/.claude-bushi-dev, whose hooks run a
// development bushi, with a plan that updates twelve files.
func devInstall(t *testing.T) (f *fakeOps, h string) {
	t.Helper()
	h, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home directory")
	}
	var plan []string
	for i := range 12 {
		plan = append(plan, fmt.Sprintf("update  skill.s%02d  %s/.claude-bushi-dev/skills/s%02d/SKILL.md", i, h, i))
	}
	print := func(o install.Options) {
		for _, l := range plan {
			fmt.Fprintln(o.Out, l)
		}
	}
	status := ops.Status{ConfigDir: h + "/.claude-bushi-dev", ShellDir: h + "/.claude-bushi-dev", Version: "0.16.0", Installed: true, Current: true,
		Binary: "/opt/homebrew/Cellar/bushi/0.16.0/bin/bushi", Foreign: h + "/.bushi-dev/bin/bushi"}
	return &fakeOps{status: status, installOut: print, uninstallOut: print}, h
}

const foreignInstallNote = "This install belongs to another bushi. Installing switches its hooks to this bushi; later upgrades of this bushi refresh it too."

func TestInstallOnAnotherBushisInstallAsksToSwitchIt(t *testing.T) {
	f, _ := devInstall(t)
	m := installPlan(t, f, 120, 40)
	v := plain(m)
	want := []string{
		"Install  Claude Code · ~/.claude-bushi-dev",
		"│ Hooks run       ~/.bushi-dev/bin/bushi",
		"│ After install   /opt/homebrew/bin/bushi  this bushi, 0.16.0",
		"│ Changes         12 files to update",
		foreignInstallNote,
		"Switch ~/.claude-bushi-dev to this bushi? [y/N]",
		"y switch • l plan • n/esc back",
	}
	words, at := flat(v), 0
	for _, w := range want {
		if !strings.Contains(v, strings.ReplaceAll(w, foreignInstallNote, "This install belongs to another bushi.")) {
			t.Errorf("the confirm lacks %q:\n%s", w, v)
		}
		i := strings.Index(words[at:], flat(w))
		if i < 0 {
			t.Fatalf("the confirm lacks %q after the previous line:\n%s", w, v)
		}
		at += i + len(flat(w))
	}
	assertLines(t, "confirm", v, nil, []string{"Proceed with this install", "Dry run", "SKILL.md", "any other key cancels"})
	lines := strings.Split(v, "\n")
	for i, l := range lines {
		if strings.Contains(l, "Switch ~/.claude-bushi-dev") && (strings.TrimSpace(lines[i-1]) != "" || strings.TrimSpace(lines[i+1]) != "") {
			t.Errorf("the question is not set apart by blank lines:\n%s", v)
		}
	}
	s, styled := m.(Model).st, m.View().Content
	for _, w := range []string{s.other.Render("~/.bushi-dev/bin/bushi"), s.dim.Render("this bushi, 0.16.0"), s.dim.Render("[y/N]"),
		s.ink.Render("Switch ~/.claude-bushi-dev to this bushi? ")} {
		if !strings.Contains(styled, w) {
			t.Errorf("the confirm lacks the styled %q", w)
		}
	}
	m = showLog(m)
	assertLines(t, "plan", plain(m), []string{"skill.s11", "y switch • l summary • n/esc back"}, nil)
	m = showLog(m)
	assertLines(t, "summary again", plain(m), []string{"Hooks run"}, []string{"skill.s11"})
	m, cmd := m.Update(key("y"))
	settle(t, m, cmd)
	if len(f.installs) != 2 || f.installs[1].DryRun {
		t.Errorf("y did not switch the install: %+v", f.installs)
	}
	for _, k := range []string{"n", "esc"} {
		f, _ := devInstall(t)
		back, _ := installPlan(t, f, 120, 40).Update(key(k))
		if back.(Model).screen != menuScreen || len(f.installs) != 1 {
			t.Errorf("%s: screen %v, installs %d; want the menu and no install", k, back.(Model).screen, len(f.installs))
		}
	}
}

func TestTheSwitchConfirmFitsShortTerminals(t *testing.T) {
	for _, size := range [][2]int{{40, 15}, {40, 10}, {60, 20}} {
		f, _ := devInstall(t)
		w, h := size[0], size[1]
		v := plain(installPlan(t, f, w, h))
		lines := strings.Split(v, "\n")
		if len(lines) > h {
			t.Errorf("%dx%d: %d lines:\n%s", w, h, len(lines), v)
		}
		for _, l := range lines {
			if len([]rune(strings.TrimRight(l, " "))) > w {
				t.Errorf("%dx%d: a line wider than the screen: %q", w, h, l)
			}
		}
		if !strings.Contains(flat(v), "to this bushi? [y/N]") || !strings.Contains(lines[len(lines)-1], "back") {
			t.Errorf("%dx%d: the question or the footer is gone:\n%s", w, h, v)
		}
	}
}

func TestInstallOnThisBushisInstallKeepsTheOrdinaryConfirm(t *testing.T) {
	f, _ := devInstall(t)
	f.status.Foreign = ""
	assertLines(t, "confirm", plain(installPlan(t, f, 120, 40)),
		[]string{"Dry run: 12 files to update in ~/.claude-bushi-dev.", "Proceed with this install? [y/N]", "y proceed • l plan • any other key cancels"},
		[]string{"Hooks run", "Switch", "another bushi"})
}

func uninstallPlan(t *testing.T, f *fakeOps) tea.Model {
	t.Helper()
	m, _ := New(f).Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m, _ = choose(t, m, "Uninstall")
	m, cmd := m.Update(key("enter"))
	return settle(t, m, cmd)
}

func TestUninstallOnAnotherBushisInstallNamesTheBushiItsHooksRun(t *testing.T) {
	f, _ := devInstall(t)
	m := uninstallPlan(t, f)
	v := plain(m)
	assertLines(t, "uninstall confirm", v, []string{"Hooks run       ~/.bushi-dev/bin/bushi", "Proceed with this uninstall? [y/N]",
		"y proceed • l plan • any other key cancels"}, []string{"Switch", "After install"})
	if !strings.Contains(flat(v), "This install belongs to another bushi. Uninstalling here removes its Bushi files; that bushi's record still lists it. Proceed with this uninstall?") {
		t.Errorf("the uninstall confirm lacks the other-bushi line before its question:\n%s", v)
	}
	if !strings.Contains(m.View().Content, m.(Model).st.other.Render("~/.bushi-dev/bin/bushi")) {
		t.Errorf("the other bushi's path is not in the other style")
	}
	f, _ = devInstall(t)
	f.status.Foreign = ""
	assertLines(t, "own uninstall confirm", plain(uninstallPlan(t, f)), []string{"Proceed with this uninstall? [y/N]"}, []string{"Hooks run", "another bushi"})
}
