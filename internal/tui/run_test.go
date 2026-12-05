package tui

import (
	"fmt"
	"io"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/pavp/bushi/internal/check"
	"github.com/pavp/bushi/internal/doctor"
	"github.com/pavp/bushi/internal/install"
)

// settle runs each command and feeds its message back until none is left, as the program loop does.
func settle(t *testing.T, m tea.Model, cmd tea.Cmd) tea.Model {
	t.Helper()
	for i := 0; cmd != nil; i++ {
		if i > 1000 {
			t.Fatal("commands never settle")
		}
		msg := cmd()
		if batch, ok := msg.(tea.BatchMsg); ok {
			for _, c := range batch {
				m = settle(t, m, c)
			}
			return m
		}
		m, cmd = m.Update(msg)
	}
	return m
}

func choose(t *testing.T, m tea.Model, item string) (tea.Model, tea.Cmd) {
	t.Helper()
	for i, it := range menu {
		if it == item {
			mm := m.(Model)
			mm.cursor = i
			return mm.Update(key("enter"))
		}
	}
	t.Fatalf("no menu item %s", item)
	return nil, nil
}

func TestInstallStreamsItsOutputAndReturnsToTheMenu(t *testing.T) {
	f := &fakeOps{install: func(o install.Options) error {
		fmt.Fprint(o.Out, "wrote agents")
		fmt.Fprint(o.Out, " (3 files)\nwrote hooks\npartial")
		return nil
	}}
	m, cmd := confirmInstall(t, New(f))
	m = settle(t, m, cmd)
	if len(f.installs) != 2 || f.installs[1].DryRun {
		t.Fatalf("calls %+v, want the plan and one install", f.installs)
	}
	view := plain(showLog(m))
	for _, w := range []string{"wrote agents (3 files)", "wrote hooks", "partial", "Install finished in"} {
		if !strings.Contains(view, w) {
			t.Errorf("result lacks %q:\n%s", w, view)
		}
	}
	reads := f.statusReads
	m, _ = m.Update(key("enter"))
	if m.(Model).screen != menuScreen || f.statusReads != reads+1 {
		t.Errorf("enter on the result: screen %v, status reads %d, want menu and one more read", m.(Model).screen, f.statusReads-reads)
	}
}

func TestAFailedOrPanickingOperationShowsItsError(t *testing.T) {
	for name, op := range map[string]func(install.Options) error{
		"error": func(install.Options) error { return fmt.Errorf("lock held by another bushi") },
		"panic": func(install.Options) error { panic("lock held by another bushi") },
	} {
		m, cmd := confirmInstall(t, New(&fakeOps{install: op}))
		view := plain(settle(t, m, cmd))
		if !strings.Contains(view, "Install failed") || !strings.Contains(view, "lock held by another bushi") {
			t.Errorf("%s: result lacks the failure:\n%s", name, view)
		}
	}
}

func TestQuitIsIgnoredWhileAnOperationRuns(t *testing.T) {
	release := make(chan struct{})
	f := &fakeOps{install: func(install.Options) error { <-release; return nil }}
	m, cmd := confirmInstall(t, New(f))
	for _, k := range []string{"q", "ctrl+c", "esc", "enter"} {
		var c tea.Cmd
		m, c = m.Update(key(k))
		if quits(c) || m.(Model).screen != runScreen {
			t.Fatalf("%s while running: quit or left the run screen", k)
		}
	}
	if !strings.Contains(plain(m), "Installing") {
		t.Errorf("view does not say Installing:\n%s", plain(m))
	}
	close(release)
	settle(t, m, cmd)
}

func TestDoctorRunsOnlineAndShowsTheReport(t *testing.T) {
	f := &fakeOps{doctor: doctor.Report{Findings: []check.Finding{{ID: "hooks", Level: check.Fail, Message: "hooks missing"}}}}
	m, cmd := choose(t, New(f), "Doctor")
	view := plain(settle(t, m, cmd))
	if len(f.calls) != 1 || f.calls[0] != "doctor offline=false" {
		t.Fatalf("calls %v, want one online doctor", f.calls)
	}
	if !strings.Contains(view, "hooks missing") || !strings.Contains(view, "1 fail") {
		t.Errorf("result lacks the report:\n%s", view)
	}
}

func TestLineWriterSendsWholeLinesAndFlushesTheRest(t *testing.T) {
	var got []string
	w := &lineWriter{send: func(l string) { got = append(got, l) }}
	io.WriteString(w, "a")
	io.WriteString(w, "b\nc\n\nd")
	w.flush()
	if strings.Join(got, "|") != "ab|c||d" {
		t.Errorf("lines %q, want ab, c, empty, d", got)
	}
}
