package tui

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/pavp/bushi/internal/install"
	"github.com/pavp/bushi/internal/ops"
)

// offeringOpenCode is home on an installed Claude Code target with OpenCode ready to take Bushi.
func offeringOpenCode(t *testing.T, w, h int) (*fakeOps, tea.Model) {
	t.Helper()
	f := &fakeOps{status: ops.Status{ConfigDir: "/u/.claude", ShellDir: "/u/.claude", Runtime: "claude-code", Installed: true, Current: true}}
	f.other = ops.InstallTarget{Candidate: ops.Candidate{Dir: "/u/opencode", Runtime: "opencode", Shell: true}, Version: "2.6.7"}
	f.selectStatus = map[string]ops.Status{"/u/.claude": f.status, "/u/opencode": {ConfigDir: "/u/opencode", ShellDir: "/u/opencode", Runtime: "opencode", RuntimeVersion: "2.6.7"}}
	m, _ := New(f).Update(tea.WindowSizeMsg{Width: w, Height: h})
	return f, m
}

func TestInstallAsksForTheRuntimeWhenBothArePossible(t *testing.T) {
	f, m := offeringOpenCode(t, 120, 40)
	m, cmd := choose(t, m, "Install")
	if cmd != nil || len(f.installs) != 0 {
		t.Fatal("Install planned before the runtime was chosen")
	}
	hasAll(t, "question", plain(m), "Install choose where", "Install Bushi for", "Claude Code /u/.claude ● installed, current · repairs it",
		"▸ OpenCode /u/opencode not installed · OpenCode 2.6.7 · experimental",
		"Each runtime has its own skills, agents and models. Installing in one changes nothing in the other.", "↑/↓ move • enter show the plan • esc back")

	plan, cmd := press(t, m, "enter")
	plan = settle(t, plan, cmd)
	hasAll(t, "plan", plain(plan), "Install OpenCode · /u/opencode", "Proceed with this install? [y/N]")
	made := f.selectStatus["/u/opencode"]
	made.Installed, made.Current = true, true
	f.status = made
	same, cmd := press(t, plan, "y")
	if view := plain(settle(t, same, cmd)); strings.Contains(view, "Restart OpenCode") {
		t.Errorf("an install that wrote nothing asks for a restart:\n%s", view)
	}
	f.install = func(o install.Options) error {
		fmt.Fprintln(o.Out, "create skill /u/opencode/skills/s/SKILL.md")
		return nil
	}
	done, cmd := press(t, plan, "y")
	done = settle(t, done, cmd)
	hasAll(t, "result", plain(done), "Install OpenCode · /u/opencode", "experimental", "✓ Install finished", "1 file created in /u/opencode.", "Restart OpenCode: a running one does not load Bushi until then.",
		"● Bushi on OpenCode is experimental: the verifier check before publishing and Engram memory do not run there yet.", "After the restart, Doctor says whether the plugin has started.")
	home, _ := press(t, done, "enter")
	hasAll(t, "home after the install", plain(home), "OpenCode 2.6.7", "or install it for Claude Code")
}

func TestLeavingTheOtherRuntimesInstallGoesBackToTheInstallItCameFrom(t *testing.T) {
	f, m := offeringOpenCode(t, 120, 40)
	m, _ = choose(t, m, "Install")
	back, _ := press(t, m, "esc")
	if len(f.selected) != 0 || back.(Model).screen != menuScreen {
		t.Errorf("esc on the question selected %v", f.selected)
	}
	plan, cmd := press(t, m, "enter")
	back, _ = press(t, settle(t, plan, cmd), "n")
	hasAll(t, "declined", plain(back), "Target /u/.claude ● installed, current")

	f, m = offeringOpenCode(t, 120, 40)
	m, _ = choose(t, m, "Install")
	f.planErr = errors.New("no plan")
	plan, cmd = press(t, m, "enter")
	back, _ = press(t, settle(t, plan, cmd), "enter")
	hasAll(t, "failed plan", plain(back), "Target /u/.claude ● installed, current")

	f, m = offeringOpenCode(t, 120, 40)
	m, _ = choose(t, m, "Install")
	plan, cmd = press(t, m, "up", "enter")
	if hasAll(t, "same runtime", plain(settle(t, plan, cmd)), "Install Claude Code · /u/.claude"); len(f.selected) != 0 {
		t.Errorf("installing where the menu is selected %v", f.selected)
	}
}

func TestTheInstallResultFitsANarrowTerminal(t *testing.T) {
	_, m := offeringOpenCode(t, 40, 30)
	m, _ = choose(t, m, "Install")
	plan, cmd := press(t, m, "enter")
	done, cmd := press(t, settle(t, plan, cmd), "y")
	view := plain(settle(t, done, cmd))
	hasAll(t, "narrow result", view, "Install OpenCode", "✓ Install finished")
	for _, l := range strings.Split(view, "\n") {
		if len([]rune(l)) > 40 {
			t.Errorf("a line is wider than the terminal: %q", l)
		}
	}
}

func TestInstallSaysWhyOpenCodeIsNotOffered(t *testing.T) {
	f, m := offeringOpenCode(t, 120, 40)
	f.other.Problem, f.other.Command = "OpenCode 2.5.3 is older than 2.6.0, the oldest version Bushi supports", "npm install -g @opencode/cli@latest"
	m, cmd := choose(t, m, "Install")
	hasAll(t, "refused", plain(settle(t, m, cmd)), "Install Claude Code · /u/.claude", "● OpenCode is not offered: 2.5.3 is older than 2.6.0, the oldest version Bushi supports.",
		"To add it, run this, then Install again:", "npm install -g @opencode/cli@latest", "Proceed with this install? [y/N]")
}

func TestInstallOnAnUnusableOpenCodeOffersClaudeCodeAlone(t *testing.T) {
	usable := ops.Status{ConfigDir: "/u/opencode", ShellDir: "/u/opencode", Runtime: "opencode", RuntimeVersion: "2.6.7", Installed: true, Current: true}
	old := usable
	old.RuntimeVersion, old.RuntimeProblem = "2.5.9", "OpenCode 2.5.9 is older than 2.6.0, the oldest version Bushi supports"
	f := &fakeOps{status: old, other: ops.InstallTarget{Candidate: ops.Candidate{Dir: "/u/.claude", Runtime: "claude-code", Shell: true}}}
	f.selectStatus = map[string]ops.Status{"/u/opencode": old, "/u/.claude": {ConfigDir: "/u/.claude", ShellDir: "/u/.claude", Runtime: "claude-code"}}
	m, _ := New(f).Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	hasAll(t, "home", plain(m), "Install Bushi for Claude Code; this OpenCode cannot take it")
	plan, cmd := choose(t, m, "Install")
	plan = settle(t, plan, cmd)
	hasAll(t, "plan", plain(plan), "Install Claude Code · /u/.claude", "● OpenCode is not offered: 2.5.9 is older than 2.6.0, the oldest version Bushi supports.",
		"To add it, run this, then Install again:", "npm install -g @opencode/cli@latest", "Proceed with this install? [y/N]")
	back, _ := press(t, plan, "n")
	hasAll(t, "declined", plain(back), "Target /u/opencode")

	f.status = usable
	again, cmd := choose(t, back, "Install")
	if cmd != nil {
		t.Error("Install planned before the runtime was chosen")
	}
	hasAll(t, "OpenCode updated with the menu open", plain(again), "Install Bushi for", "OpenCode /u/opencode ● installed, current · repairs it")
}

func TestTheInstallQuestionFitsShortTerminals(t *testing.T) {
	for _, size := range [][2]int{{80, 24}, {60, 20}, {40, 15}} {
		_, m := offeringOpenCode(t, size[0], size[1])
		m, _ = choose(t, m, "Install")
		view := plain(m)
		fits := strings.Count(view, "\n") < size[1]
		for _, l := range strings.Split(view, "\n") {
			fits = fits && len([]rune(l)) <= size[0]
		}
		if !fits || !strings.HasSuffix(strings.TrimSpace(view), "esc back") {
			t.Errorf("%v: the question does not fit:\n%s", size, view)
		}
		hasAll(t, "short", view, "Claude Code", "installed, current", "▸ OpenCode", "2.6.7", "experimental")
	}
}
