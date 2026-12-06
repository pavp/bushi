package tui

import (
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/pavp/bushi/internal/ops"
	"github.com/pavp/bushi/internal/selfupdate"
)

// the result names each skipped install.
func TestTheUpgradeResultNamesTheSkippedInstall(t *testing.T) {
	_, h := byBinary(t)
	s := upgradeSummary(ops.Upgraded{Converged: []string{h + "/.claude-bushi"}, Skipped: []selfupdate.Skipped{{Dir: h + "/.claude-bushi-dev", Binary: h + "/.bushi-dev/bin/bushi"}}}, time.Second)
	flat := strings.ReplaceAll(s, "\t", "")
	if !strings.Contains(flat, "1 install skipped: ~/.claude-bushi-dev (hooks run ~/.bushi-dev/bin/bushi)") {
		t.Errorf("summary:\n%s", s)
	}
}

// the cursor never rests on a group header, going down to the end and back up.
func TestTheSelectorsCursorNeverRestsOnAGroupHeader(t *testing.T) {
	f, _ := byBinary(t)
	m := checkedSelector(t, f)
	check := func() {
		for _, l := range strings.Split(plain(m), "\n") {
			if i := strings.Index(l, "▸"); i >= 0 {
				rest := l[i:]
				for _, hd := range []string{"this bushi", "other bushi", "without Bushi"} {
					if strings.HasPrefix(strings.TrimSpace(strings.TrimPrefix(rest, "▸")), hd) {
						t.Fatalf("cursor on header: %q", l)
					}
				}
			}
		}
	}
	for _, k := range []string{"down", "down", "down", "down", "down", "down", "up", "up", "up", "up", "up", "up", "up"} {
		code := tea.KeyDown
		if k == "up" {
			code = tea.KeyUp
		}
		m, _ = m.Update(tea.KeyPressMsg{Code: code})
		check()
	}
}

// u on the selector lists what it refreshes and skips.
func TestUOnTheSelectorListsWhatItRefreshesAndSkips(t *testing.T) {
	f, _ := byBinary(t)
	m := checkedSelector(t, f)
	m, _ = m.Update(tea.KeyPressMsg{Code: 'u', Text: "u"})
	v := plain(m)
	for _, w := range []string{"Refreshes", "~/.claude-bushi", "~/.claude-bushi-1", "Skips", "~/.claude-bushi-dev"} {
		if !strings.Contains(v, w) {
			t.Errorf("lacks %q:\n%s", w, v)
		}
	}
	if i, j := strings.Index(v, "Skips"), strings.Index(v, "~/.claude-bushi-dev"); j < i {
		t.Errorf("the dev install is listed before Skips:\n%s", v)
	}
}
