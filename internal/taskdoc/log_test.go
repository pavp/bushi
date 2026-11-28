package taskdoc

import (
	"strings"
	"testing"
)

func TestLogLines(t *testing.T) {
	tests := []struct {
		name, old, new string
		want           string
	}{
		{"log line malformed", "- L1 2026-11-28 user:", "- L1 (2026-11-28) user:", "- L<n> <YYYY-MM-DD> <kind> [T#,S#]: <text>"},
		{"unknown kind", "- L1 2026-11-28 user:", "- L1 2026-11-28 progress:", "user, decision, evidence, change, blocker or note"},
		{"first entry not the user", "- L1 2026-11-28 user:", "- L1 2026-11-28 note:", "L1 is the user's original request"},
		{"numbers skip", "user: \"the user's words\"\n", "user: \"the user's words\"\n- L3 2026-11-28 note: later\n", "L3 follows L1"},
		{"dates go back", "user: \"the user's words\"\n", "user: \"the user's words\"\n- L2 2026-11-27 note: earlier\n", "dates never decrease"},
		{"change without spec", "user: \"the user's words\"\n", "user: \"the user's words\"\n- L2 2026-11-28 change [T1]: scope moved\n", "change entry references the spec"},
		{"unknown reference", "user: \"the user's words\"\n", "user: \"the user's words\"\n- L2 2026-11-28 decision [T7]: why\n", "T7, which the document does not define"},
		{"task line outside tasks", "- free notes", "- [ ] T2 S1 stray: stray. Route: inline.", "task line outside ## Tasks"},
		{"log line outside log", "- free notes", "- L9 2026-11-28 note: stray", "Log entry outside ## Log"},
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

func TestLogEntriesThatPass(t *testing.T) {
	more := "user: \"the user's words\"\n- L2 2026-11-28 change [S1,T1]: the user narrowed S1\n  continued on an indented line\n- L3 2026-11-29 evidence [T1]: go test ./... ok\n"
	src := strings.Replace(validFrontmatter+validBody, "user: \"the user's words\"\n", more, 1)
	if r := Check("demo", []byte(src)); len(r.Errors) != 0 {
		t.Fatalf("errors %v", r.Errors)
	}
}
