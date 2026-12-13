package taskdoc

import (
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// A task name of several words has no word but the last ending in ".", so a line missing "<name>: "
// cannot read its first sentence and the next field ("parse it. Route") as the name; taskFields refuses
// the case without a period ("parse it Route").
var (
	specLine   = regexp.MustCompile(`^- (S[1-9]\d*)(?: \[([^\]]*)\])?: \S`)
	taskLine   = regexp.MustCompile(`^- \[(.)\] (T[1-9]\d*) (S[1-9]\d*(?:-S[1-9]\d*)?(?:,S[1-9]\d*(?:-S[1-9]\d*)?)*) ([^\s:]+|[^\s:]*[^\s:.](?: (?:[^\s:(.]|[^\s:(][^\s:]*[^\s:.]))* [^\s:(][^\s:]*): (.+)$`)
	routeField = regexp.MustCompile(`\bRoute: (inline|delegated)\b`)
	routeValue = regexp.MustCompile(`^(inline|delegated)\b`)
	commitList = regexp.MustCompile(`\bCommits? [0-9a-f]{7,40}(?:, ?[0-9a-f]{7,40})*\b`)
	noCommit   = regexp.MustCompile(`\bNo commit: evidence (L[1-9]\d*(?:, ?L[1-9]\d*)*)`)
)

// taskFields is taskLine's match, or nil when the name ends in Route and its colon is the line's only
// Route field: the line lacks "<name>: ".
func taskFields(line string) []string {
	m := taskLine.FindStringSubmatch(line)
	if m == nil {
		return nil
	}
	if last := m[4][strings.LastIndex(m[4], " ")+1:]; last == "Route" && routeValue.MatchString(m[5]) && !routeField.MatchString(m[5]) {
		return nil
	}
	return m
}

// checkKinds say how a spec's criterion is checked; same, demo and walk need an evidence entry.
var checkKinds = map[string]bool{"none": true, "test": true, "same": true, "demo": true, "walk": true}

const taskForm = "write each task as \"- [ ] T1 S1,S2 <name>: <what>. Route: inline.\" (or Route: delegated.), one line per task"

func checkSpecs(r *Result, lines []bodyLine) map[string]bool {
	specs := map[string]bool{}
	for _, l := range lines {
		if l.fenced || strings.HasPrefix(l.text, " ") || strings.HasPrefix(l.text, "\t") {
			continue
		}
		m := specLine.FindStringSubmatch(l.text)
		if m == nil {
			r.errorf(l.n, "%q is not a spec line; write each spec as \"- S<n> [test]: <criterion>\", then on an indented line the user's words verbatim (User: \"...\") or Assumption: <where it comes from>; a fenced block holds a longer quote", l.text)
			continue
		}
		if specs[m[1]] {
			r.errorf(l.n, "%s is defined more than once; give each spec its own number", m[1])
		}
		if m[2] != "" && !checkKinds[m[2]] {
			r.errorf(l.n, "%s has check kind [%s]; write one of none, test, same, demo or walk before the colon, as \"- %s [test]: ...\"", m[1], m[2], m[1])
		}
		specs[m[1]] = true
	}
	return specs
}

// citation is a run-only task's reference to the evidence entries that close it.
type citation struct {
	line    int
	task    string
	entries []string
	dropped bool
}

func checkTasks(r *Result, lines []bodyLine, specs map[string]bool) (map[string]bool, []citation) {
	seen := map[string]bool{}
	var cited []citation
	for _, l := range lines {
		if strings.HasPrefix(l.text, " ") || strings.HasPrefix(l.text, "\t") {
			r.errorf(l.n, "%q: task lines take no sub-bullets or continuation lines; put what the task must achieve in its specs and what happened in ## Log", l.text)
			continue
		}
		m := taskFields(l.text)
		if m == nil {
			hint := ""
			if strings.HasPrefix(l.text, "- [x] T") {
				hint = "; a done task keeps \"<name>: \" right after its specs and ends with \"Commit <sha>.\""
			}
			r.errorf(l.n, "%q is not a task line; %s%s", l.text, taskForm, hint)
			continue
		}
		status, id, refs, rest := m[1], m[2], m[3], m[5]
		if status != " " && status != "x" && status != "?" && status != "-" {
			r.errorf(l.n, "%s has status [%s]; a task is [ ] or [x], [?] while it waits on the user's answer, or [-] when dropped, with a user or decision Log entry tagged with it", id, status)
		}
		if status == "-" {
			cited = append(cited, citation{line: l.n, task: id, dropped: true})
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
		commit, ran := commitList.MatchString(rest), noCommit.FindStringSubmatch(rest)
		switch {
		case commit && ran != nil:
			r.errorf(l.n, "%s has both Commit and No commit; keep Commit <sha>. when it changed files, else No commit: evidence L<n>.", id)
		case status == "x" && !commit && ran == nil:
			r.errorf(l.n, "%s is [x] without a commit; append Commit <sha>. for the commit that holds its changes (never another task's), or No commit: evidence L<n>. when it only ran something and changed no file, once its outcome and checks were observed, or set it back to [ ]", id)
		case ran != nil:
			cited = append(cited, citation{line: l.n, task: id, entries: entryID.FindAllString(ran[1], -1)})
		}
	}
	return seen, cited
}

// checkCitations requires each entry a run-only task cites to be an evidence entry tagged with that
// task; an entry bushi task compact archived is accepted unread.
func checkCitations(r *Result, cited []citation, log logIndex) {
	for _, c := range cited {
		if c.dropped {
			if !dropRecorded(log, c.task) {
				r.errorf(c.line, "%s is [-] without a Log entry saying why; append \"- L<n> <date> decision [%s]: dropped, <why, with the user's words>\" or a user entry tagged [%s]", c.task, c.task, c.task)
			}
			continue
		}
		for _, id := range c.entries {
			var num int
			fmt.Sscanf(id, "L%d", &num)
			if num >= 2 && num <= log.archivedTo {
				continue
			}
			if e, ok := log.entries[id]; !ok || e.kind != "evidence" || !slices.Contains(strings.Split(e.refs, ","), c.task) {
				r.errorf(c.line, "%s cites %s, which is not an evidence entry tagged [%s]; record the observed result (command, the commit it ran from, counts) as \"- L<n> <date> evidence [%s]: ...\" and cite that entry", c.task, id, c.task, c.task)
			}
		}
	}
}

// dropRecorded reports whether a user or decision entry of the Log is tagged with task.
func dropRecorded(log logIndex, task string) bool {
	for _, e := range log.entries {
		if (e.kind == "user" || e.kind == "decision") && slices.Contains(strings.Split(e.refs, ","), task) {
			return true
		}
	}
	return false
}

// SpecKinds returns each spec's check kind, "" when it has none.
func SpecKinds(src []byte) map[string]string {
	out := map[string]string{}
	for _, l := range strings.Split(string(src), "\n") {
		if m := specLine.FindStringSubmatch(l); m != nil {
			out[m[1]] = m[2]
		}
	}
	return out
}

// specRefs expands "S1,S3-S5" into S1, S3, S4, S5.
type Task struct {
	ID, Name string
	// Done holds for a dropped task too, so readers of open work skip it; Dropped tells it apart.
	Done, Parked, Dropped bool
}

// Tasks returns the task lines in document order.
func Tasks(src []byte) []Task {
	var out []Task
	for _, l := range strings.Split(string(src), "\n") {
		if m := taskFields(l); m != nil {
			out = append(out, Task{ID: m[2], Name: m[4], Done: m[1] == "x" || m[1] == "-", Parked: m[1] == "?", Dropped: m[1] == "-"})
		}
	}
	return out
}

// UnreadTasks returns the lines shaped like a task, "- [x] T1 ...", that Tasks cannot read, in document order;
// each drops its task from the plan until it is fixed.
func UnreadTasks(src []byte) []string {
	var out []string
	for _, l := range strings.Split(string(src), "\n") {
		if taskShaped.MatchString(l) && taskFields(l) == nil {
			out = append(out, l)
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
