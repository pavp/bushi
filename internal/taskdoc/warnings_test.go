package taskdoc

import (
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/content"
)

func TestScaffoldPassesUnfilled(t *testing.T) {
	src := Scaffold{Name: "demo", Branch: "feat/demo", Base: "main", BaseCommit: "b850a76", Test: "go test ./...", Created: "2026-11-28", Budget: "400", BudgetSource: "default"}.Render()
	r := Check("demo", []byte(src))
	if len(r.Errors) != 0 {
		t.Fatalf("errors %v", r.Errors)
	}
	if len(r.Warnings) == 0 {
		t.Error("an unfilled scaffold should warn about its empty sections")
	}
	for _, want := range []string{"- S1 [test]: ", "- [ ] T1 S1 <name>: <what>. Route: inline.", "Commit <sha>.", "- L1 <YYYY-MM-DD> user: "} {
		if !strings.Contains(src, want) {
			t.Errorf("scaffold lacks %q", want)
		}
	}
}

func TestScaffoldCarriesTheWholeGrammar(t *testing.T) {
	src := Scaffold{Name: "demo"}.Render()
	for _, f := range content.TaskFrontmatter {
		// thread: is written only into a thread's own document, never by bushi task new.
		if f.Key != "thread" && !strings.Contains(src, "\n"+f.Key+":") {
			t.Errorf("scaffold lacks frontmatter key %q", f.Key)
		}
	}
	for _, s := range Sections {
		if !strings.Contains(src, "\n## "+s+"\n") {
			t.Errorf("scaffold lacks ## %s", s)
		}
	}
}

func TestStructuralErrorsCarryTheSkeleton(t *testing.T) {
	tests := []struct{ name, src string }{
		{"no frontmatter", "just some notes\n"},
		{"missing section", strings.Replace(validFrontmatter+validBody, "## Scope\n", "", 1)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := Check("demo", []byte(tt.src)).Report("demo")
			if !strings.Contains(got, "## Specs") || !strings.Contains(got, "task: demo") || !strings.Contains(got, "Route: inline.") {
				t.Errorf("report lacks the skeleton:\n%s", got)
			}
		})
	}
}

func TestLineErrorsDoNotRepeatTheSkeleton(t *testing.T) {
	src := strings.Replace(validFrontmatter+validBody, "Route: inline.", "", 1)
	if got := Check("demo", []byte(src)).Report("demo"); strings.Contains(got, "task: demo") {
		t.Errorf("a line error should not carry the skeleton:\n%s", got)
	}
}

func TestWarnings(t *testing.T) {
	tests := []struct {
		name, old, new string
		want           string
	}{
		{"status subsection in notes", "### Forecast basis", "### Progress 2026-11-28", "record it as a Log entry"},
		{"spec no task references", "- S1 [test]: \"the user's words\"", "- S1 [test]: \"the user's words\"\n- S2 [test]: \"more words\"", "S2 is not referenced by any task"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := strings.Replace(validFrontmatter+validBody, tt.old, tt.new, 1)
			if src == validFrontmatter+validBody {
				t.Fatalf("replacement %q not found", tt.old)
			}
			r := Check("demo", []byte(src))
			if len(r.Errors) != 0 {
				t.Fatalf("errors %v", r.Errors)
			}
			if !strings.Contains(texts(r.Warnings), tt.want) {
				t.Errorf("warnings %q lack %q", texts(r.Warnings), tt.want)
			}
		})
	}
}

func TestAllDoneWithoutClosingEvidenceWarns(t *testing.T) {
	src := strings.Replace(validFrontmatter+validBody, "- [ ] T1 S1 parse: parse the document. Route: inline.", "- [x] T1 S1 parse: parse the document. Route: inline. Commit 1a2b3c4.", 1) + "- L2 2026-11-28 decision [T1]: closed\n"
	r := Check("demo", []byte(src))
	if len(r.Errors) != 0 || !strings.Contains(texts(r.Warnings), "closing proof") {
		t.Fatalf("errors %v warnings %v", r.Errors, r.Warnings)
	}
}

func TestClosingEvidenceSilencesTheWarning(t *testing.T) {
	src := strings.Replace(validFrontmatter+validBody, "- [ ] T1 S1 parse: parse the document. Route: inline.", "- [x] T1 S1 parse: parse the document. Route: inline. Commit 1a2b3c4.", 1) + "- L2 2026-11-28 evidence [T1,S1]: go test ./... ok\n"
	if r := Check("demo", []byte(src)); len(r.Errors) != 0 || len(r.Warnings) != 0 {
		t.Fatalf("errors %v warnings %v", r.Errors, r.Warnings)
	}
}

func TestASpecDroppedInTheLogIsNotReportedAsUnreferenced(t *testing.T) {
	src := strings.Replace(validFrontmatter+validBody, "- S1 [test]: \"the user's words\"", "- S1 [test]: \"the user's words\"\n- S2 [test]: \"more words\"", 1)
	src = strings.Replace(src, "- L1 2026-11-28 user: \"the user's words\"\n", "- L1 2026-11-28 user: \"the user's words\"\n- L2 2026-11-28 decision [S2]: dropped, the user moved it to another milestone\n", 1)
	r := Check("demo", []byte(src))
	if len(r.Errors) != 0 {
		t.Fatalf("errors %v", r.Errors)
	}
	if strings.Contains(texts(r.Warnings), "S2 is not referenced") {
		t.Errorf("a spec whose drop is recorded in the Log is still reported: %v", r.Warnings)
	}
	for _, other := range []string{"decision:", "note [S2]:", "change [S2]:", "evidence [S2]:"} {
		changed := strings.Replace(src, "decision [S2]:", other, 1)
		if r := Check("demo", []byte(changed)); !strings.Contains(texts(r.Warnings), "decision [S2]: <why it is dropped>") {
			t.Errorf("a %q entry silenced the warning: %v", other, r.Warnings)
		}
	}
}

func dropSrc(extraLog string) string {
	src := strings.Replace(validFrontmatter+validBody, "- S1 [test]: \"the user's words\"", "- S1 [test]: \"the user's words\"\n- S2 [test]: \"more words\"", 1)
	return strings.Replace(src, "- L1 2026-11-28 user: \"the user's words\"\n", "- L1 2026-11-28 user: \"the user's words\"\n"+extraLog, 1)
}

func dropWarnings(t *testing.T, src string) string {
	t.Helper()
	r := Check("demo", []byte(src))
	if len(r.Errors) != 0 {
		t.Fatalf("errors %v", r.Errors)
	}
	return texts(r.Warnings)
}

func TestADropDecisionVariants(t *testing.T) {
	cases := []struct {
		log      string
		silenced bool
	}{
		{"- L2 2026-11-28 decision [S2]: dropped\n", true},
		{"- L2 2026-11-28 decision [S1,S2]: dropped\n", true},
		{"- L2 2026-11-28 decision [T1]: S2 dropped\n", false},
		{"- L2 2026-11-28 decision: S2 dropped\n", false},
		{"- L2 2026-11-28 note [S2]: dropped\n", false},
		{"\n```\n- L2 2026-11-28 decision [S2]: dropped\n```\n", false},
	}
	for _, c := range cases {
		w := dropWarnings(t, dropSrc(c.log))
		has := strings.Contains(w, "S2 is not referenced")
		if has == c.silenced {
			t.Errorf("log %q: warnings %s", c.log, w)
		}
		if has && !strings.Contains(w, "decision [S2]: <why it is dropped>") {
			t.Errorf("message lacks copyable form: %s", w)
		}
	}
}

// Out-of-scope check: fenced evidence and the "no evidence entry" warning.
// Evidence inside a code fence counts as it did before the drop rule.
func TestFencedEvidenceStillCountsForADoneSpec(t *testing.T) {
	src := strings.Replace(validFrontmatter+validBody, "- [ ] T1 S1 parse", "- [x] T1 S1 parse", 1)
	src = strings.Replace(src, "Route: inline.", "Route: inline. Commit abcdef1.", 1)
	src += "\n```\n- L2 2026-11-28 evidence [S1]: go test ok\n```\n"
	r := Check("demo", []byte(src))
	if strings.Contains(texts(r.Warnings), "no evidence entry is tagged [S1]") {
		t.Errorf("fenced evidence no longer counts: %s", texts(r.Warnings))
	}
}
