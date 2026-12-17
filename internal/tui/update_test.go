package tui

import (
	"errors"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/pavp/bushi/internal/selfupdate"
)

func TestTheMenuChecksForAnUpdateWithoutWaitingForIt(t *testing.T) {
	tests := []struct {
		name string
		fake fakeOps
		want string
	}{
		{"newer release", fakeOps{update: selfupdate.Report{Version: "0.2.0", Latest: selfupdate.Version{Minor: 3}}}, "0.3.0 available"},
		{"current", fakeOps{update: selfupdate.Report{Version: "0.3.0", Latest: selfupdate.Version{Minor: 3}}}, "up to date"},
		{"development build", fakeOps{update: selfupdate.Report{Version: "dev", Latest: selfupdate.Version{Minor: 3}}}, "development build; the latest release is 0.3.0"},
		{"offline", fakeOps{updateErr: errors.New("dial tcp: no route")}, "could not verify the latest release"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := New(&tt.fake)
			if !strings.Contains(plain(m), "checking for updates") {
				t.Errorf("first view lacks the pending check:\n%s", m.View().Content)
			}
			cmd := m.Init()
			if cmd == nil {
				t.Fatal("Init starts no update check")
			}
			view := plain(settle(t, m, cmd))
			if !strings.Contains(view, tt.want) {
				t.Errorf("view lacks %q:\n%s", tt.want, view)
			}
			if _, ok := tt.fake.checkCtx.Deadline(); !ok || strings.Join(tt.fake.calls, ",") != "check-update" {
				t.Errorf("calls %v, deadline %v: want one check with a timeout and nothing else", tt.fake.calls, ok)
			}
		})
	}
}

func TestTheMenuOffersANewerEngramWhenBushiIsCurrent(t *testing.T) {
	f := installed()
	f.update = selfupdate.Report{Version: "0.3.0", Latest: selfupdate.Version{Minor: 3}, Installed: selfupdate.Installed{Method: selfupdate.Brew},
		Engram: &selfupdate.EngramUpdate{From: "3.8.0", To: "3.9.0"}}
	var m tea.Model = New(&f)
	m = settle(t, m, m.Init())
	view := plain(m)
	for _, want := range []string{"engram 3.9.0 available", "Suggested\n    ▸ Upgrade engram to 3.9.0   enter"} {
		if !strings.Contains(view, want) {
			t.Errorf("home lacks %q:\n%s", want, view)
		}
	}
	if got := menu[m.(Model).cursor]; got != "Upgrade" {
		t.Errorf("cursor on %s, want Upgrade", got)
	}
	m = openUpgrade(t, &f, true, 0, 0)
	v := plain(m)
	for _, want := range []string{"Engram      3.8.0 → 3.9.0", "▸ Upgrade engram", "Bushi is up to date. Upgrade engram installs engram 3.9.0 and refreshes installs here."} {
		if !strings.Contains(strings.Join(strings.Fields(v), " "), strings.Join(strings.Fields(want), " ")) {
			t.Errorf("upgrade screen lacks %q:\n%s", want, v)
		}
	}
	if m2, _ := press(t, m, "enter"); m2.(Model).screen != runScreen {
		t.Errorf("enter did not run the upgrade:\n%s", plain(m2))
	}
}

func TestQuittingCancelsThePendingCheck(t *testing.T) {
	f := &fakeOps{}
	m := New(f)
	for _, cmd := range m.Init()().(tea.BatchMsg) {
		cmd()
	}
	press(t, m, "q")
	if f.checkCtx.Err() == nil {
		t.Error("the update check's context is still live after quit")
	}
}
