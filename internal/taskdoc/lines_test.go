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
		{"spec line malformed", "- S1 [test]: \"the user's words\"", "- Spec 1: words", "- S<n> [test]: <criterion>"},
		{"duplicate spec", "- S1 [test]: \"the user's words\"", "- S1: a\n- S1: b", "S1 is defined more than once"},
		{"task line malformed", "- [ ] T1 S1 parse: parse the document. Route: inline.", "- [ ] parse the document", "- [ ] T1 S1,S2 <name>: <what>. Route: <inline|delegated>."},
		{"unknown status", "- [ ] T1", "- [~] T1", "[ ] or [x]"},
		{"sub-bullet under a task", "Route: inline.\n", "Route: inline.\n  - detail\n", "no sub-bullets"},
		{"missing route", " Route: inline.", "", "end the line with Route: <inline|delegated>."},
		{"done without commit", "- [ ] T1 S1 parse: parse the document. Route: inline.", "- [x] T1 S1 parse: parse the document. Route: inline.", "Commit <sha>."},
		{"uncommitted is not a commit", "- [ ] T1 S1 parse: parse the document. Route: inline.", "- [x] T1 S1 parse: parse the document. Route: inline. Commit uncommitted.", "Commit <sha>."},
		{"duplicate task", "Route: inline.\n", "Route: inline.\n- [ ] T1 S1 again: again. Route: inline.\n", "T1 is defined more than once"},
		{"unknown spec reference", "- [ ] T1 S1 parse", "- [ ] T1 S1,S9 parse", "S9, which ## Specs does not define"},
		{"spec range past the specs", "- [ ] T1 S1 parse", "- [ ] T1 S1-S2 parse", "S2, which ## Specs does not define"},
		{"name missing", "- [ ] T1 S1 parse:", "- [ ] T1 S1 :", "is not a task line"},
		{"commit after the name", "- [ ] T1 S1 parse:", "- [ ] T1 S1 parse (abc1234):", "is not a task line"},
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
		{"several words in the name", "- [ ] T1 S1 time and model: parse it. Route: inline."},
		{"parentheses in a one-word name", "- [ ] T1 S1 fix(x): parse it. Route: inline."},
		{"a one-word name ending in a dot", "- [ ] T1 S1 v2.: parse it. Route: inline."},
		{"a dot inside a word of several", "- [ ] T1 S1 bump v1.2 to v1.3: parse it. Route: inline."},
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

const ranLog = "- L1 2026-11-28 user: \"the user's words\"\n- L2 2026-11-28 evidence [T1]: 10 runs at 87b6eff, 10/10 pass.\n"

func runOnly(task, log string) string {
	src := strings.Replace(validFrontmatter+validBody, "- [ ] T1 S1 parse: parse the document. Route: inline.", task, 1)
	return strings.Replace(src, "- L1 2026-11-28 user: \"the user's words\"\n", log, 1)
}

func TestRunOnlyTasksCloseWithAnEvidenceEntry(t *testing.T) {
	const done = "- [x] T1 S1 runs: run the trial. Route: inline. "
	for _, tt := range []struct{ name, task, log string }{
		{"evidence entry tagged with the task", done + "No commit: evidence L2.", ranLog},
		{"several entries", done + "No commit: evidence L2, L3.", ranLog + "- L3 2026-11-29 evidence [T1,S1]: 2 more runs.\n"},
		{"an archived entry", done + "No commit: evidence L3.", "- L1 2026-11-28 user: \"the user's words\"\n  L2-L5 are archived in .bushi/tasks/archive/demo.md\n- L6 2026-11-29 note: after.\n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if r := Check("demo", []byte(runOnly(tt.task, tt.log))); len(r.Errors) != 0 {
				t.Fatalf("errors %v", r.Errors)
			}
		})
	}
	for _, tt := range []struct{ name, task, log, want string }{
		{"neither form", done, ranLog, "(never another task's), or No commit: evidence L<n>. when it only ran something and changed no file"},
		{"a user entry", done + "No commit: evidence L1.", ranLog, "T1 cites L1, which is not an evidence entry tagged [T1]"},
		{"an entry of another task", done + "No commit: evidence L2.", strings.Replace(ranLog, "[T1]", "[S1]", 1), "T1 cites L2, which is not an evidence entry tagged [T1]"},
		{"a missing entry", done + "No commit: evidence L9.", ranLog, "T1 cites L9, which is not an evidence entry tagged [T1]"},
		{"both forms", done + "Commit 87b6eff. No commit: evidence L2.", ranLog, "T1 has both Commit and No commit"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			r := Check("demo", []byte(runOnly(tt.task, tt.log)))
			if !strings.Contains(texts(r.Errors), tt.want) {
				t.Errorf("errors %q lack %q", texts(r.Errors), tt.want)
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

func TestTaskNameStopsAtASentenceEnd(t *testing.T) {
	for _, line := range []string{
		"- [x] T1 S1 parse it. Route: inline. Commit abc1234.",
		"- [ ] T1 S1 parse it. Route: inline.",
		"- [ ] T1 S1 parse it. Note: x. Route: inline.",
		"- [ ] T1 S1 parse it Route: inline.",
		"- [ ] T1 S1 parse it Route: delegated.",
		"- [ ] T1 S1 Route: inline.",
	} {
		t.Run(line, func(t *testing.T) {
			src := strings.Replace(validFrontmatter+validBody, "- [ ] T1 S1 parse: parse the document. Route: inline.", line, 1)
			r := Check("demo", []byte(src))
			if want := "is not a task line; " + taskForm; !strings.Contains(texts(r.Errors), want) {
				t.Errorf("errors %q lack %q", texts(r.Errors), want)
			}
			for _, task := range Tasks([]byte(src)) {
				if task.ID == "T1" {
					t.Errorf("Tasks read %+v from %q", task, line)
				}
			}
			if unread := UnreadTasks([]byte(src)); len(unread) != 1 || unread[0] != line {
				t.Errorf("unread %q, want only %q", unread, line)
			}
		})
	}
}

func TestTaskNameEndsAtTheFirstColon(t *testing.T) {
	src := []byte("## Tasks\n\n- [ ] T3 S3 time and model: what: more. Route: inline.\n- [ ] T4 S1 parse: parse it. Route: inline.\n- [ ] T5 S1 pick the Route: inline the table. Route: inline.\n")
	tasks := Tasks(src)
	if len(tasks) != 3 || tasks[0].ID != "T3" || tasks[0].Name != "time and model" || tasks[1].Name != "parse" || tasks[2].Name != "pick the Route" {
		t.Errorf("tasks %+v, want T3 named \"time and model\", T4 named \"parse\" and T5 named \"pick the Route\"", tasks)
	}
}
