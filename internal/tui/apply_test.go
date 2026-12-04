package tui

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/pavp/bushi/internal/config"
	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/install"
)

// stagedTwo stages opus for the writer and a reset of the verifier.
func stagedTwo(t *testing.T, f *fakeOps) tea.Model {
	t.Helper()
	m := pick(t, models(t, f, "bushi-writer"), "opus")
	m, _ = press(t, m, "down", "down", "r")
	return m
}

var twoChanges = []install.AgentChange{
	{Name: "bushi-writer", Override: config.AgentOverride{Model: "opus", Effort: "high"}},
	{Name: "bushi-verifier"},
}

// wideStagedTwo is stagedTwo on a 120-column terminal with the config dir /c.
func wideStagedTwo(t *testing.T, f *fakeOps) tea.Model {
	t.Helper()
	f.status.ConfigDir = "/c"
	m, _ := stagedTwo(t, f).Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	return m
}

func TestSaveRunsOneDryRunThenOneInstallWithEveryStagedChange(t *testing.T) {
	f := modelsFake()
	m, cmd := wideStagedTwo(t, f).Update(key("s"))
	m = settle(t, m, cmd)
	if len(f.installs) != 1 || !f.installs[0].DryRun || !slices.Equal(f.installs[0].Agents, twoChanges) {
		t.Fatalf("first call %+v, want a dry run with %+v", f.installs, twoChanges)
	}
	view := plain(m)
	for _, want := range []string{
		"Models  /c", "2 changes staged",
		"\n   Save changes\n   ╭",
		"│ bushi-writer    session model  →  opus · high",
		"│ bushi-verifier  opus · high  →  session model",
		"╯\n   Dry run: 0 files to update, 0 to remove in /c.\n   Save these changes? [y/N]\n",
		"y save • any other key goes back to the table",
	} {
		if !strings.Contains(view, want) {
			t.Errorf("the save confirmation lacks %q:\n%s", want, view)
		}
	}
	for _, gone := range []string{"would write agents/bushi-writer.md", "y proceed", "any other key cancels"} {
		if strings.Contains(view, gone) {
			t.Errorf("the save confirmation shows %q:\n%s", gone, view)
		}
	}
	m, cmd = m.Update(key("y"))
	m = settle(t, m, cmd)
	if len(f.installs) != 2 || f.installs[1].DryRun || !slices.Equal(f.installs[1].Agents, twoChanges) {
		t.Fatalf("second call %+v, want a real run with the same changes", f.installs[1:])
	}
	view = plain(m)
	for _, s := range []string{"✓ Models updated in 0 s", "Restart open Claude Code sessions so they load the new agent models.", "enter back to Models • esc home"} {
		if !strings.Contains(view, s) {
			t.Errorf("result lacks %q:\n%s", s, view)
		}
	}
	if m, _ = m.Update(key("enter")); m.(Model).screen != agentsScreen || len(m.(Model).staged) != 0 {
		t.Errorf("enter after saving: screen %v, staged %v; want a fresh table", m.(Model).screen, m.(Model).staged)
	}
}

func TestSaveWithNothingStagedRunsNothing(t *testing.T) {
	f := modelsFake()
	m, cmd := models(t, f, "bushi-writer").Update(key("s"))
	if cmd != nil || len(f.installs) != 0 || !strings.Contains(plain(m), "nothing to save yet") {
		t.Errorf("s with nothing staged: %d calls:\n%s", len(f.installs), plain(m))
	}
}

func TestDecliningKeepsTheChangesAndAFailedPlanSavesNothing(t *testing.T) {
	for _, answer := range []string{"n", "esc", "enter", "up", "j", "g"} {
		f := modelsFake()
		m, cmd := stagedTwo(t, f).Update(key("s"))
		m, _ = press(t, settle(t, m, cmd), answer)
		if len(f.installs) != 1 || m.(Model).screen != agentsScreen || len(m.(Model).changes()) != 2 {
			t.Errorf("%s: %d calls, screen %v, %d staged; want only the dry run and the table with both changes", answer, len(f.installs), m.(Model).screen, len(m.(Model).changes()))
		}
	}
	f := modelsFake()
	f.planErr = errors.New(`bushi-writer: model "opus" needs an effort`)
	m, cmd := stagedTwo(t, f).Update(key("s"))
	view := settle(t, m, cmd).View().Content
	if strings.Contains(view, "Save these changes") || !strings.Contains(view, "needs an effort") || len(f.installs) != 1 {
		t.Errorf("failed plan asked or ran again:\n%s", view)
	}
}

func TestLeavingWithStagedChangesAsksToSaveDiscardOrStay(t *testing.T) {
	for _, leave := range []string{"esc", "q"} {
		f := modelsFake()
		m, cmd := wideStagedTwo(t, f).Update(key(leave))
		view := plain(m)
		for _, want := range []string{
			"Models  /c", "2 changes staged",
			"\n   Save 2 changes before leaving?\n   ╭",
			"│ bushi-writer    session model  →  opus · high",
			"│ bushi-verifier  opus · high  →  session model",
			"s save • d discard and leave • esc stay",
		} {
			if !strings.Contains(view, want) {
				t.Errorf("%s: the leave prompt lacks %q:\n%s", leave, want, view)
			}
		}
		for _, gone := range []string{"Every override is valid", "Saving rewrites", "✗", "●"} {
			if strings.Contains(view, gone) {
				t.Errorf("%s: the leave prompt shows %q with no problem to report:\n%s", leave, gone, view)
			}
		}
		if cmd != nil || len(f.installs) != 0 {
			t.Errorf("%s: the leave prompt ran install %d times", leave, len(f.installs))
		}
		if stay, _ := m.Update(key("esc")); stay.(Model).screen != agentsScreen || len(stay.(Model).changes()) != 2 {
			t.Errorf("%s then esc: screen %v, %d staged; want the table with both changes", leave, stay.(Model).screen, len(stay.(Model).changes()))
		}
		if gone, _ := m.Update(key("d")); gone.(Model).screen != menuScreen || len(gone.(Model).staged) != 0 || len(f.installs) != 0 {
			t.Errorf("%s then d: screen %v, staged %v, %d installs; want the menu with nothing saved", leave, gone.(Model).screen, gone.(Model).staged, len(f.installs))
		}
	}
	m, _ := models(t, modelsFake(), "bushi-writer").Update(tea.WindowSizeMsg{Width: 120, Height: 40})
	m = pick(t, m, "claude-haiku-4-5")
	m, _ = press(t, m, "right")
	mm := m.(Model)
	mm.staged["bushi-writer"] = config.AgentOverride{Model: "claude-haiku-4-5", Effort: "low"}
	m, _ = mm.Update(key("esc"))
	if v := plain(m); !strings.Contains(v, "╯\n   ● bushi-writer: model \"claude-haiku-4-5\" does not support effort") || !strings.Contains(v, "Save 1 change before leaving?") {
		t.Errorf("the leave prompt does not show the catalog warning below the changes:\n%s", v)
	}
}

func TestSavingFromTheLeavePromptEndsOnTheMenu(t *testing.T) {
	f := modelsFake()
	m, _ := press(t, stagedTwo(t, f), "esc")
	m, cmd := m.Update(key("s"))
	m, cmd = settle(t, m, cmd).Update(key("y"))
	m = settle(t, m, cmd)
	if len(f.installs) != 2 || !f.installs[0].DryRun || f.installs[1].DryRun || !slices.Equal(f.installs[1].Agents, twoChanges) {
		t.Fatalf("calls %+v, want a dry run then a real run with both changes", f.installs)
	}
	if v := plain(m); !strings.Contains(v, "enter back to the menu") || strings.Contains(v, "back to Models") {
		t.Errorf("result after saving on the way out does not lead to the menu:\n%s", v)
	}
	if m, _ = m.Update(key("enter")); m.(Model).screen != menuScreen {
		t.Errorf("enter after saving on the way out: screen %v, want the menu", m.(Model).screen)
	}
	m, _ = press(t, stagedTwo(t, modelsFake()), "esc")
	m, cmd = m.Update(key("s"))
	m, _ = press(t, settle(t, m, cmd), "n")
	if m.(Model).screen != agentsScreen || len(m.(Model).changes()) != 2 {
		t.Errorf("declining the save on the way out: screen %v, %d staged; want the table with both changes", m.(Model).screen, len(m.(Model).changes()))
	}
}

func TestTheSaveConfirmationCountsTheFilesThePlanWritesAndRemoves(t *testing.T) {
	m, cmd := wideStagedTwo(t, modelsFake()).Update(key("s"))
	mm := settle(t, m, cmd).(Model)
	mm.lines = []string{
		"warning: bushi-writer: model \"x\" is not in the catalog",
		"update           agent.bushi-writer           /c/agents/bushi-writer.md",
		"create           agent.bushi-new              /c/agents/bushi-new.md",
		"missing          agent.bushi-gone             /c/agents/bushi-gone.md",
		"overwrite        settings.permissions.mode    /c/settings.json",
		"update           settings.hooks.Stop          /c/settings.json",
		"unchanged        agent.bushi-explorer         /c/agents/bushi-explorer.md",
		"modified         agent.bushi-verifier         /c/agents/bushi-verifier.md",
		"foreign          settings.model               /c/settings.json",
		"seed-skipped     settings.statusLine          /c/settings.json",
		"retired-gone     agent.bushi-old              /c/agents/bushi-old.md",
		"retired-modified agent.bushi-kept             /c/agents/bushi-kept.md",
		"retire           agent.bushi-retired          /c/agents/bushi-retired.md",
		"retire           engram                       opted out; the engram binary stays",
	}
	v := plain(mm)
	if !strings.Contains(v, "Dry run: 4 files to update, 1 to remove in /c.") {
		t.Errorf("the plan's counts are wrong:\n%s", v)
	}
	if !strings.Contains(v, "warning: bushi-writer: model \"x\" is not in the catalog") {
		t.Errorf("the save confirmation hides the plan's warning:\n%s", v)
	}
	mm.lines = mm.lines[1:2]
	if v := plain(mm); !strings.Contains(v, "Dry run: 1 file to update, 0 to remove in /c.") || strings.Contains(v, "warning") {
		t.Errorf("one file to update:\n%s", v)
	}
}

func TestLeavingWithNothingStagedLeavesAtOnce(t *testing.T) {
	for _, leave := range []string{"esc", "q"} {
		if m, _ := press(t, models(t, modelsFake(), "bushi-writer"), leave); m.(Model).screen != menuScreen {
			t.Errorf("%s with nothing staged: screen %v, want the menu", leave, m.(Model).screen)
		}
	}
}

func TestTheLeavePromptAndTheSaveConfirmationKeepTheNewValueOnASixtyColumnScreen(t *testing.T) {
	f := modelsFake()
	f.models.Catalog = append(f.models.Catalog, content.Model{ID: "claude-sonnet-5-5", Efforts: content.EffortLevels})
	m, _ := models(t, f, "bushi-writer").Update(tea.WindowSizeMsg{Width: 60, Height: 20})
	m = pick(t, m, "claude-sonnet-5-5")
	m, _ = press(t, m, "down", "right", "down", "r", "esc")
	view := plain(m)
	m, cmd := m.Update(key("s"))
	for name, v := range map[string]string{"leave prompt": view, "save confirmation": plain(settle(t, m, cmd))} {
		for _, want := range []string{"claude-sonnet-5-5 · high", "session model · medium", "→  session model"} {
			if !strings.Contains(v, want) {
				t.Errorf("%s lacks %q:\n%s", name, want, v)
			}
		}
		for _, l := range strings.Split(v, "\n") {
			if lipgloss.Width(l) > 60 {
				t.Errorf("%s: a %d-column line: %q", name, lipgloss.Width(l), l)
			}
		}
	}
}

// shortStaged stages one or two changes in the config dir /home/user/.claude-bushi on a terminal of the given size.
func shortStaged(t *testing.T, two bool, width, height int) tea.Model {
	t.Helper()
	f := modelsFake()
	f.status.ConfigDir = "/home/user/.claude-bushi"
	m := pick(t, models(t, f, "bushi-writer"), "opus")
	if two {
		m = stagedTwo(t, f)
	}
	m, _ = m.Update(tea.WindowSizeMsg{Width: width, Height: height})
	return m
}

func TestTheLeavePromptAndTheSaveConfirmationKeepTheirLayoutOnWideAndMediumTerminals(t *testing.T) {
	for _, c := range []struct {
		width, height int
		key, want     string
	}{
		{110, 40, "esc", "\n   Models  /home/user/.claude-bushi                                                    2 changes staged\n   \n   Save 2 changes before leaving?\n   ╭──────────────────────────────────────────────────────────────────────────────────────────────────╮\n   │ bushi-writer    session model  →  opus · high                                                    │\n   │ bushi-verifier  opus · high  →  session model                                                    │\n   ╰──────────────────────────────────────────────────────────────────────────────────────────────────╯\n   \n   ────────────────────────────────────────────────────────────────────────────────────────────────────\n   s save • d discard and leave • esc stay"},
		{110, 40, "s", "\n   Models  /home/user/.claude-bushi                                                    2 changes staged\n   \n   Save changes\n   ╭──────────────────────────────────────────────────────────────────────────────────────────────────╮\n   │ bushi-writer    session model  →  opus · high                                                    │\n   │ bushi-verifier  opus · high  →  session model                                                    │\n   ╰──────────────────────────────────────────────────────────────────────────────────────────────────╯\n   Dry run: 0 files to update, 0 to remove in /home/user/.claude-bushi.\n   Save these changes? [y/N]\n   \n   ────────────────────────────────────────────────────────────────────────────────────────────────────\n   y save • any other key goes back to the table"},
		{60, 20, "esc", "\n   Models  /home/user/.claude-bushi      2 changes staged\n   \n   Save 2 changes before leaving?\n   ╭────────────────────────────────────────────────────╮\n   │ bushi-writer    session model  →  opus · high      │\n   │ bushi-verifier  opus · high  →  session model      │\n   ╰────────────────────────────────────────────────────╯\n   \n   ──────────────────────────────────────────────────────\n   s save • d discard and leave • esc stay"},
		{60, 20, "s", "\n   Models  /home/user/.claude-bushi      2 changes staged\n   \n   Save changes\n   ╭────────────────────────────────────────────────────╮\n   │ bushi-writer    session model  →  opus · high      │\n   │ bushi-verifier  opus · high  →  session model      │\n   ╰────────────────────────────────────────────────────╯\n   Dry run: 0 files to update, 0 to remove in\n   /home/user/.claude-bushi.                 \n   Save these changes? [y/N]\n   \n   ──────────────────────────────────────────────────────\n   y save • any other key goes back to the table"},
	} {
		m, cmd := shortStaged(t, true, c.width, c.height).Update(key(c.key))
		if got := plain(settle(t, m, cmd)); got != c.want {
			t.Errorf("%dx%d %s:\n%s\nwant:\n%s", c.width, c.height, c.key, got, c.want)
		}
	}
}

func TestTheLeavePromptAndTheSaveConfirmationKeepTheirFooterOnShortTerminals(t *testing.T) {
	screens := map[string][]string{
		"esc": {"Save", "before leaving?", "s save", "d discard and leave", "esc stay"},
		"s":   {"Save these changes? [y/N]", "y save", "any other key goes back to the table"},
	}
	for _, size := range [][2]int{{40, 15}, {40, 10}} {
		for _, two := range []bool{false, true} {
			for leave, want := range screens {
				m, cmd := shortStaged(t, two, size[0], size[1]).Update(key(leave))
				v := plain(settle(t, m, cmd))
				name := fmt.Sprintf("%dx%d, two changes %v, %s", size[0], size[1], two, leave)
				lines := strings.Split(v, "\n")
				if len(lines) > size[1] {
					t.Errorf("%s: %d lines on a %d-line terminal:\n%s", name, len(lines), size[1], v)
				}
				for _, l := range lines {
					if lipgloss.Width(l) > size[0] {
						t.Errorf("%s: a %d-column line: %q", name, lipgloss.Width(l), l)
					}
				}
				for _, w := range want {
					if !strings.Contains(v, w) {
						t.Errorf("%s: lacks %q:\n%s", name, w, v)
					}
				}
				// The footer's rule and keys are the last lines on screen.
				tail := strings.Join(lines[max(len(lines)-3, 0):], "\n")
				if last := want[len(want)-1]; !strings.HasSuffix(strings.TrimRight(v, " "), last) || !strings.Contains(tail, "──") || !strings.Contains(tail, want[len(want)-2]) {
					t.Errorf("%s: the footer is not the last lines:\n%s", name, v)
				}
			}
		}
	}
}

func TestACutChangesPanelCountsTheChangesItHides(t *testing.T) {
	m, cmd := shortStaged(t, true, 40, 15).Update(key("s"))
	if v := plain(settle(t, m, cmd)); !strings.Contains(v, "│ … 2 more") {
		t.Errorf("the cut panel does not count the hidden changes:\n%s", v)
	}
	m, _ = shortStaged(t, true, 40, 15).Update(key("esc"))
	if v := plain(m); strings.Contains(v, "more") || !strings.Contains(v, "→  session model") {
		t.Errorf("the leave prompt cut a panel that fits once the blank lines go:\n%s", v)
	}
}
