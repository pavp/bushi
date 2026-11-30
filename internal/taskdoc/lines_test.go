package taskdoc

import (
	"strings"
	"testing"
)

func TestSpecAndTaskLines(t *testing.T) {
	tests := []struct {
		name, old, new string
		want           string
	}{
		{"spec line malformed", "- S1: \"the user's words\"", "- Spec 1: words", "- S<n>: <text>"},
		{"duplicate spec", "- S1: \"the user's words\"", "- S1: a\n- S1: b", "S1 is defined more than once"},
		{"task line malformed", "- [ ] T1 S1 parse: parse the document. Route: inline.", "- [ ] parse the document", "- [ ] T1 S1,S2 <name>: <what>. Route: inline."},
		{"unknown status", "- [ ] T1", "- [~] T1", "[ ] or [x]"},
		{"sub-bullet under a task", "Route: inline.\n", "Route: inline.\n  - detail\n", "no sub-bullets"},
		{"missing route", " Route: inline.", "", "Route: inline. or Route: delegated."},
		{"done without commit", "- [ ] T1 S1 parse: parse the document. Route: inline.", "- [x] T1 S1 parse: parse the document. Route: inline.", "Commit <sha>."},
		{"uncommitted is not a commit", "- [ ] T1 S1 parse: parse the document. Route: inline.", "- [x] T1 S1 parse: parse the document. Route: inline. Commit uncommitted.", "Commit <sha>."},
		{"duplicate task", "Route: inline.\n", "Route: inline.\n- [ ] T1 S1 again: again. Route: inline.\n", "T1 is defined more than once"},
		{"unknown spec reference", "- [ ] T1 S1 parse", "- [ ] T1 S1,S9 parse", "S9, which ## Specs does not define"},
		{"spec range past the specs", "- [ ] T1 S1 parse", "- [ ] T1 S1-S2 parse", "S2, which ## Specs does not define"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := strings.Replace(validFrontmatter+validBody, tt.old, tt.new, 1)
			if src == validFrontmatter+validBody {
				t.Fatalf("replacement %q not found", tt.old)
			}
			r := Check("demo", []byte(src))
			if !strings.Contains(texts(r.Errors), tt.want) {
				t.Errorf("errors %q lack %q", texts(r.Errors), tt.want)
			}
		})
	}
}

func TestTaskLinesThatPass(t *testing.T) {
	tests := []struct{ name, line string }{
		{"delegated", "- [ ] T1 S1 parse: parse it. Route: delegated."},
		{"route reason and trailing text", "- [x] T1 S1 check-shape: Finding id. Route: inline (sequential chain, no writer reason). Commit 4f6025d (74). Risk: none."},
		{"spec range", "- [ ] T1 S1-S1 parse: parse it. Route: inline."},
		{"reopened with several commits", "- [x] T1 S1 parse: parse it. Route: inline. Commits 4f6025d, 1aacd39."},
		{"parked", "- [?] T1 S1 parse: parse it. Route: inline."},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			src := strings.Replace(validFrontmatter+validBody, "- [ ] T1 S1 parse: parse the document. Route: inline.", tt.line, 1)
			if r := Check("demo", []byte(src)); len(r.Errors) != 0 {
				t.Fatalf("errors %v", r.Errors)
			}
		})
	}
}

func TestMultiLineSpecsPass(t *testing.T) {
	src := strings.Replace(validFrontmatter+validBody, "- S1: \"the user's words\"", "- S1: the user wrote:\n  \"first line\n  second line\"\n```\nverbatim block\n```", 1)
	if r := Check("demo", []byte(src)); len(r.Errors) != 0 {
		t.Fatalf("errors %v", r.Errors)
	}
}

func TestNextTaskSkipsParkedTasks(t *testing.T) {
	src := []byte("- [x] T1 S1 a: a. Route: inline.\n- [?] T2 S1 b: b. Route: inline.\n- [ ] T3 S1 c: c. Route: inline.\n")
	if got, ok := NextTask(src); !ok || got.ID != "T3" {
		t.Errorf("next %v %v, want T3: T2 waits on the user", got, ok)
	}
	if !Tasks(src)[1].Parked || Tasks(src)[1].Done {
		t.Errorf("T2 %+v, want parked and not done", Tasks(src)[1])
	}
	if _, ok := NextTask([]byte("- [?] T1 S1 a: a. Route: inline.\n")); ok {
		t.Error("a document whose only open task is parked has a next task")
	}
}
