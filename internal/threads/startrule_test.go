package threads

import (
	"strings"
	"testing"
)

const rulePlan = `---
task: x
threads: 1 2 3
after: 3:1 5:4
slices:
  - 1 one T1
  - 2 two T2
  - 3 three T3
  - 4 four T4
  - 5 five T5
---

Goal.

## Tasks

- [ ] T1 S1 one: a. Route: inline.
- [ ] T2 S1 two: b. Route: inline.
- [ ] T3 S1 three: c. Route: inline.
- [ ] T4 S1 four: d. Route: inline.
- [ ] T5 S1 five: e. Route: inline.

## Slices

- 1 400-500: a/**
- 2 400-500: b/**
- 3 100-200: c.go
- 4 400-500: d/**
- 5 10-20: e.go

## Notes
`

func thread(n int, state string, slices ...int) State {
	return State{Task: "x", Thread: n, Slices: slices, State: state}
}

func TestTheStartRule(t *testing.T) {
	edit := func(pairs ...string) string { return strings.NewReplacer(pairs...).Replace(rulePlan) }
	for _, c := range []struct {
		name   string
		plan   string
		k      int
		states []State
		cap    int
		want   string // "" starts; otherwise a part of the refusal
	}{
		{"an independent set beside another startable one", rulePlan, 1, nil, 2, ""},
		{"no threads line", edit("threads: 1 2 3\n", ""), 1, nil, 2, "has no threads: line"},
		{"no such set", rulePlan, 4, nil, 2, "no thread 4"},
		{"an unfinished dependency outside the set", rulePlan, 3, nil, 2, "slice 3 needs slice 1"},
		{"too small once its dependency is done", edit("- [ ] T1", "- [x] T1"), 3, nil, 2, "at least 100 lines"},
		{"a slice without files", edit("- 2 400-500: b/**\n", ""), 2, nil, 2, "slice 2 has no ## Slices line"},
		{"files a working thread holds", edit("- 1 400-500: a/**", "- 1 400-500: b/x.go"), 1, []State{thread(2, Working, 2)}, 2, "thread 2"},
		{"files the coordinator's slices hold", edit("- 1 400-500: a/**", "- 1 400-500: d/x.go"), 1, nil, 2, "slice 4"},
		{"nothing else runs at once", edit("threads: 1 2 3", "threads: 1", "after: 3:1 5:4", "after: 2:1 3:1 4:1 5:4"), 1, nil, 2, "nothing else"},
		{"the coordinator's independent slices run at once", edit("threads: 1 2 3", "threads: 1"), 1, nil, 2, ""},
		{"a working thread runs at once", edit("threads: 1 2 3", "threads: 1 2", "after: 3:1 5:4", "after: 3:1 4:1 5:4"), 1, []State{thread(2, Waiting, 2)}, 2, ""},
		{"the cap is reached", edit("threads: 1 2 3", "threads: 1 2 4"), 1, []State{thread(2, Working, 2), thread(3, Blocked, 4)}, 2, "the cap is 2"},
		{"a higher cap", edit("threads: 1 2 3", "threads: 1 2 4"), 1, []State{thread(2, Working, 2), thread(3, Blocked, 4)}, 3, ""},
		{"two threads ready and not cleaned", edit("threads: 1 2 3", "threads: 1 2 4"), 1, []State{thread(2, Ready, 2), thread(3, Ready, 4)}, 2, "ready and not yet cleaned"},
		{"another task's threads do not count", rulePlan, 1, []State{{Task: "y", Thread: 2, Slices: []int{2}, State: Working}, {Task: "y", Thread: 3, State: Working}}, 1, ""},
		{"a migration path", edit("- 1 400-500: a/**", "- 1 400-500: db/migrations/**"), 1, nil, 2, "migration"},
		{"another set whose files clash does not run beside", edit("threads: 1 2 3", "threads: 1 2", "- 2 400-500: b/**", "- 2 400-500: a/x.go", "- [ ] T3", "- [x] T3", "- [ ] T4", "- [x] T4", "- [ ] T5", "- [x] T5"), 1, nil, 2, "nothing else would run beside"},
		{"another set on a migration path does not run beside", edit("threads: 1 2 3", "threads: 1 2", "- 2 400-500: b/**", "- 2 400-500: db/migrations/**", "- [ ] T3", "- [x] T3", "- [ ] T4", "- [x] T4", "- [ ] T5", "- [x] T5"), 1, nil, 2, "nothing else would run beside"},
		{"another set does not run beside under a cap of 1", edit("threads: 1 2 3", "threads: 1 2", "- [ ] T3", "- [x] T3", "- [ ] T4", "- [x] T4", "- [ ] T5", "- [x] T5"), 1, nil, 1, "nothing else would run beside"},
		{"a coordinator slice without files", edit("- 4 400-500: d/**\n", ""), 1, nil, 2, "slice 4"},
		{"another set whose files clash with a coordinator slice does not run beside", edit("threads: 1 2 3", "threads: 1 2", "- [ ] T3", "- [x] T3", "- [ ] T5", "- [x] T5", "- 2 400-500: b/**", "- 2 400-500: d/x.go", "- 4 400-500: d/**", "- 4 10-20: d/**"), 1, nil, 2, "nothing else would run beside"},
		{"another set whose files clash does not run beside (*.go)", edit("threads: 1 2 3", "threads: 1 2", "- 2 400-500: b/**", "- 2 400-500: *.go", "- [ ] T3", "- [x] T3", "- [ ] T4", "- [x] T4", "- [ ] T5", "- [x] T5"), 1, nil, 2, "nothing else would run beside"},
		{"another set whose files clash does not run beside (a)", edit("threads: 1 2 3", "threads: 1 2", "- 2 400-500: b/**", "- 2 400-500: a", "- [ ] T3", "- [x] T3", "- [ ] T4", "- [x] T4", "- [ ] T5", "- [x] T5"), 1, nil, 2, "nothing else would run beside"},
		{"another set whose files clash does not run beside (b/**, a/y/z.go)", edit("threads: 1 2 3", "threads: 1 2", "- 2 400-500: b/**", "- 2 400-500: b/**, a/y/z.go", "- [ ] T3", "- [x] T3", "- [ ] T4", "- [x] T4", "- [ ] T5", "- [x] T5"), 1, nil, 2, "nothing else would run beside"},
		{"another set on a migration path does not run beside (migrations)", edit("threads: 1 2 3", "threads: 1 2", "- 2 400-500: b/**", "- 2 400-500: migrations", "- [ ] T3", "- [x] T3", "- [ ] T4", "- [x] T4", "- [ ] T5", "- [x] T5"), 1, nil, 2, "nothing else would run beside"},
		{"another set on a migration path does not run beside (b/**, db/migrations/001.sql)", edit("threads: 1 2 3", "threads: 1 2", "- 2 400-500: b/**", "- 2 400-500: b/**, db/migrations/001.sql", "- [ ] T3", "- [x] T3", "- [ ] T4", "- [x] T4", "- [ ] T5", "- [x] T5"), 1, nil, 2, "nothing else would run beside"},
		{"a finished coordinator slice without a line", edit("- 4 400-500: d/**\n", "", "- [ ] T4", "- [x] T4"), 1, nil, 2, ""},
		{"the coordinator's independent slices run beside under a cap of 1", edit("threads: 1 2 3", "threads: 1 2", "- [ ] T3", "- [x] T3"), 1, nil, 1, ""},
	} {
		err := StartRule([]byte(c.plan), c.k, c.states, c.cap)
		switch {
		case c.want == "" && err != nil:
			t.Errorf("%s: refused: %v", c.name, err)
		case c.want != "" && err == nil:
			t.Errorf("%s: started, want a refusal naming %q", c.name, c.want)
		case c.want != "" && !strings.Contains(err.Error(), c.want):
			t.Errorf("%s: refusal %q does not name %q", c.name, err, c.want)
		}
	}
}

func TestEveryRefusalSaysWhatToDoNext(t *testing.T) {
	for _, c := range []struct {
		plan string
		k    int
	}{
		{strings.Replace(rulePlan, "threads: 1 2 3\n", "", 1), 1},
		{rulePlan, 3},
		{strings.Replace(rulePlan, "- [ ] T1", "- [x] T1", 1), 3},
		{strings.Replace(rulePlan, "- 1 400-500: a/**", "- 1 400-500: db/migrations/**", 1), 1},
		{strings.Replace(rulePlan, "- 4 400-500: d/**\n", "", 1), 1},
	} {
		err := StartRule([]byte(c.plan), c.k, nil, 2)
		if err == nil || !strings.Contains(err.Error(), "; ") {
			t.Errorf("refusal %v gives no next step", err)
		}
	}
}

func TestSurfacesOverlap(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want bool
	}{
		{"a.go", "a.go", true},
		{"a.go", "a.gox", false},
		{"internal", "internal/x.go", true},
		{"c/**", "cmd/c.go", false},
		{"c/**", "c/x.go", true},
		{"internal/threads/**", "internal", true},
		{"*.go", "b/x.go", true},
		{"b/*.go", "b/c/**", true},
		{"a/**", "b/**", false},
	} {
		if got := overlaps(c.a, c.b); got != c.want {
			t.Errorf("overlaps(%q, %q) = %v, want %v", c.a, c.b, got, c.want)
		}
		if got := overlaps(c.b, c.a); got != c.want {
			t.Errorf("overlaps(%q, %q) = %v, want %v", c.b, c.a, got, c.want)
		}
	}
}
