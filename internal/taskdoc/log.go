package taskdoc

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	logLine    = regexp.MustCompile(`^- (L[1-9]\d*) (\d{4}-\d{2}-\d{2}) (\w+)(?: \[([TS][1-9]\d*(?:,[TS][1-9]\d*)*)\])?: \S`)
	taskShaped = regexp.MustCompile(`^- \[.\] T[1-9]\d* `)
	logShaped  = regexp.MustCompile(`^- L[1-9]\d* \(?\d{4}-\d{2}-\d{2}`)
	logKinds   = map[string]bool{"user": true, "decision": true, "evidence": true, "change": true, "blocker": true, "note": true}
)

func checkLog(r *Result, lines []bodyLine, specs, tasks map[string]bool) {
	prevNum, prevDate := 0, ""
	first := true
	for _, l := range lines {
		if l.fenced || strings.HasPrefix(l.text, " ") || strings.HasPrefix(l.text, "\t") {
			continue
		}
		m := logLine.FindStringSubmatch(l.text)
		if m == nil {
			r.errorf(l.n, "%q is not a Log entry; write each entry as \"- L<n> <YYYY-MM-DD> <kind> [T#,S#]: <text>\", with indented continuation lines if needed", l.text)
			continue
		}
		id, date, kind, refs := m[1], m[2], m[3], m[4]
		var num int
		fmt.Sscanf(id, "L%d", &num)
		if !logKinds[kind] {
			r.errorf(l.n, "%s has kind %q; the kind is user, decision, evidence, change, blocker or note", id, kind)
		}
		if first && kind != "user" {
			r.errorf(l.n, "%s has kind %s; L1 is the user's original request, verbatim, with kind user", id, kind)
		}
		if !first && num != prevNum+1 {
			r.errorf(l.n, "%s follows L%d; number entries consecutively and never renumber or delete one", id, prevNum)
		}
		if date < prevDate {
			r.errorf(l.n, "%s is dated %s after an entry dated %s; dates never decrease, entries are append-only", id, date, prevDate)
		}
		if kind == "change" && !strings.Contains(refs, "S") {
			r.errorf(l.n, "%s: a change entry references the spec it changes, as [S#]", id)
		}
		for _, ref := range strings.Split(refs, ",") {
			if ref != "" && !specs[ref] && !tasks[ref] {
				r.errorf(l.n, "%s references %s, which the document does not define", id, ref)
			}
		}
		prevNum, prevDate, first = num, date, false
	}
}

func checkMisplaced(r *Result, body map[string][]bodyLine) {
	for section, lines := range body {
		for _, l := range lines {
			if l.fenced {
				continue
			}
			if section != "Tasks" && taskShaped.MatchString(l.text) {
				r.errorf(l.n, "task line outside ## Tasks; move it under ## Tasks")
			}
			if section != "Log" && logShaped.MatchString(l.text) {
				r.errorf(l.n, "Log entry outside ## Log; move it under ## Log")
			}
		}
	}
}
