package tui

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/pavp/bushi/internal/check"
	"github.com/pavp/bushi/internal/doctor"
	"github.com/pavp/bushi/internal/ops"
)

func doctorFake() *fakeOps {
	return &fakeOps{status: ops.Status{ConfigDir: "/c"}, doctor: doctor.Report{Findings: []check.Finding{
		{ID: "bushi-on-path", Level: check.OK, Message: "bushi is on PATH"},
		{ID: "model-override", Level: check.Warn, Message: "bushi-writer override not applied: file changed by hand"},
		{ID: "engram-tools", Level: check.Fail, Message: "engram MCP tools are not reachable", Remedy: "bushi install re-registers the engram MCP server"},
		{ID: "hook-log", Level: check.OK, Message: "the hook log is clean"},
	}}}
}

// openDoctor opens Doctor and lets its check finish.
func openDoctor(t *testing.T, f *fakeOps, w, h int) tea.Model {
	t.Helper()
	var m tea.Model = New(f)
	if w > 0 {
		m, _ = m.Update(tea.WindowSizeMsg{Width: w, Height: h})
	}
	m, cmd := choose(t, m, "Doctor")
	return settle(t, m, cmd)
}

// rerun presses keys and lets the check each one starts finish.
func rerun(t *testing.T, m tea.Model, keys ...string) tea.Model {
	t.Helper()
	for _, k := range keys {
		var cmd tea.Cmd
		m, cmd = m.Update(key(k))
		m = settle(t, m, cmd)
	}
	return m
}

func TestDoctorListsFailuresFirstAndFoldsThePassedChecks(t *testing.T) {
	f := doctorFake()
	v := plain(openDoctor(t, f, 0, 0))
	if strings.Join(f.calls, ",") != "doctor offline=false" {
		t.Errorf("calls %v, want one online doctor", f.calls)
	}
	order := []string{
		"Doctor  Claude Code · /c", "1 fail  1 warn  2 ok", "[x] online checks   [ ] all installs",
		"FAIL  engram-tools     engram MCP tools are not reachable",
		"WARN  model-override   bushi-writer override not applied: file changed by hand",
		"OK    2 checks passed  bushi-on-path, hook-log",
	}
	at := 0
	for _, want := range order {
		i := strings.Index(v[at:], want)
		if i < 0 {
			t.Fatalf("doctor lacks %q after the previous line:\n%s", want, v)
		}
		at += i + len(want)
	}
	if strings.Contains(v, "Remedy") || strings.Contains(v, "the hook log is clean") {
		t.Errorf("a remedy or a passed check shows before it is expanded:\n%s", v)
	}
}

func TestEnterExpandsTheRemedyAndThePassedChecks(t *testing.T) {
	m := openDoctor(t, doctorFake(), 0, 0)
	m, _ = press(t, m, "enter")
	v := plain(m)
	if !strings.Contains(v, "Remedy  bushi install re-registers the engram MCP server") || !strings.Contains(v, "enter collapse") {
		t.Errorf("enter does not show the remedy:\n%s", v)
	}
	m, _ = press(t, m, "enter")
	if strings.Contains(plain(m), "Remedy") {
		t.Errorf("a second enter does not fold the remedy:\n%s", plain(m))
	}
	m, _ = press(t, m, "down", "down", "enter")
	v = plain(m)
	for _, want := range []string{"bushi-on-path  bushi is on PATH", "hook-log       the hook log is clean"} {
		if !strings.Contains(v, want) {
			t.Errorf("the passed checks lack %q:\n%s", want, v)
		}
	}
}

func TestDoctorTogglesAndReRunsTheChecks(t *testing.T) {
	f := doctorFake()
	f.all = ops.DoctorAll{RecordPath: "/r/installs.json", Reports: []doctor.InstallReport{
		{ConfigDir: "/a", Report: doctor.Report{Findings: []check.Finding{{ID: "manifest", Level: check.Fail, Message: "manifest missing"}}}},
		{ConfigDir: "/b", Report: doctor.Report{Findings: []check.Finding{{ID: "manifest", Level: check.OK, Message: "manifest current"}}}},
	}}
	m := openDoctor(t, f, 0, 0)
	m = rerun(t, m, "o")
	if v := plain(m); !strings.Contains(v, "[ ] online checks   [ ] all installs") {
		t.Errorf("o does not turn the online checks off:\n%s", v)
	}
	m = rerun(t, m, "a")
	v := plain(m)
	for _, want := range []string{"[ ] online checks   [x] all installs", "1 fail  1 ok", "/a\n", "FAIL  manifest", "manifest missing", "/b\n", "OK    1 check passed  manifest"} {
		if !strings.Contains(v, want) {
			t.Errorf("all installs lacks %q:\n%s", want, v)
		}
	}
	m = rerun(t, m, "r", "o")
	want := "doctor offline=false,doctor offline=true,doctor-all offline=true,doctor-all offline=true,doctor-all offline=false"
	if got := strings.Join(f.calls, ","); got != want {
		t.Errorf("calls %s, want %s", got, want)
	}
	f.all = ops.DoctorAll{RecordPath: "/r/installs.json"}
	if v := plain(rerun(t, m, "r")); !strings.Contains(v, "no Bushi install is recorded in /r/installs.json") {
		t.Errorf("an empty record says nothing:\n%s", v)
	}
}

func TestDoctorShowsItsCheckAndItsError(t *testing.T) {
	f := doctorFake()
	m, _ := choose(t, New(f), "Doctor")
	if v := plain(m); !strings.Contains(v, "Checking") {
		t.Errorf("a running check says nothing:\n%s", v)
	}
	f.doctorErr = errors.New("no home")
	if v := plain(openDoctor(t, f, 0, 0)); !strings.Contains(v, "✗ Doctor failed: no home") {
		t.Errorf("a failed check says nothing:\n%s", v)
	}
}

func TestDoctorKeysAreInTheFooterAndLeaveAsTheOtherScreens(t *testing.T) {
	m := openDoctor(t, doctorFake(), 60, 20)
	v := plain(m)
	footer := v[strings.LastIndex(v, "─"):]
	for _, k := range []string{"↑/↓ move", "enter expand", "o online", "a all installs", "r re-run", "esc back"} {
		if !strings.Contains(footer, k) {
			t.Errorf("the footer lacks %q:\n%s", k, v)
		}
	}
	m2, _ := press(t, m, "enter")
	if v := plain(m2); !strings.Contains(v[strings.LastIndex(v, "─"):], "enter collapse") {
		t.Errorf("an expanded row's footer lacks enter collapse:\n%s", v)
	}
	if _, cmd := press(t, m, "ctrl+c"); !quits(cmd) {
		t.Errorf("ctrl+c does not quit from Doctor, as it does from every other screen")
	}
	for _, k := range []string{"esc", "q"} {
		if m2, cmd := press(t, m, k); quits(cmd) || m2.(Model).screen != menuScreen {
			t.Errorf("%s does not go back to the menu", k)
		}
	}
}

func TestDoctorFitsSixtyByTwenty(t *testing.T) {
	f := doctorFake()
	for i := range 12 {
		f.doctor.Findings = append(f.doctor.Findings, check.Finding{
			ID: fmt.Sprintf("long-check-%02d", i), Level: check.Fail,
			Message: strings.Repeat("message ", 12), Remedy: strings.Repeat("remedy ", 20),
		})
	}
	m := openDoctor(t, f, 60, 20)
	screens := map[string]tea.Model{"top": m}
	m, _ = press(t, m, "down", "down", "down", "down", "down", "down", "down", "down", "down", "down", "down", "enter")
	screens["expanded at the bottom"] = m
	m, _ = press(t, m, "up", "up", "up", "up", "up", "up", "up", "up", "up", "up", "up")
	screens["back at the top"] = m
	for name, s := range screens {
		v := plain(s)
		if lines := strings.Count(v, "\n") + 1; lines > 20 {
			t.Errorf("%s: %d lines:\n%s", name, lines, v)
		}
		for _, l := range strings.Split(v, "\n") {
			if lipgloss.Width(l) > 60 {
				t.Errorf("%s: a %d-column line: %q", name, lipgloss.Width(l), l)
			}
		}
		if !strings.Contains(v, "esc back") {
			t.Errorf("%s: the footer is cut:\n%s", name, v)
		}
	}
	if v := plain(screens["expanded at the bottom"]); !strings.Contains(v, "long-check-10") || !strings.Contains(v, "Remedy  remedy") {
		t.Errorf("the expanded row at the cursor is not on screen:\n%s", v)
	}
	if v := plain(screens["back at the top"]); !strings.Contains(v, "engram-tools") {
		t.Errorf("the first row is not on screen after moving back up:\n%s", v)
	}
}
