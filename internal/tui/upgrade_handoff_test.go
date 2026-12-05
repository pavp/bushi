package tui

import (
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/pavp/bushi/internal/ops"
)

// converge stands in for the replaced binary's converge: it prints log, then returns u and err.
func converge(u ops.Upgraded, err error, log ...string) func(io.Writer) (ops.Upgraded, error) {
	return func(w io.Writer) (ops.Upgraded, error) {
		for _, l := range log {
			fmt.Fprintln(w, l)
		}
		return u, err
	}
}

// afterUpgrade opens the replaced binary's menu at the given size and settles its run on the result.
func afterUpgrade(t *testing.T, f *fakeOps, c func(io.Writer) (ops.Upgraded, error), w, h int) tea.Model {
	t.Helper()
	var m tea.Model = AfterUpgrade(f, c)
	m, _ = m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	m = settle(t, m, m.Init())
	if m.(Model).screen != resultScreen {
		t.Fatalf("the run did not end on its result:\n%s", plain(m))
	}
	return m
}

func TestTheNewBinaryUpdatesTheInstallsOnTheRunScreen(t *testing.T) {
	t.Setenv("HOME", "/h")
	f := brewUpdate()
	c := converge(ops.Upgraded{From: "0.12.1", To: "0.13.0", Converged: []string{"/h/.claude", "/h/.claude-bushi"}, EngramFrom: "1.4.0", EngramTo: "1.5.0"}, nil,
		"upgraded bushi 0.12.1 -> 0.13.0", "upgraded engram 1.4.0 -> 1.5.0", "converged /h/.claude", "converged /h/.claude-bushi")
	var m tea.Model = AfterUpgrade(f, c)
	m, _ = m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	if m.(Model).screen != runScreen {
		t.Fatalf("the new binary did not open on the run screen:\n%s", plain(m))
	}
	assertLines(t, "run screen", plain(m), []string{"Upgrade  all installs", "Updating installs", "waits for the run to end"}, []string{"Upgrading"})
	m = settle(t, m, m.Init())
	if f.statusReads != 0 || len(f.selected) != 0 {
		t.Errorf("the menu read the install (%d) or selected %v before the result was left", f.statusReads, f.selected)
	}
	v := plain(m)
	assertLines(t, "result", v, []string{"Upgrade  all installs", "✓ Upgraded bushi 0.12.1 → 0.13.0", "2 installs updated: ~/.claude, ~/.claude-bushi",
		"engram 1.4.0 → 1.5.0", "Restart your Claude Code sessions: running ones keep the old hooks and engram.", "enter back to the menu • l log"},
		[]string{"converged /h/.claude", "✗"})
	if !strings.Contains(strings.Split(v, "\n")[3], "✓ Upgraded bushi 0.12.1 → 0.13.0") {
		t.Errorf("the status line is not first:\n%s", v)
	}
	assertLines(t, "log", plain(showLog(m)), []string{"✓ Upgraded bushi 0.12.1 → 0.13.0", "upgraded bushi 0.12.1 -> 0.13.0", "converged /h/.claude-bushi", "enter back to the menu • l summary"}, nil)
	m, _ = m.Update(key("enter"))
	if m.(Model).screen != menuScreen || f.statusReads == 0 {
		t.Fatalf("enter did not open the menu on a fresh status:\n%s", plain(m))
	}
	if got := m.(Model).items()[m.(Model).cursor]; got != "Install" {
		t.Errorf("cursor on %s, want the suggested Install", got)
	}
}

func TestTheNewBinaryReopensTheMenuUnderTheStartUpRules(t *testing.T) {
	f, _ := severalRecorded(t)
	m := afterUpgrade(t, f, converge(ops.Upgraded{From: "0.12.1", To: "0.13.0"}, nil), 120, 40)
	m, _ = m.Update(key("enter"))
	if m.(Model).screen != selectScreen || len(f.selected) != 0 {
		t.Errorf("screen %v, selected %v; want the selector over several installs, nothing chosen yet", m.(Model).screen, f.selected)
	}
}

func TestTheNewBinarysResultSaysWhatFailed(t *testing.T) {
	t.Setenv("HOME", "/h")
	restart := "Restart your Claude Code sessions: running ones keep the old hooks and engram."
	for _, c := range []struct {
		name            string
		upgraded        ops.Upgraded
		err             error
		present, absent []string
	}{
		{"one install failed", ops.Upgraded{From: "0.12.1", To: "0.13.0", Converged: []string{"/h/.claude"}, Failed: []ops.InstallFailure{{Dir: "/h/.claude-work", Err: errors.New("locked")}}, EngramFrom: "1.5.0", EngramTo: "1.5.0"}, nil,
			[]string{"✗ Upgraded bushi 0.12.1 → 0.13.0; 1 of 2 installs failed", "✗ ~/.claude-work: locked", "1 install updated: ~/.claude", restart}, []string{"engram 1.5.0", "✓"}},
		{"the installs could not be read", ops.Upgraded{From: "0.12.1", To: "0.13.0"}, errors.New("no global record"),
			[]string{"✗ Upgrade failed: no global record", "bushi 0.13.0 is installed; run bushi upgrade again to update the installs."}, []string{"stays at", "✓", restart}},
	} {
		t.Run(c.name, func(t *testing.T) {
			m := afterUpgrade(t, brewUpdate(), converge(c.upgraded, c.err, "upgraded bushi 0.12.1 -> 0.13.0"), 100, 30)
			assertLines(t, "result", plain(m), append(c.present, "Upgrade  all installs", "enter back to the menu • l log"), c.absent)
		})
	}
}

func TestTheNewBinarysResultFitsFortyByFifteen(t *testing.T) {
	t.Setenv("HOME", "/h")
	u := ops.Upgraded{From: "0.12.1", To: "0.13.0", Converged: []string{"/h/.claude", "/h/.claude-bushi"}, EngramFrom: "1.5.0", EngramTo: "1.5.0"}
	v := plain(afterUpgrade(t, brewUpdate(), converge(u, nil), 40, 15))
	want := []string{"Upgrade", "", "✓ Upgraded bushi 0.12.1 → 0.13.0", "2 installs updated", "Restart your Claude Code sessions:", "running ones keep the old hooks", "and engram."}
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
	if !strings.Contains(lines[len(lines)-1], "enter back to the menu • l log") {
		t.Errorf("the footer does not end the screen:\n%s", v)
	}
	for _, l := range lines {
		if lipgloss.Width(l) > 40 {
			t.Errorf("a %d-column line: %q", lipgloss.Width(l), l)
		}
	}
}
