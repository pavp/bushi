package tui

import (
	"errors"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/selfupdate"
)

func TestTheMenuChecksForAnUpdateWithoutWaitingForIt(t *testing.T) {
	tests := []struct {
		name string
		fake fakeOps
		want string
	}{
		{"newer release", fakeOps{update: selfupdate.Report{Version: "0.2.0", Latest: selfupdate.Version{Minor: 3}}}, "bushi 0.3.0 is available; choose Upgrade"},
		{"current", fakeOps{update: selfupdate.Report{Version: "0.3.0", Latest: selfupdate.Version{Minor: 3}}}, "bushi is up to date"},
		{"development build", fakeOps{update: selfupdate.Report{Version: "dev", Latest: selfupdate.Version{Minor: 3}}}, "development build; the latest release is 0.3.0"},
		{"offline", fakeOps{updateErr: errors.New("dial tcp: no route")}, "could not verify the latest release"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := New(&tt.fake)
			if !strings.Contains(m.View().Content, "checking for updates") {
				t.Errorf("first view lacks the pending check:\n%s", m.View().Content)
			}
			cmd := m.Init()
			if cmd == nil {
				t.Fatal("Init starts no update check")
			}
			view := settle(t, m, cmd).View().Content
			if !strings.Contains(view, tt.want) {
				t.Errorf("view lacks %q:\n%s", tt.want, view)
			}
			if _, ok := tt.fake.checkCtx.Deadline(); !ok || strings.Join(tt.fake.calls, ",") != "check-update" {
				t.Errorf("calls %v, deadline %v: want one check with a timeout and nothing else", tt.fake.calls, ok)
			}
		})
	}
}

func TestQuittingCancelsThePendingCheck(t *testing.T) {
	f := &fakeOps{}
	m := New(f)
	m.Init()()
	press(t, m, "q")
	if f.checkCtx.Err() == nil {
		t.Error("the update check's context is still live after quit")
	}
}
