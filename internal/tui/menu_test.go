package tui

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/pavp/bushi/internal/doctor"
	"github.com/pavp/bushi/internal/engram"
	"github.com/pavp/bushi/internal/install"
	"github.com/pavp/bushi/internal/ops"
	"github.com/pavp/bushi/internal/selfupdate"
)

type fakeOps struct {
	status       ops.Status
	statusErr    error
	statusReads  int
	calls        []string
	install      func(install.Options) error
	doctor       doctor.Report
	doctorErr    error
	all          ops.DoctorAll
	uninstalls   []install.Options
	planErr      error
	update       selfupdate.Report
	updateErr    error
	checkCtx     context.Context
	models       ops.Models
	installs     []install.Options
	uninstallOut func(install.Options)
	// installOut, when set, prints Install's dry-run plan instead of the default line.
	installOut func(install.Options)
	// selected lists the Select calls; selectStatus is the status each selected directory reads as.
	selected, selectedRuntimes []string
	other                      ops.InstallTarget
	selectStatus               map[string]ops.Status
	// upgraded and upgradeErr are what Upgrade returns once it has printed upgradeOut.
	upgraded   ops.Upgraded
	upgradeErr error
	upgradeOut []string
	// restartPlan is what the Engram probe returns; probes counts the probes, restarts the plans restarted.
	restartPlan engram.Plan
	probes      int
	restarts    []engram.Plan
}

func (f *fakeOps) Status() (ops.Status, error) {
	f.statusReads++
	return f.status, f.statusErr
}
func (f *fakeOps) Install(o install.Options) error {
	f.calls = append(f.calls, "install")
	f.installs = append(f.installs, o)
	if o.Out == nil || o.Confirm != nil {
		return errors.New("install called without a plain Out writer")
	}
	if o.DryRun {
		if f.installOut != nil {
			f.installOut(o)
			return nil
		}
		fmt.Fprintln(o.Out, "would write agents/bushi-writer.md")
		return f.planErr
	}
	if f.install != nil {
		return f.install(o)
	}
	return nil
}
func (f *fakeOps) Uninstall(o install.Options) error {
	f.uninstalls = append(f.uninstalls, o)
	if o.Out == nil || o.Confirm != nil {
		return errors.New("uninstall called without a plain Out writer")
	}
	if o.DryRun {
		if f.uninstallOut != nil {
			f.uninstallOut(o)
			return nil
		}
		fmt.Fprintln(o.Out, "would remove agents")
		return f.planErr
	}
	return nil
}
func (f *fakeOps) Doctor(offline bool) (doctor.Report, error) {
	f.calls = append(f.calls, fmt.Sprintf("doctor offline=%v", offline))
	return f.doctor, f.doctorErr
}
func (f *fakeOps) DoctorAll(offline bool) (ops.DoctorAll, error) {
	f.calls = append(f.calls, fmt.Sprintf("doctor-all offline=%v", offline))
	return f.all, nil
}
func (f *fakeOps) Models() (ops.Models, error)     { return f.models, nil }
func (f *fakeOps) Agents() ([]ops.Agent, error)    { return f.models.Agents, nil }
func (f *fakeOps) OtherRuntime() ops.InstallTarget { return f.other }
func (f *fakeOps) Select(c ops.Candidate) error {
	f.selected, f.selectedRuntimes = append(f.selected, c.Dir), append(f.selectedRuntimes, c.Runtime)
	if s, ok := f.selectStatus[c.Dir]; ok {
		f.status = s
	}
	return nil
}
func (f *fakeOps) EngramRestartPlan(context.Context) engram.Plan {
	f.probes++
	return f.restartPlan
}

func (f *fakeOps) RestartEngram(p engram.Plan, out io.Writer) error {
	f.restarts = append(f.restarts, p)
	fmt.Fprintln(out, "restarted the Engram server")
	f.restartPlan = engram.Plan{Nothing: "already current"}
	return nil
}

func (f *fakeOps) CheckUpdate(ctx context.Context) (selfupdate.Report, error) {
	f.calls = append(f.calls, "check-update")
	f.checkCtx = ctx
	return f.update, f.updateErr
}

func (f *fakeOps) Upgrade(out io.Writer) (ops.Upgraded, error) {
	f.calls = append(f.calls, "upgrade")
	for _, l := range f.upgradeOut {
		fmt.Fprintln(out, l)
	}
	return f.upgraded, f.upgradeErr
}

// plain is a view's text without its colours, which is what the tests read.
func plain(m tea.Model) string { return ansi.Strip(m.View().Content) }

func key(s string) tea.KeyPressMsg {
	switch s {
	case "down":
		return tea.KeyPressMsg{Code: tea.KeyDown}
	case "up":
		return tea.KeyPressMsg{Code: tea.KeyUp}
	case "enter":
		return tea.KeyPressMsg{Code: tea.KeyEnter}
	case "space":
		return tea.KeyPressMsg{Code: tea.KeySpace, Text: " "}
	case "esc":
		return tea.KeyPressMsg{Code: tea.KeyEscape}
	case "ctrl+c":
		return tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}
	}
	return tea.KeyPressMsg{Code: rune(s[0]), Text: s}
}

func press(t *testing.T, m tea.Model, keys ...string) (tea.Model, tea.Cmd) {
	t.Helper()
	var cmd tea.Cmd
	for _, k := range keys {
		m, cmd = m.Update(key(k))
	}
	return m, cmd
}

func quits(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	_, ok := cmd().(tea.QuitMsg)
	return ok
}

func TestMenuShowsTheConfigDirectoryVersionAndInstallState(t *testing.T) {
	tests := []struct {
		name   string
		fake   fakeOps
		want   []string
		absent []string
	}{
		{"current install", fakeOps{status: ops.Status{ConfigDir: "/c", Version: "0.2.0", Installed: true, Current: true}},
			[]string{"bushi 0.2.0", "/c", "installed"}, []string{"not installed", "run install"}},
		{"not installed", fakeOps{status: ops.Status{ConfigDir: "/c", Version: "0.2.0"}},
			[]string{"/c", "not installed"}, []string{"another bushi version"}},
		{"installed by another version", fakeOps{status: ops.Status{ConfigDir: "/c", Version: "0.2.0", Installed: true}},
			[]string{"installed by another bushi version", "run install"}, nil},
		{"status error", fakeOps{status: ops.Status{Version: "0.2.0"}, statusErr: errors.New("no home")},
			[]string{"bushi 0.2.0", "no home"}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			view := plain(New(&tt.fake))
			for _, w := range tt.want {
				if !strings.Contains(view, w) {
					t.Errorf("view lacks %q:\n%s", w, view)
				}
			}
			for _, a := range tt.absent {
				if strings.Contains(view, a) {
					t.Errorf("view has %q:\n%s", a, view)
				}
			}
		})
	}
}

func TestMenuListsEveryAction(t *testing.T) {
	view := plain(New(&fakeOps{}))
	for _, item := range []string{"Install", "Upgrade", "Uninstall", "Doctor", "Models", "Quit"} {
		if !strings.Contains(view, item) {
			t.Errorf("menu lacks %s:\n%s", item, view)
		}
	}
}

func TestMenuCursorMovesWithinTheItems(t *testing.T) {
	m, _ := press(t, New(&fakeOps{}), "up")
	if got := m.(Model).cursor; got != 0 {
		t.Errorf("up at the top: cursor %d, want 0", got)
	}
	m, _ = press(t, m, "down", "down")
	if got := m.(Model).cursor; got != 2 {
		t.Errorf("two downs: cursor %d, want 2", got)
	}
	m, _ = press(t, m, "down", "down", "down", "down", "down")
	if got := m.(Model).cursor; got != len(menu)-1 {
		t.Errorf("past the bottom: cursor %d, want %d", got, len(menu)-1)
	}
}

func TestMenuQuits(t *testing.T) {
	for _, keys := range [][]string{{"q"}, {"ctrl+c"}, {"down", "down", "down", "down", "down", "enter"}} {
		if _, cmd := press(t, New(&fakeOps{}), keys...); !quits(cmd) {
			t.Errorf("%v does not quit", keys)
		}
	}
}
