package tui

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/pavp/bushi/internal/install"
	"github.com/pavp/bushi/internal/ops"
)

// running starts Install against an operation that blocks until release is closed.
func running(t *testing.T) (tea.Model, chan struct{}) {
	t.Helper()
	release := make(chan struct{})
	f := &fakeOps{status: ops.Status{ConfigDir: "/c"}, install: func(install.Options) error { <-release; return nil }}
	m, _ := confirmInstall(t, New(f))
	return m, release
}

func TestTheRunScreenSpinsAndCountsTheTime(t *testing.T) {
	m, release := running(t)
	defer close(release)
	first := plain(m)
	if !regexp.MustCompile(`Install  Claude Code · /c\s+00:0\d`).MatchString(first) || !strings.Contains(first, "⠋ Installing") {
		t.Fatalf("run screen lacks the title, elapsed time or spinner:\n%s", first)
	}
	m, cmd := m.Update(tickMsg{})
	if cmd == nil || !strings.Contains(plain(m), "⠙ Installing") {
		t.Errorf("a tick does not turn the spinner or schedule the next one:\n%s", plain(m))
	}
	if !strings.Contains(first, "waits for the run to end") {
		t.Errorf("run footer lacks its note:\n%s", first)
	}
}

func TestCtrlCWhileRunningExplainsInsteadOfQuitting(t *testing.T) {
	m, release := running(t)
	defer close(release)
	m, cmd := m.Update(key("ctrl+c"))
	if quits(cmd) || m.(Model).screen != runScreen {
		t.Fatalf("ctrl+c left the run screen or quit")
	}
	if !strings.Contains(plain(m), "ctrl+c: the install cannot be stopped safely; it ends on its own") {
		t.Errorf("ctrl+c shows no notice:\n%s", plain(m))
	}
}

func TestEachRunStateNamesItsKeys(t *testing.T) {
	f := &fakeOps{}
	m, cmd := confirmInstall(t, New(f))
	m = settle(t, m, cmd)
	if v := plain(m); !strings.Contains(v, "✓ Install finished in 0 s") || !strings.Contains(v, "enter back to the menu") {
		t.Errorf("result screen:\n%s", v)
	}
	m, _ = choose(t, New(f), "Uninstall")
	if v := plain(m); !strings.Contains(v, "space toggle • enter show the plan • esc back") || !strings.Contains(v, "Uninstall  ") {
		t.Errorf("uninstall options:\n%s", v)
	}
	m, cmd = m.Update(key("enter"))
	if v := plain(settle(t, m, cmd)); !strings.Contains(v, "y proceed • l plan • any other key cancels") {
		t.Errorf("confirm screen:\n%s", v)
	}
}

func TestALongOutputLineIsCutToTheBox(t *testing.T) {
	f := &fakeOps{install: func(o install.Options) error {
		_, err := o.Out.Write([]byte(strings.Repeat("x", 200) + "\n"))
		return err
	}}
	m, _ := New(f).Update(tea.WindowSizeMsg{Width: 60, Height: 30})
	m, cmd := confirmInstall(t, m)
	v := plain(showLog(settle(t, m, cmd)))
	if !strings.Contains(v, "│ "+strings.Repeat("x", 49)+"… │") {
		t.Errorf("a 200-column line is not cut to the 60-column box:\n%s", v)
	}
}

func TestAFailedRunSaysSoInItsColour(t *testing.T) {
	f := &fakeOps{install: func(install.Options) error { return errors.New("lock held") }}
	m, cmd := confirmInstall(t, New(f))
	if v := plain(settle(t, m, cmd)); !strings.Contains(v, "✗ Install failed: lock held") {
		t.Errorf("failed run:\n%s", v)
	}
}

// longRun starts Install at the given size with 200 lines of output, blocked until release is closed.
func longRun(t *testing.T, w, h int) (tea.Model, chan struct{}) {
	t.Helper()
	release, printed := make(chan struct{}), make(chan struct{})
	f := &fakeOps{status: ops.Status{ConfigDir: "/c"}, install: func(o install.Options) error {
		for i := 0; i < 200; i++ {
			fmt.Fprintf(o.Out, "line %03d\n", i)
		}
		close(printed)
		<-release
		return nil
	}}
	m, _ := New(f).Update(tea.WindowSizeMsg{Width: w, Height: h})
	m, cmd := confirmInstall(t, m)
	next := cmd().(tea.BatchMsg)[0]
	for range 200 {
		m, next = m.Update(next())
	}
	<-printed
	return m, release
}

func TestEveryOverflowingScreenShowsEveryScrollKeyWithinTheWidth(t *testing.T) {
	for _, size := range [][2]int{{40, 15}, {60, 20}, {80, 24}, {120, 40}} {
		w, h := size[0], size[1]
		screens := map[string]tea.Model{}
		m, release := longRun(t, w, h)
		screens["run"] = m
		close(release)
		f := longPlan(200)
		f.install = func(o install.Options) error {
			for i := 0; i < 200; i++ {
				fmt.Fprintf(o.Out, "line %03d\n", i)
			}
			return nil
		}
		r, _ := New(f).Update(tea.WindowSizeMsg{Width: w, Height: h})
		r, cmd := confirmInstall(t, r)
		screens["result"] = showLog(settle(t, r, cmd))
		c, _ := New(f).Update(tea.WindowSizeMsg{Width: w, Height: h})
		c, _ = choose(t, c, "Uninstall")
		c, cmd = c.Update(key("enter"))
		screens["confirm"] = showLog(settle(t, c, cmd))
		for name, s := range screens {
			v := plain(s)
			rule := strings.LastIndex(v, "─")
			footer := v[rule+len("─"):]
			for _, k := range []string{"pgup/pgdn", "g/G"} {
				if !strings.Contains(footer, k) {
					t.Errorf("%dx%d %s: the footer lacks %s:\n%s", w, h, name, k, v)
				}
			}
			for _, l := range strings.Split(footer, "\n") {
				if lipgloss.Width(l) > w {
					t.Errorf("%dx%d %s: a %d-column footer line: %q", w, h, name, lipgloss.Width(l), l)
				}
			}
			if lines := strings.Count(v, "\n") + 1; lines > h {
				t.Errorf("%dx%d %s: %d lines", w, h, name, lines)
			}
		}
	}
}

func TestTheCtrlCNoticeKeepsTheRunScreenInTheTerminal(t *testing.T) {
	m, release := longRun(t, 60, 20)
	defer close(release)
	m, _ = m.Update(key("ctrl+c"))
	if lines := strings.Count(plain(m), "\n") + 1; lines > 20 {
		t.Errorf("a 60x20 run screen with the ctrl+c notice is %d lines:\n%s", lines, plain(m))
	}
}

func TestNoScreenUsesCJKOrEmojiGlyphs(t *testing.T) {
	screens := map[string]tea.Model{}
	m, release := longRun(t, 80, 24)
	screens["run"] = m
	m, cmd := choose(t, New(&fakeOps{}), "Install")
	screens["install plan"] = settle(t, m, cmd)
	screens["upgrade"] = openUpgrade(t, brewUpdate(), true, 80, 24)
	screens["upgrade checking"] = openUpgrade(t, brewUpdate(), false, 80, 24)
	m, _ = m.Update(key("ctrl+c"))
	screens["ctrl+c"] = m
	close(release)
	f := &fakeOps{status: ops.Status{ConfigDir: "/c"}}
	m, cmd = confirmInstall(t, New(f))
	screens["result"] = settle(t, m, cmd)
	failing := &fakeOps{install: func(install.Options) error { return errors.New("lock held") }}
	m, cmd = confirmInstall(t, New(failing))
	screens["failed"] = settle(t, m, cmd)
	for name, keys := range map[string][]string{
		"models table": {"right", "down", "r", "esc"}, "picker": {"enter"}, "open picker": {"enter", "down", "down", "right"},
		"typed ID": {"enter", "up", "enter", "o", "p", "u", "s"}, "unknown typed ID": {"enter", "up", "enter", "x"}, "leave prompt": {"right", "esc"},
	} {
		m, _ = choose(t, New(modelsFake()), "Models")
		m, _ = press(t, m, keys...)
		screens[name] = m
	}
	m = openDoctor(t, doctorFake(), 80, 24)
	screens["doctor"] = m
	screens["doctor remedy"], _ = press(t, m, "enter")
	screens["doctor passed"], _ = press(t, m, "down", "down", "enter")
	m, _ = choose(t, New(f), "Uninstall")
	screens["uninstall"] = m
	m, cmd = m.Update(key("enter"))
	screens["confirm"] = settle(t, m, cmd)
	for name, s := range screens {
		for _, r := range plain(s) {
			if unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul) || r >= 0x1F000 ||
				(r >= 0x2600 && r <= 0x27BF && r != '✓' && r != '✗') || (r >= 0x2B00 && r <= 0x2BFF) || (r >= 0x2194 && r <= 0x2199) {
				t.Errorf("%s shows %q (U+%04X)", name, r, r)
			}
		}
	}
}
