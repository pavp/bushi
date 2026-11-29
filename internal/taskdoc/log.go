package taskdoc

import (
	"fmt"
	"regexp"
	"strings"
)

var (
	logLine       = regexp.MustCompile(`^- (L[1-9]\d*) (\d{4}-\d{2}-\d{2}) (\w+)(?: \[([TS][1-9]\d*(?:,[TS][1-9]\d*)*)\])?: \S`)
	taskShaped    = regexp.MustCompile(`^- \[.\] T[1-9]\d* `)
	logShaped     = regexp.MustCompile(`^- L[1-9]\d* \(?\d{4}-\d{2}-\d{2}`)
	archiveMarker = regexp.MustCompile(`^\s+L2-L(\d+) are archived in \.bushi/tasks/archive/`)
	logKinds      = map[string]bool{"user": true, "decision": true, "evidence": true, "change": true, "blocker": true, "checkpoint": true, "note": true}
)

func checkLog(r *Result, lines []bodyLine, specs, tasks map[string]bool) {
	prevNum, prevDate := 0, ""
	first, second, archivedTo := true, false, 0
	for _, l := range lines {
		if l.fenced || strings.HasPrefix(l.text, " ") || strings.HasPrefix(l.text, "\t") {
			if m := archiveMarker.FindStringSubmatch(l.text); prevNum == 1 && !l.fenced && m != nil {
				fmt.Sscanf(m[1], "%d", &archivedTo)
			}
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
			r.errorf(l.n, "%s has kind %q; the kind is user, decision, evidence, change, blocker, checkpoint or note", id, kind)
		}
		if first && kind != "user" {
			r.errorf(l.n, "%s has kind %s; L1 is the user's original request, verbatim, with kind user", id, kind)
		}
		afterMarker := second && archivedTo > 0 && prevNum == 1
		if afterMarker && num != archivedTo+1 {
			r.errorf(l.n, "%s follows the line 'L2-L%d are archived in' under L1; the first entry after the archived range is L%d (if the archive was written but the document was not, run bushi task compact again)", id, archivedTo, archivedTo+1)
		} else if !first && num != prevNum+1 && !afterMarker {
			r.errorf(l.n, "%s follows L%d; number entries consecutively and never renumber or delete one (only bushi task compact leaves a gap, right after L1, with its 'L2-L<n> are archived in' line under L1)", id, prevNum)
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
		second = first
		prevNum, prevDate, first = num, date, false
	}
}

// OpenCheckpoint returns the last checkpoint entry of the Log when no user entry follows it: a stop
// the user asked for stays open until the user speaks again.
func OpenCheckpoint(src []byte) (id, text string, open bool) {
	inLog, fenced := false, false
	for _, l := range strings.Split(string(src), "\n") {
		if strings.HasPrefix(strings.TrimSpace(l), "```") {
			fenced = !fenced
			continue
		}
		if !fenced && strings.HasPrefix(l, "## ") {
			inLog = strings.TrimSpace(l) == "## Log"
			continue
		}
		m := logLine.FindStringSubmatch(l)
		if !inLog || fenced || m == nil {
			continue
		}
		switch m[3] {
		case "checkpoint":
			_, rest, _ := strings.Cut(l, ": ")
			id, text, open = m[1], strings.TrimSpace(rest), true
		case "user":
			id, text, open = "", "", false
		}
	}
	return id, text, open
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
