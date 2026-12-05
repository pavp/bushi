package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/pavp/bushi/internal/install"
)

func longPlan(n int) *fakeOps {
	f := &fakeOps{}
	f.uninstallOut = func(o install.Options) {
		for i := 1; i <= n; i++ {
			fmt.Fprintf(o.Out, "line %02d\n", i)
		}
	}
	return f
}

func shown(m tea.Model, from, to int) bool {
	v := plain(m)
	for i := 1; i <= 30; i++ {
		in := strings.Contains(v, fmt.Sprintf("line %02d ", i))
		if in != (i >= from && i <= to) {
			return false
		}
	}
	return true
}

func TestALongPlanScrollsAndTheQuestionWaits(t *testing.T) {
	f := longPlan(30)
	// The plan's footer wraps to two lines at 80 columns.
	m, _ := New(f).Update(tea.WindowSizeMsg{Width: 80, Height: 17})
	m, _ = choose(t, m, "Uninstall")
	m, cmd := m.Update(key("enter"))
	m = showLog(settle(t, m, cmd))
	if !shown(m, 25, 30) || !strings.Contains(plain(m), "lines 25-30 of 30") {
		t.Fatalf("plan tail:\n%s", plain(m))
	}
	steps := []struct {
		keys     []tea.KeyPressMsg
		from, to int
	}{
		{[]tea.KeyPressMsg{{Code: tea.KeyUp}, {Code: tea.KeyUp}, {Code: tea.KeyUp}}, 22, 27},
		{[]tea.KeyPressMsg{{Code: tea.KeyPgUp}}, 16, 21},
		{[]tea.KeyPressMsg{{Code: tea.KeyHome}}, 1, 6},
		{[]tea.KeyPressMsg{{Code: tea.KeyPgDown}}, 7, 12},
		{[]tea.KeyPressMsg{{Code: tea.KeyEnd}, {Code: tea.KeyDown}}, 25, 30},
	}
	for _, s := range steps {
		for _, k := range s.keys {
			m, _ = m.Update(k)
		}
		if !shown(m, s.from, s.to) || m.(Model).screen != confirmScreen {
			t.Fatalf("after %v: screen %v, want lines %d-%d:\n%s", s.keys, m.(Model).screen, s.from, s.to, plain(m))
		}
	}
	m, cmd = m.Update(key("y"))
	settle(t, m, cmd)
	if len(f.uninstalls) != 2 {
		t.Errorf("y after scrolling: %d calls, want the plan and the real run", len(f.uninstalls))
	}
}

func TestAPlanThatFitsShowsNoScrollHint(t *testing.T) {
	m, _ := New(longPlan(3)).Update(tea.WindowSizeMsg{Width: 80, Height: 16})
	m, _ = choose(t, m, "Uninstall")
	m, cmd := m.Update(key("enter"))
	m = showLog(settle(t, m, cmd))
	if !shown(m, 1, 3) || strings.Contains(plain(m), "scroll") {
		t.Errorf("short plan:\n%s", plain(m))
	}
}
