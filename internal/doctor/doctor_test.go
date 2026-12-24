package doctor

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pavp/bushi/internal/agents/claude"
	"github.com/pavp/bushi/internal/check"
	"github.com/pavp/bushi/internal/hooklog"
	"github.com/pavp/bushi/internal/install"
)

func TestRunCombinesThePlanAndRuntimeChecks(t *testing.T) {
	dir := t.TempDir()
	opts := Options{Adapter: claude.Adapter{Root: claude.Root{Dir: dir, ClaudeJSON: filepath.Join(dir, ".claude.json")}}, BushiPath: "/opt/bin/bushi"}
	report, err := Run(opts)
	if err != nil {
		t.Fatal(err)
	}
	if !report.Failed() {
		t.Errorf("a directory without Bushi did not fail: %+v", report.Findings)
	}
	if err := install.Install(install.Options{Adapter: opts.Adapter, BushiPath: opts.BushiPath, Out: io.Discard}); err != nil {
		t.Fatal(err)
	}
	if report, err = Run(opts); err != nil || report.Failed() {
		t.Fatalf("after install: failed %v, err %v: %+v", report.Failed(), err, report.Findings)
	}
	ids := map[string]bool{}
	for _, f := range report.Findings {
		ids[f.ID] = true
	}
	for _, id := range []string{"manifest", "artifacts", "existing-instructions", "hook-log", "hook-denials"} {
		if !ids[id] {
			t.Errorf("report lacks %s: %+v", id, report.Findings)
		}
	}
}

func TestHookLogFinding(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 11, 28, 10, 0, 0, 0, time.UTC)
	if f := hookLogFinding(dir, now); f.ID != "hook-log" || f.Level != check.OK {
		t.Errorf("no log: %+v", f)
	}
	if err := hooklog.Append(dir, now.Add(-30*24*time.Hour), "session-start", "too old"); err != nil {
		t.Fatal(err)
	}
	if f := hookLogFinding(dir, now); f.Level != check.OK {
		t.Errorf("only an old error: %+v", f)
	}
	for _, msg := range []string{"first", "last"} {
		if err := hooklog.Append(dir, now.Add(-time.Hour), "post-tool-use", msg); err != nil {
			t.Fatal(err)
		}
	}
	f := hookLogFinding(dir, now)
	if f.Level != check.Warn || !strings.Contains(f.Message, "2 hook errors") || !strings.Contains(f.Message, "post-tool-use last") || !strings.Contains(f.Remedy, hooklog.Path(dir)) {
		t.Errorf("recent errors: %+v", f)
	}
	if !slices.Contains(f.Consumers, check.Doctor) {
		t.Errorf("finding is not shown by doctor: %+v", f)
	}
}

func TestDenialFindingListsRulesRefusedThreeTimesInAWeek(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	if f := denialFinding(dir, now); f.ID != "hook-denials" || f.Level != check.OK || f.Message != "no hook rule refused a call 3 or more times in the last 7 days" {
		t.Errorf("no ledger: %+v", f)
	}
	at := func(age time.Duration, rule string, n int) {
		for range n {
			if err := hooklog.AppendDenials(dir, []hooklog.Denial{{Time: now.Add(-age), Session: "s1", Event: "pre-tool-use-bash", Rule: rule}}); err != nil {
				t.Fatal(err)
			}
		}
	}
	at(8*24*time.Hour, "commit-subject", 3)
	at(time.Hour, "commit-subject", 2)
	at(time.Hour, "plan-gate", 2)
	for range 3 {
		if err := hooklog.AppendDenials(dir, []hooklog.Denial{{Time: now, Rule: "launch-prompt", Notice: true}}); err != nil {
			t.Fatal(err)
		}
	}
	if f := denialFinding(dir, now); f.Level != check.OK {
		t.Errorf("no rule at 3 within the week: %+v", f)
	}
	at(time.Hour, "plan-gate", 2)
	at(6*24*time.Hour, "stop-risk-line", 3)
	f := denialFinding(dir, now)
	if f.Level != check.Warn || f.Message != "hook rules that refused a call 3 or more times in the last 7 days: plan-gate 4, stop-risk-line 3" || !strings.Contains(f.Remedy, hooklog.DenialsPath(dir)) {
		t.Errorf("repeated rules: %+v", f)
	}
	if !slices.Contains(f.Consumers, check.Doctor) {
		t.Errorf("finding is not shown by doctor: %+v", f)
	}
}

func TestDenialFindingSkipsOldEntriesAndGarbage(t *testing.T) {
	dir := t.TempDir()
	now := time.Date(2026, 12, 6, 10, 0, 0, 0, time.UTC)
	for _, d := range []struct {
		age  time.Duration
		rule string
	}{{time.Hour, "a"}, {2 * time.Hour, "a"}, {8 * 24 * time.Hour, "a"}, {time.Hour, "b"}, {3 * time.Hour, "b"}, {5 * 24 * time.Hour, "b"}} {
		if err := hooklog.AppendDenials(dir, []hooklog.Denial{{Time: now.Add(-d.age), Session: "s1", Event: "stop", Rule: d.rule}}); err != nil {
			t.Fatal(err)
		}
	}
	f, err := os.OpenFile(hooklog.DenialsPath(dir), os.O_APPEND|os.O_WRONLY, 0)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("not json at all\n"); err != nil {
		t.Fatal(err)
	}
	f.Close()
	if got := denialFinding(dir, now); got.Level != check.Warn || got.Message != "hook rules that refused a call 3 or more times in the last 7 days: b 3" {
		t.Errorf("finding = %+v; want exactly b 3", got)
	}
}

func TestTextPrintsOneLinePerCheckWithItsRemedy(t *testing.T) {
	report := Report{Findings: []check.Finding{
		{ID: "claude-version", Level: check.OK, Message: "Claude Code 2.1.332"},
		{ID: "same-purpose-skill", Level: check.Warn, Message: "skills/a duplicates bushi-a", Remedy: "remove skills/a"},
		{ID: "same-purpose-skill", Level: check.Warn, Message: "skills/b duplicates bushi-b", Remedy: "remove skills/b"},
		{ID: "manifest", Level: check.Fail, Message: "manifest unreadable", Remedy: "run bushi install"},
	}}
	var out bytes.Buffer
	report.WriteText(&out)
	want := "ok    claude-version      Claude Code 2.1.332\n" +
		"warn  same-purpose-skill  2 findings\n" +
		"        skills/a duplicates bushi-a\n" +
		"          fix: remove skills/a\n" +
		"        skills/b duplicates bushi-b\n" +
		"          fix: remove skills/b\n" +
		"fail  manifest            manifest unreadable\n" +
		"          fix: run bushi install\n" +
		"\n1 ok, 1 warn, 1 fail\n"
	if out.String() != want {
		t.Errorf("text =\n%s\nwant\n%s", out.String(), want)
	}
	if strings.Count(out.String(), "same-purpose-skill") != 1 {
		t.Error("a check with several findings printed more than one line")
	}
}
