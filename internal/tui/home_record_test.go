package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/pavp/bushi/internal/selfupdate"
)

func TestAnInstalledTargetLooksTheSameWithOrWithoutARecord(t *testing.T) {
	for _, cur := range []bool{true, false} {
		a, b := installed(), installed()
		a.status.Current, b.status.Current = cur, cur
		a.status.Recorded = []string{"/elsewhere/.claude-bushi", "/x"}
		for _, up := range []bool{false, true} {
			if up {
				a.update = selfupdate.Report{Version: "0.2.0", Latest: selfupdate.Version{Minor: 3}}
				b.update = a.update
			}
			ma, _ := New(&a).Update(tea.WindowSizeMsg{Width: 70, Height: 40})
			mb, _ := New(&b).Update(tea.WindowSizeMsg{Width: 70, Height: 40})
			if up {
				ma = settle(t, ma, ma.Init())
				mb = settle(t, mb, mb.Init())
			}
			if plain(ma) != plain(mb) || ma.(Model).cursor != mb.(Model).cursor {
				t.Errorf("cur=%v up=%v differs:\n%s\n---\n%s", cur, up, plain(ma), plain(mb))
			}
		}
	}
}
