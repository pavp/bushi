package doctor

import (
	"bytes"
	"io"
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
	for _, id := range []string{"manifest", "artifacts", "existing-instructions", "hook-log"} {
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
