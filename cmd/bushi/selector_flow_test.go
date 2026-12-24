package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/pavp/bushi/internal/tui"
)

// wideView renders m at the artboard's width, where the selector's intro fits on one line.
func wideView(m tea.Model) string {
	m, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 50})
	return ansi.Strip(m.View().Content)
}

// pressKeys sends each key in turn and returns the last command.
func pressKeys(m tea.Model, keys ...string) (tea.Model, tea.Cmd) {
	var cmd tea.Cmd
	for _, k := range keys {
		var msg tea.KeyPressMsg
		switch k {
		case "down":
			msg = tea.KeyPressMsg{Code: tea.KeyDown}
		case "up":
			msg = tea.KeyPressMsg{Code: tea.KeyUp}
		case "enter":
			msg = tea.KeyPressMsg{Code: tea.KeyEnter}
		case "esc":
			msg = tea.KeyPressMsg{Code: tea.KeyEscape}
		default:
			msg = tea.KeyPressMsg{Code: rune(k[0]), Text: k}
		}
		m, cmd = m.Update(msg)
	}
	return m, cmd
}

// runCmds feeds every message cmd produces back to m until none is left, dropping the spinner's ticks.
func runCmds(m tea.Model, cmd tea.Cmd) tea.Model {
	queue := []tea.Cmd{cmd}
	for len(queue) > 0 {
		c := queue[0]
		queue = queue[1:]
		if c == nil {
			continue
		}
		switch msg := c().(type) {
		case nil, tea.QuitMsg:
		case tea.BatchMsg:
			queue = append(queue, msg...)
		default:
			if fmt.Sprintf("%T", msg) == "tui.tickMsg" {
				continue
			}
			var next tea.Cmd
			m, next = m.Update(msg)
			queue = append(queue, next)
		}
	}
	return m
}

// cursorTo moves the menu's cursor onto item.
func cursorTo(t *testing.T, m tea.Model, item string) tea.Model {
	t.Helper()
	m, _ = pressKeys(m, "up", "up", "up", "up", "up", "up", "up", "up")
	for range 8 {
		for _, l := range strings.Split(wideView(m), "\n") {
			if strings.Contains(l, "▸ "+item) {
				return m
			}
		}
		m, _ = pressKeys(m, "down")
	}
	t.Fatalf("the menu has no %s:\n%s", item, wideView(m))
	return m
}

// threeRecorded installs Bushi in ~/.claude-bushi, ~/.claude-gone and ~/.claude-work, then removes ~/.claude-gone.
func threeRecorded(t *testing.T) (home, def, other, gone, work string) {
	t.Helper()
	home, def, other = installHome(t)
	gone, work = filepath.Join(home, ".claude-gone"), filepath.Join(home, ".claude-work")
	for _, d := range []string{other, gone, work} {
		installInto(t, d)
	}
	if err := os.RemoveAll(gone); err != nil {
		t.Fatal(err)
	}
	return
}

func TestTheSelectorShowsTheArtboardsTextsForRealInstalls(t *testing.T) {
	threeRecorded(t)
	v := wideView(tui.New(operations))
	at := 0
	for _, want := range []string{"Choose an install",
		"3 installs recorded in ~/.bushi/installs.json. This shell uses ~/.claude for Claude Code.",
		"this bushi",
		"▸ ~/.claude-bushi", "● installed, current",
		"~/.claude-work", "● installed, current",
		"without Bushi",
		"~/.claude ", "not installed · this shell · install here",
		"~/.claude-gone", "○ directory missing; doctor can prune it",
		"u upgrades this bushi and refreshes its installs. Installs of another bushi are never changed.",
		"↑/↓ move • enter open • u refresh installs • q quit"} {
		i := strings.Index(v[at:], want)
		if i < 0 {
			t.Fatalf("the selector lacks %q after the previous text:\n%s", want, v)
		}
		at += i + len(want)
	}
}

func TestEnterOnAMissingInstallStaysOnTheSelectorAndQOrEscQuits(t *testing.T) {
	threeRecorded(t)
	m, _ := pressKeys(tui.New(operations), "down", "down", "down", "enter")
	if _, set := os.LookupEnv("CLAUDE_CONFIG_DIR"); set || !strings.Contains(wideView(m), "Choose an install") {
		t.Fatalf("enter on the missing install moved on: CLAUDE_CONFIG_DIR set %v\n%s", set, wideView(m))
	}
	for _, k := range []string{"q", "esc"} {
		_, cmd := pressKeys(tui.New(operations), k)
		if cmd == nil {
			t.Fatalf("%s does not quit", k)
		}
		if _, ok := cmd().(tea.QuitMsg); !ok {
			t.Errorf("%s does not quit", k)
		}
	}
}

func TestSwitchInstallMovesEveryActionToTheChosenInstall(t *testing.T) {
	_, _, other, _, work := threeRecorded(t)
	m, _ := pressKeys(tui.New(operations), "down", "enter")
	if got := os.Getenv("CLAUDE_CONFIG_DIR"); got != work {
		t.Fatalf("CLAUDE_CONFIG_DIR=%q, want %s", got, work)
	}
	v := wideView(m)
	for _, want := range []string{"~/.claude-work  ● installed, current", "this shell uses ~/.claude;", "Switch install  3 installs recorded; choose another"} {
		if !strings.Contains(v, want) {
			t.Fatalf("the menu on ~/.claude-work lacks %q:\n%s", want, v)
		}
	}
	if s, _ := operations.Status(); s.ConfigDir != work {
		t.Fatalf("Status targets %s, want %s", s.ConfigDir, work)
	}

	m = cursorTo(t, m, "Switch install")
	m, _ = pressKeys(m, "enter")
	if v = wideView(m); !strings.Contains(v, "▸ ~/.claude-work") || !strings.Contains(v, "esc back") {
		t.Fatalf("the selector from the menu does not start on the current install:\n%s", v)
	}
	m, _ = pressKeys(m, "down", "enter")
	if e, set := os.LookupEnv("CLAUDE_CONFIG_DIR"); set {
		t.Fatalf("CLAUDE_CONFIG_DIR=%q after choosing the shell's default dir; want it unset", e)
	}
	if v = wideView(m); !strings.Contains(v, "~/.claude  ● not installed") || !strings.Contains(v, "Install Bushi in ~/.claude") || strings.Contains(v, "this shell uses") {
		t.Fatalf("the menu on the shell's default dir:\n%s", v)
	}

	m = cursorTo(t, m, "Switch install")
	m, _ = pressKeys(m, "enter")
	m, _ = pressKeys(m, "up", "up", "up", "up", "enter")
	if got := os.Getenv("CLAUDE_CONFIG_DIR"); got != other {
		t.Fatalf("CLAUDE_CONFIG_DIR=%q, want %s", got, other)
	}
	t.Setenv("PATH", "/usr/bin:/bin")
	m = cursorTo(t, m, "Uninstall")
	m, _ = pressKeys(m, "enter")
	m, cmd := pressKeys(m, "enter")
	m = runCmds(m, cmd)
	if !strings.Contains(wideView(m), "Proceed with this uninstall?") {
		t.Fatalf("the uninstall plan asks no confirmation:\n%s", wideView(m))
	}
	m, cmd = pressKeys(m, "y")
	runCmds(m, cmd)
	s, _ := operations.Status()
	for _, c := range s.Candidates {
		if c.Dir == work && !c.Installed {
			t.Errorf("uninstalling %s removed the install in %s", other, work)
		}
		if c.Dir == other && c.Installed {
			t.Errorf("%s is still installed after its uninstall", other)
		}
	}
}

func TestUpgradeFromTheSelectorNamesTheInstallsItRefreshes(t *testing.T) {
	threeRecorded(t)
	m, _ := pressKeys(tui.New(operations), "enter")
	if v := wideView(m); !strings.Contains(v, "Upgrade         Update the binary, then this bushi's 2 installs") {
		t.Fatalf("the menu does not offer Upgrade for this bushi's two installs:\n%s", v)
	}
	m = cursorTo(t, m, "Switch install")
	m, _ = pressKeys(m, "enter", "u")
	if v := wideView(m); !strings.Contains(v, "Upgrade bushi") || !strings.Contains(v, "Refreshes   ~/.claude-bushi, ~/.claude-work") || strings.Contains(v, "Skips") {
		t.Errorf("the Upgrade screen does not name the installs it refreshes:\n%s", v)
	}
}

func TestSwitchInstallWaitsForASupersededDoctorCheck(t *testing.T) {
	threeRecorded(t)
	m, _ := pressKeys(tui.New(operations), "enter")
	m = cursorTo(t, m, "Doctor")
	// The first check is never answered; o replaces it with an offline one that is.
	m, _ = pressKeys(m, "enter")
	m, second := pressKeys(m, "o")
	m = runCmds(m, second)
	m, _ = pressKeys(m, "esc")
	m = cursorTo(t, m, "Switch install")
	m, _ = pressKeys(m, "enter")
	if v := wideView(m); strings.Contains(v, "Choose an install") {
		t.Errorf("Switch install opened while the replaced doctor check still runs:\n%s", v)
	}
}
