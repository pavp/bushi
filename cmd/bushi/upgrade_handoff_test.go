package main

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/pavp/bushi/internal/engram"
	"github.com/pavp/bushi/internal/globalrecord"
	"github.com/pavp/bushi/internal/tui"
)

// drive runs a model's commands, ticks included, until none is left.
func drive(t *testing.T, m tea.Model, cmd tea.Cmd) tea.Model {
	t.Helper()
	queue := []tea.Cmd{cmd}
	for i := 0; len(queue) > 0; i++ {
		if i > 5000 {
			t.Fatal("commands never settle")
		}
		c := queue[0]
		queue = queue[1:]
		if c == nil {
			continue
		}
		msg := c()
		if batch, ok := msg.(tea.BatchMsg); ok {
			queue = append(queue, batch...)
			continue
		}
		var next tea.Cmd
		m, next = m.Update(msg)
		queue = append(queue, next)
	}
	return m
}

// replacedBinary sets up the new binary's half of an upgrade from 1.3.0 over one install, whose writer
// agent is gone, with the lock passed as the old binary passes it; menu adds the menu's flag.
func replacedBinary(t *testing.T, menu bool) (home, agent string) {
	t.Helper()
	home = t.TempDir()
	t.Setenv(globalrecord.HomeEnv, home)
	a, _ := filepath.EvalSymlinks(t.TempDir())
	installIn(t, a)
	agent = filepath.Join(a, "agents", "bushi-writer.md")
	os.Remove(agent)
	lock, release, err := globalrecord.LockHandle(home, 0)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(release)
	upgradeAt(t, "1.3.0", http.StatusInternalServerError)
	upgradeEngram = func(string) engram.Upgraded { return engram.Upgraded{From: "1.4.0", To: "1.5.0"} }
	t.Cleanup(func() { upgradeEngram = defaultUpgradeEngram })
	t.Setenv(upgradeLockFDEnv, fmt.Sprint(lock.Fd()))
	t.Setenv(upgradeFromEnv, "1.3.0")
	if menu {
		t.Setenv(upgradeMenuEnv, "1")
	}
	return home, agent
}

func terminals(t *testing.T, stdinTTY, stdoutTTY bool) {
	t.Helper()
	prevIn, prevOut := stdinIsTerminal, stdoutIsTerminal
	t.Cleanup(func() { stdinIsTerminal, stdoutIsTerminal = prevIn, prevOut })
	stdinIsTerminal = func() bool { return stdinTTY }
	stdoutIsTerminal = func() bool { return stdoutTTY }
}

func TestTheNewBinaryOpensTheMenuOnTheRunScreenToUpdateTheInstalls(t *testing.T) {
	home, agent := replacedBinary(t, true)
	terminals(t, true, true)
	prev := openTUI
	t.Cleanup(func() { openTUI = prev })
	opened := false
	openTUI = func(m tui.Model, _ io.Writer) int {
		opened = true
		var tm tea.Model = m
		v := ansi.Strip(tm.View().Content)
		for _, w := range []string{"Upgrade  all installs", "Updating installs"} {
			if !strings.Contains(v, w) {
				t.Errorf("the run screen lacks %q:\n%s", w, v)
			}
		}
		tm = drive(t, tm, tm.Init())
		v = ansi.Strip(tm.View().Content)
		for _, w := range []string{"✓ Upgraded bushi 1.3.0 → dev", "1 install updated", "engram 1.4.0 → 1.5.0", "Restart your Claude Code sessions", "enter back to the menu"} {
			if !strings.Contains(v, w) {
				t.Errorf("the result lacks %q:\n%s", w, v)
			}
		}
		if _, err := os.Stat(agent); err != nil {
			t.Errorf("agent not restored: %v", err)
		}
		lockIsFree(t, home)
		return 0
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"upgrade"}, &stdout, &stderr); code != 0 || !opened || stdout.Len() != 0 || stderr.Len() != 0 {
		t.Errorf("exit %d, menu opened %v, stdout %q, stderr %q", code, opened, stdout.String(), stderr.String())
	}
	for _, k := range []string{upgradeLockFDEnv, upgradeFromEnv, upgradeMenuEnv} {
		if _, set := os.LookupEnv(k); set {
			t.Errorf("%s leaked into later commands", k)
		}
	}
}

func TestTheNewBinaryConvergesInThePlainTerminalWithoutATerminalOrTheFlag(t *testing.T) {
	for _, c := range []struct {
		name                string
		menu, stdin, stdout bool
	}{{"no flag", false, true, true}, {"stdout not a terminal", true, true, false}, {"stdin not a terminal", true, false, true}} {
		t.Run(c.name, func(t *testing.T) {
			_, agent := replacedBinary(t, c.menu)
			terminals(t, c.stdin, c.stdout)
			prev := openTUI
			t.Cleanup(func() { openTUI = prev })
			openTUI = func(tui.Model, io.Writer) int { t.Error("the menu opened"); return 0 }
			var stdout, stderr bytes.Buffer
			if code := run([]string{"upgrade"}, &stdout, &stderr); code != 0 {
				t.Fatalf("exit %d, stderr %s", code, stderr.String())
			}
			for _, w := range []string{"upgraded bushi 1.3.0 -> dev", "upgraded engram 1.4.0 -> 1.5.0", "converged ", "Restart your Claude Code sessions"} {
				if !strings.Contains(stdout.String(), w) {
					t.Errorf("stdout lacks %q:\n%s", w, stdout.String())
				}
			}
			if _, err := os.Stat(agent); err != nil {
				t.Errorf("agent not restored: %v", err)
			}
			if _, set := os.LookupEnv(upgradeMenuEnv); set {
				t.Error("the menu flag leaked into later commands")
			}
		})
	}
}

func TestOnlyTheMenusHandoffAsksTheNewBinaryForTheMenu(t *testing.T) {
	t.Setenv(upgradeMenuEnv, "1")
	for _, menu := range []bool{true, false} {
		env := handoffEnv(7, "1.3.0", menu)
		for _, w := range []string{upgradeLockFDEnv + "=7", upgradeFromEnv + "=1.3.0"} {
			if !slices.Contains(env, w) {
				t.Errorf("menu %v: env lacks %s", menu, w)
			}
		}
		n := 0
		for _, e := range env {
			if strings.HasPrefix(e, upgradeMenuEnv+"=") {
				n++
			}
		}
		if want := map[bool]int{true: 1, false: 0}[menu]; n != want {
			t.Errorf("menu %v: %d %s entries, want %d", menu, n, upgradeMenuEnv, want)
		}
	}
}

func TestBushiUpgradesHandoffKeepsTheNewBinaryInThePlainTerminal(t *testing.T) {
	home := t.TempDir()
	t.Setenv(globalrecord.HomeEnv, home)
	t.Setenv("FAKE_BREW_OK", "1")
	stable := brewInstall(t, "1.3.0", http.StatusFound)
	os.Remove(stable)
	os.WriteFile(stable, []byte("#!/bin/sh\necho bushi 1.4.0\n"), 0o755)
	prev := execUpgraded
	t.Cleanup(func() { execUpgraded = prev })
	called, gotMenu := false, true
	execUpgraded = func(_ string, _ *os.File, _ string, menu bool) error {
		called, gotMenu = true, menu
		return os.ErrPermission
	}
	var stdout, stderr bytes.Buffer
	runUpgradeApply(&stdout, &stderr)
	if !called || gotMenu {
		t.Errorf("handoff called %v with the menu flag %v; want it without", called, gotMenu)
	}
	if want := "bushi upgrade: bushi 1.4.0 is installed, but it could not start (permission denied); run bushi upgrade again\n"; stderr.String() != want {
		t.Errorf("stderr %q", stderr.String())
	}
}
