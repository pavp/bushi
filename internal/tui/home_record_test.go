package tui

import (
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/pavp/bushi/internal/ops"
	"github.com/pavp/bushi/internal/selfupdate"
)

func TestATargetLooksTheSameWithOrWithoutARecord(t *testing.T) {
	empty := fakeOps{status: ops.Status{ConfigDir: "/c", Version: "0.2.0", ShellDir: "/c", ShellNamesDir: true}}
	for _, base := range []fakeOps{installed(), empty} {
		for _, cur := range []bool{true, false} {
			a, b := base, base
			a.status.Current, b.status.Current = cur && base.status.Installed, cur && base.status.Installed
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
					t.Errorf("installed=%v cur=%v up=%v differs:\n%s\n---\n%s", base.status.Installed, cur, up, plain(ma), plain(mb))
				}
			}
		}
	}
}
