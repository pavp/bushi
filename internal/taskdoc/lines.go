package taskdoc

import (
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

var (
	specLine   = regexp.MustCompile(`^- (S[1-9]\d*): \S`)
	taskLine   = regexp.MustCompile(`^- \[(.)\] (T[1-9]\d*) (S[1-9]\d*(?:-S[1-9]\d*)?(?:,S[1-9]\d*(?:-S[1-9]\d*)?)*) ([^\s:]+): (.+)$`)
	routeField = regexp.MustCompile(`\bRoute: (inline|delegated)\b`)
	commitList = regexp.MustCompile(`\bCommits? [0-9a-f]{7,40}(?:, ?[0-9a-f]{7,40})*\b`)
)

const taskForm = "write each task as \"- [ ] T1 S1,S2 <name>: <what>. Route: inline.\" (or Route: delegated.), one line per task"

func checkSpecs(r *Result, lines []bodyLine) map[string]bool {
	specs := map[string]bool{}
	for _, l := range lines {
		if l.fenced || strings.HasPrefix(l.text, " ") || strings.HasPrefix(l.text, "\t") {
			continue
		}
		m := specLine.FindStringSubmatch(l.text)
		if m == nil {
			r.errorf(l.n, "%q is not a spec line; write each spec as \"- S<n>: <text>\", quoting the user verbatim, with indented continuation lines or a fenced block for longer quotes", l.text)
			continue
		}
		if specs[m[1]] {
			r.errorf(l.n, "%s is defined more than once; give each spec its own number", m[1])
		}
		specs[m[1]] = true
	}
	return specs
}

func checkTasks(r *Result, lines []bodyLine, specs map[string]bool) map[string]bool {
	seen := map[string]bool{}
	for _, l := range lines {
		if strings.HasPrefix(l.text, " ") || strings.HasPrefix(l.text, "\t") {
			r.errorf(l.n, "%q: task lines take no sub-bullets or continuation lines; put what the task must achieve in its specs and what happened in ## Log", l.text)
			continue
		}
		m := taskLine.FindStringSubmatch(l.text)
		if m == nil {
			r.errorf(l.n, "%q is not a task line; %s", l.text, taskForm)
			continue
		}
		status, id, refs, rest := m[1], m[2], m[3], m[5]
		if status != " " && status != "x" && status != "?" {
			r.errorf(l.n, "%s has status [%s]; a task is [ ] or [x], or [?] while it waits on the user's answer (a dropped task stays [ ] with a Log entry saying so)", id, status)
		}
		if seen[id] {
			r.errorf(l.n, "%s is defined more than once; give each task its own number", id)
		}
		seen[id] = true
		for _, s := range specRefs(refs) {
			if !specs[s] {
				r.errorf(l.n, "%s references %s, which ## Specs does not define; reference existing specs or add the spec", id, s)
			}
		}
		if !routeField.MatchString(rest) {
			r.errorf(l.n, "%s has no route; end the line with Route: inline. or Route: delegated.", id)
		}
		if status == "x" && !commitList.MatchString(rest) {
			r.errorf(l.n, "%s is [x] without a commit; append Commit <sha>. once its outcome and checks were observed, or set it back to [ ]", id)
		}
	}
	return seen
}

// specRefs expands "S1,S3-S5" into S1, S3, S4, S5.
type Task struct {
	ID, Name     string
	Done, Parked bool
}

// Tasks returns the task lines in document order.
func Tasks(src []byte) []Task {
	var out []Task
	for _, l := range strings.Split(string(src), "\n") {
		if m := taskLine.FindStringSubmatch(l); m != nil {
			out = append(out, Task{ID: m[2], Name: m[4], Done: m[1] == "x", Parked: m[1] == "?"})
		}
	}
	return out
}

// NextTask is the first undone, unparked task in slice order, since a chain can deliver tasks out of
// document order; tasks no slice lists follow in document order.
func NextTask(src []byte) (Task, bool) {
	tasks := Tasks(src)
	for _, id := range append(SliceTaskOrder(src), "") {
		for _, t := range tasks {
			if !t.Done && !t.Parked && (t.ID == id || id == "") {
				return t, true
			}
		}
	}
	return Task{}, false
}

func specRefs(refs string) []string {
	var out []string
	for _, part := range strings.Split(refs, ",") {
		lo, hi, isRange := strings.Cut(part, "-")
		if !isRange {
			out = append(out, part)
			continue
		}
		a, _ := strconv.Atoi(lo[1:])
		b, _ := strconv.Atoi(hi[1:])
		if b < a {
			out = append(out, part)
			continue
		}
		for i := a; i <= b; i++ {
			out = append(out, fmt.Sprintf("S%d", i))
		}
	}
	return out
}
