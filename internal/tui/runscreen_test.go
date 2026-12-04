package tui

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"unicode"

	tea "charm.land/bubbletea/v2"

	"github.com/pavp/bushi/internal/install"
	"github.com/pavp/bushi/internal/ops"
)

// running starts Install against an operation that blocks until release is closed.
func running(t *testing.T) (tea.Model, chan struct{}) {
	t.Helper()
	release := make(chan struct{})
	f := &fakeOps{status: ops.Status{ConfigDir: "/c"}, install: func(install.Options) error { <-release; return nil }}
	m, _ := choose(t, New(f), "Install")
	return m, release
}

func TestTheRunScreenSpinsAndCountsTheTime(t *testing.T) {
	m, release := running(t)
	defer close(release)
	first := plain(m)
	if !regexp.MustCompile(`Install  /c\s+00:0\d`).MatchString(first) || !strings.Contains(first, "⠋ Installing") {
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
	m, cmd := choose(t, New(f), "Install")
	m = settle(t, m, cmd)
	if v := plain(m); !strings.Contains(v, "✓ Install finished in 0 s") || !strings.Contains(v, "enter back to the menu") {
		t.Errorf("result screen:\n%s", v)
	}
	m, _ = choose(t, New(f), "Uninstall")
	if v := plain(m); !strings.Contains(v, "space toggle • enter show the plan • esc back") || !strings.Contains(v, "Uninstall  ") {
		t.Errorf("uninstall options:\n%s", v)
	}
	m, cmd = m.Update(key("enter"))
	if v := plain(settle(t, m, cmd)); !strings.Contains(v, "y proceed • any other key cancels") {
		t.Errorf("confirm screen:\n%s", v)
	}
}

func TestALongOutputLineIsCutToTheBox(t *testing.T) {
	f := &fakeOps{install: func(o install.Options) error {
		_, err := o.Out.Write([]byte(strings.Repeat("x", 200) + "\n"))
		return err
	}}
	m, _ := New(f).Update(tea.WindowSizeMsg{Width: 60, Height: 30})
	m, cmd := choose(t, m, "Install")
	v := plain(settle(t, m, cmd))
	if !strings.Contains(v, "│ "+strings.Repeat("x", 49)+"… │") {
		t.Errorf("a 200-column line is not cut to the 60-column box:\n%s", v)
	}
}

func TestAFailedRunSaysSoInItsColour(t *testing.T) {
	f := &fakeOps{install: func(install.Options) error { return errors.New("lock held") }}
	m, cmd := choose(t, New(f), "Install")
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
	m, cmd := choose(t, m, "Install")
	next := cmd().(tea.BatchMsg)[0]
	for range 200 {
		m, next = m.Update(next())
	}
	<-printed
	return m, release
}

func TestAnOverflowingRunNamesEveryScrollKey(t *testing.T) {
	for _, size := range [][2]int{{40, 15}, {60, 20}, {80, 24}, {120, 40}} {
		m, release := longRun(t, size[0], size[1])
		if v := plain(m); !strings.Contains(v, "↑/↓ pgup/pgdn scroll") || !strings.Contains(v, "g/G top/follow") {
			t.Errorf("%dx%d: the footer does not name every scroll key:\n%s", size[0], size[1], v)
		}
		close(release)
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
	m, _ = m.Update(key("ctrl+c"))
	screens["ctrl+c"] = m
	close(release)
	f := &fakeOps{status: ops.Status{ConfigDir: "/c"}}
	m, cmd := choose(t, New(f), "Install")
	screens["result"] = settle(t, m, cmd)
	failing := &fakeOps{install: func(install.Options) error { return errors.New("lock held") }}
	m, cmd = choose(t, New(failing), "Install")
	screens["failed"] = settle(t, m, cmd)
	m, _ = choose(t, New(f), "Uninstall")
	screens["uninstall"] = m
	m, cmd = m.Update(key("enter"))
	screens["confirm"] = settle(t, m, cmd)
	for name, s := range screens {
		for _, r := range plain(s) {
			if unicode.In(r, unicode.Han, unicode.Hiragana, unicode.Katakana, unicode.Hangul) || r >= 0x1F000 {
				t.Errorf("%s shows %q (U+%04X)", name, r, r)
			}
		}
	}
}
