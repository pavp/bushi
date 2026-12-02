package taskdoc

import (
	"fmt"
	"strings"
	"testing"
)

func TestLogLines(t *testing.T) {
	tests := []struct {
		name, old, new string
		want           string
	}{
		{"log line malformed", "- L1 2026-11-28 user:", "- L1 (2026-11-28) user:", "- L<n> <YYYY-MM-DD> <kind> [T#,S#]: <text>"},
		{"unknown kind", "- L1 2026-11-28 user:", "- L1 2026-11-28 progress:", "user, decision, evidence, change, blocker, checkpoint, note or approval"},
		{"first entry not the user", "- L1 2026-11-28 user:", "- L1 2026-11-28 note:", "L1 is the user's original request"},
		{"numbers skip", "user: \"the user's words\"\n", "user: \"the user's words\"\n- L3 2026-11-28 note: later\n", "L3 follows L1"},
		{"dates go back", "user: \"the user's words\"\n", "user: \"the user's words\"\n- L2 2026-11-27 note: earlier\n", "dates never decrease"},
		{"change without spec", "user: \"the user's words\"\n", "user: \"the user's words\"\n- L2 2026-11-28 change [T1]: scope moved\n", "change entry references the spec"},
		{"change without spec points to decision", "user: \"the user's words\"\n", "user: \"the user's words\"\n- L2 2026-11-28 change [T1]: scope moved\n", "when no spec's wording changes, log it as decision [T#]"},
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
	more := "user: \"the user's words\"\n- L2 2026-11-28 change [S1,T1]: the user narrowed S1\n  continued on an indented line\n- L3 2026-11-29 evidence [T1]: go test ./... ok\n- L4 2026-11-29 checkpoint [T1]: stop after T1 for review\n"
	src := strings.Replace(validFrontmatter+validBody, "user: \"the user's words\"\n", more, 1)
	if r := Check("demo", []byte(src)); len(r.Errors) != 0 {
		t.Fatalf("errors %v", r.Errors)
	}
}

func TestOpenCheckpoint(t *testing.T) {
	doc := func(entries ...string) []byte {
		return []byte("---\ntask: x\n---\n\n## Tasks\n\n- [ ] T1 S1 a: a. Route: inline.\n\n## Log\n\n" + strings.Join(entries, "\n") + "\n")
	}
	tests := []struct {
		name     string
		src      []byte
		id, text string
		open     bool
	}{
		{"none", doc("- L1 2026-11-29 user: build it"), "", "", false},
		{"open", doc("- L1 2026-11-29 user: build it", "- L2 2026-11-29 checkpoint [T1]: stop after T1 so I can review", "- L3 2026-11-29 evidence [T1]: go test ok"), "L2", "stop after T1 so I can review", true},
		{"an unrelated user entry does not close it", doc("- L1 2026-11-29 user: build it", "- L2 2026-11-29 checkpoint: stop after T1", "- L3 2026-11-30 user: \"the incident is fine\""), "L2", "stop after T1", true},
		{"closed when honoured", doc("- L1 2026-11-29 user: build it", "- L2 2026-11-29 checkpoint: stop after T1", "- L3 2026-11-30 note [T1]: stopped after T1 as asked; closes L2"), "", "", false},
		{"closed by an explicit continue", doc("- L1 2026-11-29 user: build it", "- L2 2026-11-29 checkpoint: stop after T1", "- L3 2026-11-30 user: \"sigue\"; closes L2"), "", "", false},
		{"closing another entry leaves it open", doc("- L1 2026-11-29 user: build it", "- L2 2026-11-29 checkpoint: stop after T1", "- L3 2026-11-30 note: closes L20"), "L2", "stop after T1", true},
		{"closed and listed forms", doc("- L1 2026-11-29 user: a", "- L2 2026-11-29 checkpoint: first", "- L3 2026-11-29 checkpoint: second", "- L4 2026-11-29 checkpoint: third", "- L5 2026-11-29 note: Closed L4", "- L6 2026-11-29 note: closing L2, L3"), "", "", false},
		{"an older open one shows when the later one closed", doc("- L1 2026-11-29 user: a", "- L2 2026-11-29 checkpoint: first", "- L3 2026-11-29 checkpoint: second", "- L4 2026-11-29 note: closes L3"), "L2", "first", true},
		{"the last one counts", doc("- L1 2026-11-29 user: a", "- L2 2026-11-29 checkpoint: first", "- L3 2026-11-29 user: ok", "- L4 2026-11-29 checkpoint: second"), "L4", "second", true},
		{"a fenced checkpoint", doc("- L1 2026-11-29 user: a", "```", "- L9 2026-11-29 checkpoint: example only", "```"), "", "", false},
		{"a fenced user entry does not close it", doc("- L1 2026-11-29 user: a", "- L2 2026-11-29 checkpoint: stop here", "  ```", "- L3 2026-11-29 user: quoted", "  ```"), "L2", "stop here", true},
		{"a checkpoint outside the Log", []byte("---\ntask: x\n---\n\n## Notes\n\n- L2 2026-11-29 checkpoint: stray\n\n## Log\n\n- L1 2026-11-29 user: a\n"), "", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			id, text, open := OpenCheckpoint(tt.src)
			if id != tt.id || text != tt.text || open != tt.open {
				t.Errorf("OpenCheckpoint = %q, %q, %v; want %q, %q, %v", id, text, open, tt.id, tt.text, tt.open)
			}
		})
	}
}

func TestCheckWarnsWhenACheckpointOutlivesAUserEntry(t *testing.T) {
	doc := func(entries ...string) []byte {
		return []byte("---\ntask: x\n---\n\n## Tasks\n\n- [ ] T1 S1 a: a. Route: inline.\n\n## Log\n\n" + strings.Join(entries, "\n") + "\n")
	}
	want := `checkpoint L2 is still open after user entry L3; if the stop was honoured or the user continued, append an entry saying "closes L2"`
	warned := func(src []byte) bool {
		for _, w := range Check("x", src).Warnings {
			if strings.Contains(w.Text, want) {
				return true
			}
		}
		return false
	}
	if !warned(doc("- L1 2026-11-29 user: a", "- L2 2026-11-29 checkpoint: stop after T1", "- L3 2026-11-29 user: \"sigue\"")) {
		t.Errorf("no warning for a checkpoint a user entry follows: %v", Check("x", doc("- L1 2026-11-29 user: a", "- L2 2026-11-29 checkpoint: stop after T1", "- L3 2026-11-29 user: \"sigue\"")).Warnings)
	}
	if warned(doc("- L1 2026-11-29 user: a", "- L2 2026-11-29 checkpoint: stop after T1", "- L3 2026-11-29 user: \"sigue\"; closes L2")) {
		t.Error("warned about a checkpoint the user entry closes")
	}
	if warned(doc("- L1 2026-11-29 user: a", "- L2 2026-11-29 checkpoint: stop after T1", "- L3 2026-11-29 user: \"sigue\"", "- L4 2026-11-29 decision: the user continued; closed L2")) {
		t.Error("warned about a checkpoint a later entry closes")
	}
	if warned(doc("- L1 2026-11-29 user: a", "- L2 2026-11-29 checkpoint: stop after T1", "- L3 2026-11-29 note: T1 tests pass")) {
		t.Error("warned without a later user entry")
	}
}

func TestEntriesKeptBelowTheArchiveLine(t *testing.T) {
	doc := func(marker string, nums ...int) []byte {
		var b strings.Builder
		b.WriteString(string(sizedDoc(1, 0)))
		b.WriteString("  L2-L30 are archived in .bushi/tasks/archive/x.md" + marker + "\n")
		for _, n := range nums {
			fmt.Fprintf(&b, "- L%d 2026-11-28 note: entry %d\n", n, n)
		}
		return []byte(b.String())
	}
	for _, tt := range []struct {
		marker string
		nums   []int
		valid  bool
	}{
		{keptBelow, []int{5, 9, 31, 32, 33, 34, 35}, true},
		{keptBelow, []int{30, 31, 32, 33}, true},
		{keptBelow, []int{5, 32}, false},
		{keptBelow, []int{7, 5, 31}, false},
		{keptBelow, []int{5, 5, 31}, false},
		{keptBelow, []int{31, 32, 5, 33}, false},
		{keptBelow, []int{5, 31, 33}, false},
		{"", []int{5, 31}, false},
	} {
		r := Check("x", doc(tt.marker, tt.nums...))
		if valid := len(r.Errors) == 0; valid != tt.valid {
			t.Errorf("%v under %q: errors %v, want valid %v", tt.nums, "L2-L30 are archived in ..."+tt.marker, r.Errors, tt.valid)
		}
	}
}
