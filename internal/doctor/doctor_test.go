package doctor

import (
	"bytes"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/check"
	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/plan"
)

type fakeAdapter struct{ findings []check.Finding }

func (fakeAdapter) RuntimeID() string                                           { return "fake" }
func (fakeAdapter) ConfigDir() string                                           { return "" }
func (fakeAdapter) RenderVersion() int                                          { return 1 }
func (a fakeAdapter) RuntimeChecks(string) []check.Finding                      { return a.findings }
func (fakeAdapter) Render(content.DesiredState, string) ([]plan.Desired, error) { return nil, nil }

var doctorOnly = []check.Consumer{check.Doctor}

func TestReportKeepsOnlyDoctorFindingsAndFailsOnAnyFail(t *testing.T) {
	report, err := Run(Options{Adapter: fakeAdapter{[]check.Finding{
		{ID: "a", Level: check.OK, Consumers: doctorOnly, Message: "fine"},
		{ID: "b", Level: check.Warn, Consumers: []check.Consumer{check.Install}, Message: "install only"},
		{ID: "c", Level: check.Warn, Consumers: doctorOnly, Message: "careful"},
	}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Findings) != 2 || report.Failed() {
		t.Errorf("report = %+v, failed %v; want a and c, not failed", report.Findings, report.Failed())
	}
	report.Findings = append(report.Findings, check.Finding{ID: "d", Level: check.Fail, Message: "broken"})
	if !report.Failed() {
		t.Error("a fail finding did not fail the report")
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
