package taskdoc

import (
	"strings"
	"testing"
)

// kindDoc returns a valid document whose S1 line and task line are replaced, with extra Log lines appended.
func kindDoc(spec, task string, log ...string) []byte {
	body := strings.Replace(validBody, "- S1 [test]: \"the user's words\"", spec, 1)
	body = strings.Replace(body, "- [ ] T1 S1 parse: parse the document. Route: inline.", task, 1)
	for _, l := range log {
		body += l + "\n"
	}
	return with(validFrontmatter, body)
}

const openTask = "- [ ] T1 S1 parse: parse the document. Route: inline."
const doneTask = "- [x] T1 S1 parse: parse the document. Route: inline. Commit 1a2b3c4"

func TestEveryCheckKindIsAccepted(t *testing.T) {
	for _, k := range []string{"none", "test", "same", "demo", "walk"} {
		r := Check("demo", kindDoc("- S1 ["+k+"]: \"words\"", openTask))
		if len(r.Errors) != 0 || len(r.Warnings) != 0 {
			t.Errorf("[%s]: errors %v, warnings %v", k, r.Errors, r.Warnings)
		}
	}
}

func TestAnUnknownCheckKindIsAnError(t *testing.T) {
	r := Check("demo", kindDoc("- S1 [visual]: \"words\"", openTask))
	if len(r.Errors) != 1 || !strings.Contains(r.Errors[0].Text, "S1 has check kind [visual]") || !strings.Contains(r.Errors[0].Text, "none, test, same, demo or walk") {
		t.Errorf("errors = %v", r.Errors)
	}
}

func TestASpecWithoutAKindWarnsWhileTasksAreOpen(t *testing.T) {
	r := Check("demo", kindDoc("- S1: \"words\"", openTask))
	if len(r.Errors) != 0 || len(r.Warnings) != 1 || !strings.Contains(r.Warnings[0].Text, "S1 has no check kind") {
		t.Errorf("errors %v, warnings %v", r.Errors, r.Warnings)
	}
}

func TestAFinishedDocumentWithoutKindsStaysQuiet(t *testing.T) {
	r := Check("demo", kindDoc("- S1: \"words\"", doneTask, "- L2 2026-11-28 evidence [T1]: go test ./... ok"))
	if len(r.Errors) != 0 || len(r.Warnings) != 0 {
		t.Errorf("errors %v, warnings %v", r.Errors, r.Warnings)
	}
}

func TestADoneTaskOnAShownKindNeedsItsEvidence(t *testing.T) {
	for _, k := range []string{"same", "demo", "walk"} {
		r := Check("demo", kindDoc("- S1 ["+k+"]: \"words\"", doneTask, "- L2 2026-11-28 evidence [T1]: go test ./... ok"))
		if len(r.Warnings) != 1 || !strings.Contains(r.Warnings[0].Text, "S1 is ["+k+"] and T1, its last task, is done, but no evidence entry is tagged [S1]") {
			t.Errorf("[%s]: warnings %v", k, r.Warnings)
		}
		r = Check("demo", kindDoc("- S1 ["+k+"]: \"words\"", doneTask, "- L2 2026-11-28 evidence [T1,S1]: compared base and branch, same"))
		if len(r.Errors) != 0 || len(r.Warnings) != 0 {
			t.Errorf("[%s] with evidence: errors %v, warnings %v", k, r.Errors, r.Warnings)
		}
	}
	if r := Check("demo", kindDoc("- S1 [none]: \"words\"", doneTask, "- L2 2026-11-28 evidence [T1]: go test ./... ok")); len(r.Warnings) != 0 {
		t.Errorf("[none]: warnings %v", r.Warnings)
	}
}

func TestADoneTestSpecNeedsTheEntryNamingItsTest(t *testing.T) {
	r := Check("demo", kindDoc("- S1 [test]: \"words\"", doneTask, "- L2 2026-11-28 evidence [T1]: go test ./... ok"))
	if len(r.Errors) != 0 || len(r.Warnings) != 1 || !strings.Contains(r.Warnings[0].Text, "S1 is [test] and T1, its last task, is done, but no evidence entry is tagged [S1]") || !strings.Contains(r.Warnings[0].Text, "the test that asserts it") {
		t.Errorf("errors %v, warnings %v", r.Errors, r.Warnings)
	}
	r = Check("demo", kindDoc("- S1 [test]: \"words\"", doneTask, "- L2 2026-11-28 evidence [T1,S1]: TestParse asserts it, ok"))
	if len(r.Errors) != 0 || len(r.Warnings) != 0 {
		t.Errorf("with evidence: errors %v, warnings %v", r.Errors, r.Warnings)
	}
}

func TestASpecWithAnOpenTaskNeedsNoEvidenceYet(t *testing.T) {
	r := Check("demo", kindDoc("- S1 [walk]: \"words\"", doneTask+"\n- [ ] T2 S1 more: finish it. Route: inline."))
	if len(r.Errors) != 0 || len(r.Warnings) != 0 {
		t.Errorf("errors %v, warnings %v", r.Errors, r.Warnings)
	}
}

func TestScaffoldShowsTheCheckKinds(t *testing.T) {
	if src := (Scaffold{Name: "demo"}).Render(); !strings.Contains(src, "- S1 [test]: <the user's exact words") || !strings.Contains(src, "none, test, same, demo or walk") {
		t.Errorf("scaffold lacks the check kinds:\n%s", src)
	}
}

func TestAnEvidenceTagOnANoteDoesNotCount(t *testing.T) {
	r := Check("demo", kindDoc("- S1 [test]: \"words\"", doneTask, "- L2 2026-11-28 note [S1]: TestParse asserts it, ok", "- L3 2026-11-28 evidence [T1]: go test ./... ok"))
	if len(r.Warnings) != 1 || !strings.Contains(r.Warnings[0].Text, "S1 is [test] and T1, its last task, is done, but no evidence entry is tagged [S1]") {
		t.Errorf("errors %v, warnings %v", r.Errors, r.Warnings)
	}
}

func TestEachDoneTestSpecOfATaskNeedsItsOwnEntry(t *testing.T) {
	r := Check("demo", kindDoc("- S1 [test]: \"one\"\n- S2 [test]: \"two\"", "- [x] T1 S1,S2 parse: parse the document. Route: inline. Commit 1a2b3c4", "- L2 2026-11-28 evidence [T1,S2]: TestTwo asserts it, ok"))
	if len(r.Errors) != 0 || len(r.Warnings) != 1 || !strings.Contains(r.Warnings[0].Text, "S1 is [test] and T1, its last task, is done, but no evidence entry is tagged [S1]") {
		t.Errorf("errors %v, warnings %v", r.Errors, r.Warnings)
	}
}

func TestATestSpecWithAnOpenTaskNeedsNoEvidenceYet(t *testing.T) {
	r := Check("demo", kindDoc("- S1 [test]: \"words\"", doneTask+"\n- [ ] T2 S1 more: finish it. Route: inline."))
	if len(r.Errors) != 0 || len(r.Warnings) != 0 {
		t.Errorf("errors %v, warnings %v", r.Errors, r.Warnings)
	}
}
