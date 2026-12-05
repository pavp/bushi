package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/pavp/bushi/internal/install"
	"github.com/pavp/bushi/internal/ops"
)

func showLog(m tea.Model) tea.Model {
	m, _ = m.Update(key("l"))
	return m
}

// planOps prints the given plan lines from every install, dry run or not.
func planOps(lines ...string) *fakeOps {
	print := func(o install.Options) {
		for _, l := range lines {
			fmt.Fprintln(o.Out, l)
		}
	}
	return &fakeOps{status: ops.Status{ConfigDir: "/c"}, installOut: print, install: func(o install.Options) error { print(o); return nil }}
}

func installPlan(t *testing.T, f *fakeOps, w, h int) tea.Model {
	t.Helper()
	m, _ := New(f).Update(tea.WindowSizeMsg{Width: w, Height: h})
	m, cmd := choose(t, m, "Install")
	return settle(t, m, cmd)
}

func assertLines(t *testing.T, name, view string, present, absent []string) {
	t.Helper()
	for _, p := range present {
		if !strings.Contains(view, p) {
			t.Errorf("%s lacks %q:\n%s", name, p, view)
		}
	}
	for _, a := range absent {
		if strings.Contains(view, a) {
			t.Errorf("%s shows %q:\n%s", name, a, view)
		}
	}
}

var mixedPlan = []string{
	"warning: an instructions file loads alongside Bushi's",
	"create           agent.bushi-writer           /c/agents/bushi-writer.md",
	"update           agent.bushi-verifier         /c/agents/bushi-verifier.md",
	"update           settings.hooks.SessionStart  /c/settings.json",
	"create           settings.outputStyle         /c/settings.json",
	"unchanged        skill.bushi-evidence         /c/skills/bushi-evidence/SKILL.md",
	"retire           skill.bushi-old              /c/skills/bushi-old/SKILL.md",
}

func TestTheInstallConfirmationSummarizesThePlanAndLShowsIt(t *testing.T) {
	m := installPlan(t, planOps(mixedPlan...), 80, 24)
	assertLines(t, "summary", plain(m), []string{
		"Dry run: 1 to create, 2 to update, 1 to remove in /c.",
		"update   agents/bushi-verifier.md", "update   settings.json", "remove   skills/bushi-old/SKILL.md",
		"● an instructions file loads alongside Bushi's", "Proceed with this install? [y/N]",
		"y proceed • l plan • any other key cancels",
	}, []string{"bushi-writer.md", "bushi-evidence", "agent.bushi-verifier"})
	m = showLog(m)
	assertLines(t, "plan", plain(m), []string{"agent.bushi-verifier", "unchanged", "y proceed • l summary • any other key cancels"}, nil)
	if m.(Model).screen != confirmScreen {
		t.Fatalf("l left the confirmation")
	}
	m = showLog(m)
	assertLines(t, "summary again", plain(m), []string{"Dry run: 1 to create"}, []string{"agent.bushi-verifier"})
	m, _ = m.Update(key("x"))
	if m.(Model).screen != menuScreen {
		t.Errorf("another key did not cancel:\n%s", plain(m))
	}
}

func TestTheSummaryFitsShortTerminalsWithTheQuestionAndFooterLast(t *testing.T) {
	plan := append([]string{}, mixedPlan...)
	for i := range 12 {
		plan = append(plan, fmt.Sprintf("update  skill.s%02d  /c/skills/s%02d/SKILL.md", i, i))
	}
	for _, size := range [][2]int{{40, 15}, {40, 10}, {60, 20}} {
		w, h := size[0], size[1]
		v := plain(installPlan(t, planOps(plan...), w, h))
		lines := strings.Split(v, "\n")
		if len(lines) > h {
			t.Errorf("%dx%d: %d lines:\n%s", w, h, len(lines), v)
		}
		for _, l := range lines {
			if len([]rune(strings.TrimRight(l, " "))) > w {
				t.Errorf("%dx%d: a line wider than the screen: %q", w, h, l)
			}
		}
		if !strings.Contains(v, "Proceed with this install? [y/N]") || !strings.Contains(lines[len(lines)-1], "cancels") {
			t.Errorf("%dx%d: the question or the footer is gone:\n%s", w, h, v)
		}
	}
}

func TestTheInstallResultSaysWhatChangedAndLShowsTheLog(t *testing.T) {
	var many []string
	for i := range 12 {
		many = append(many, fmt.Sprintf("update  skill.s%02d  /c/skills/s%02d/SKILL.md", i, i))
	}
	var first []string
	for i := range 41 {
		first = append(first, fmt.Sprintf("create  file.f%02d  /c/f%02d.md", i, i))
	}
	for _, c := range []struct {
		name            string
		plan            []string
		present, absent []string
	}{
		{"first install", first, []string{"✓ Install finished in", "41 files created in /c."}, []string{"f00.md", "more"}},
		{"two updated", []string{"update  agent.a  /c/agents/a.md", "update  settings.x  /c/settings.json", "unchanged  agent.b  /c/agents/b.md"},
			[]string{"2 files updated in /c.", "updated  agents/a.md", "updated  settings.json"}, []string{"agents/b.md"}},
		{"nothing changed", []string{"unchanged  agent.a  /c/agents/a.md"}, []string{"Nothing changed: /c was already current."}, []string{"agents/a.md"}},
		{"twelve updated", many, []string{"12 files updated in /c.", "skills/s07/SKILL.md", "… 4 more"}, []string{"skills/s08/SKILL.md"}},
	} {
		m := installPlan(t, planOps(c.plan...), 80, 30)
		m, cmd := m.Update(key("y"))
		m = settle(t, m, cmd)
		assertLines(t, c.name, plain(m), append(c.present, "enter back to the menu • l log"), c.absent)
		m = showLog(m)
		assertLines(t, c.name+" log", plain(m), []string{strings.Fields(c.plan[len(c.plan)-1])[1], "enter back to the menu • l summary"}, nil)
		m, _ = m.Update(key("enter"))
		if m.(Model).screen != menuScreen || m.(Model).showLog {
			t.Errorf("%s: enter did not return to the menu with the summary reset", c.name)
		}
	}
}

func TestTheUninstallConfirmationCountsAndNamesOnlyTheUpdatedFiles(t *testing.T) {
	f := &fakeOps{status: ops.Status{ConfigDir: "/c"}, uninstallOut: func(o install.Options) {
		for _, l := range []string{
			"remove           agent.bushi-writer           /c/agents/bushi-writer.md",
			"remove           skill.bushi-evidence         /c/skills/bushi-evidence/SKILL.md",
			"remove           settings.outputStyle         /c/settings.json",
			"restore          settings.permissions.mode    /c/settings.json",
			"keep             skill.mine                   /c/skills/mine/SKILL.md",
			"remove           bushi                        /c/bushi (the whole directory: manifest.json)",
		} {
			fmt.Fprintln(o.Out, l)
		}
	}}
	m, _ := New(f).Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m, _ = choose(t, m, "Uninstall")
	m, cmd := m.Update(key("enter"))
	m = settle(t, m, cmd)
	assertLines(t, "uninstall summary", plain(m), []string{
		"Dry run: 2 files to remove, 1 to update in /c.", "update   settings.json",
		"Proceed with this uninstall? [y/N]", "y proceed • l plan • any other key cancels",
	}, []string{"bushi-writer.md", "skills/mine", "whole directory"})
	assertLines(t, "uninstall plan", plain(showLog(m)), []string{"/c/bushi (the whole dir", "skill.mine"}, nil)
}

func TestTheModelsResultShowsTheChangesAndHidesTheLogUntilL(t *testing.T) {
	for _, size := range [][2]int{{40, 15}, {110, 40}} {
		m := modelsResult(t, size[0], size[1], 3, nil)
		name := fmt.Sprintf("%dx%d", size[0], size[1])
		assertLines(t, name, plain(m), []string{"✓ Models updated in", "bushi-writer", "→", "0 files updated", "l log"}, []string{"line 000", "staged"})
		assertLines(t, name+" log", plain(showLog(m)), []string{"line 002", "l summary"}, nil)
	}
}
