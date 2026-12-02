package taskdoc

import (
	"fmt"
	"regexp"
	"slices"
	"strings"
)

var (
	logLine       = regexp.MustCompile(`^- (L[1-9]\d*) (\d{4}-\d{2}-\d{2}) (\w+)(?: \[([TS][1-9]\d*(?:,[TS][1-9]\d*)*)\])?: \S`)
	taskShaped    = regexp.MustCompile(`^- \[.\] T[1-9]\d* `)
	logShaped     = regexp.MustCompile(`^- L[1-9]\d* \(?\d{4}-\d{2}-\d{2}`)
	archiveMarker = regexp.MustCompile(`^\s+L2-L(\d+) are archived in \.bushi/tasks/archive/`)
	keptBelow     = ", except entries kept below"
	closesEntry   = regexp.MustCompile(`(?i)\bclos(?:e|es|ed|ing)\s+L[1-9]\d*(?:\s*(?:,|and)\s*L[1-9]\d*)*\b`)
	entryID       = regexp.MustCompile(`(?i)\bL[1-9]\d*\b`)
	logKinds      = map[string]bool{"user": true, "decision": true, "evidence": true, "change": true, "blocker": true, "checkpoint": true, "note": true, "approval": true}
)

type logEntry struct{ kind, refs string }

// DecisionMentions reports whether a decision entry of the Log contains text.
func DecisionMentions(src []byte, word string) bool {
	for _, l := range strings.Split(string(src), "\n") {
		if m := logLine.FindStringSubmatch(l); m != nil && m[3] == "decision" && strings.Contains(l, word) {
			return true
		}
	}
	return false
}

// logIndex holds the Log's entries by ID, the last ID bushi task compact archived, and the document
// lines of the entries it kept live below the archive line.
type logIndex struct {
	entries    map[string]logEntry
	archivedTo int
	kept       map[int]bool
}

func checkLog(r *Result, lines []bodyLine, specs, tasks map[string]bool) logIndex {
	index := logIndex{entries: map[string]logEntry{}, kept: map[int]bool{}}
	type outlived struct {
		line     int
		cp, user string
	}
	var open []string
	var pending []outlived
	prevNum, prevDate := 0, ""
	first, archivedTo, keeps := true, 0, false
	for _, l := range lines {
		if l.fenced || strings.HasPrefix(l.text, " ") || strings.HasPrefix(l.text, "\t") {
			if m := archiveMarker.FindStringSubmatch(l.text); prevNum == 1 && !l.fenced && m != nil {
				fmt.Sscanf(m[1], "%d", &archivedTo)
				keeps = strings.HasSuffix(l.text, keptBelow)
			}
			continue
		}
		m := logLine.FindStringSubmatch(l.text)
		if m == nil {
			r.errorf(l.n, "%q is not a Log entry; write each entry as \"- L<n> <YYYY-MM-DD> <kind> [T#,S#]: <text>\", with indented continuation lines if needed", l.text)
			continue
		}
		id, date, kind, refs := m[1], m[2], m[3], m[4]
		index.entries[id] = logEntry{kind, refs}
		var num int
		fmt.Sscanf(id, "L%d", &num)
		if !logKinds[kind] {
			r.errorf(l.n, "%s has kind %q; the kind is user, decision, evidence, change, blocker, checkpoint, note or approval", id, kind)
		}
		if first && kind != "user" {
			r.errorf(l.n, "%s has kind %s; L1 is the user's original request, verbatim, with kind user", id, kind)
		}
		afterMarker := !first && archivedTo > 0 && prevNum <= archivedTo
		if afterMarker && keeps && num > prevNum && num <= archivedTo {
			index.kept[l.n] = true
		} else if afterMarker && num != archivedTo+1 {
			r.errorf(l.n, "%s follows the line 'L2-L%d are archived in' under L1; the first entry after the archived range is L%d (if the archive was written but the document was not, run bushi task compact again)", id, archivedTo, archivedTo+1)
		} else if !first && num != prevNum+1 && !afterMarker {
			r.errorf(l.n, "%s follows L%d; number entries consecutively and never renumber or delete one (only bushi task compact leaves a gap, right after L1, with its 'L2-L<n> are archived in' line under L1)", id, prevNum)
		}
		if date < prevDate {
			r.errorf(l.n, "%s is dated %s after an entry dated %s; dates never decrease, entries are append-only", id, date, prevDate)
		}
		if kind == "change" && !strings.Contains(refs, "S") {
			r.errorf(l.n, "%s: a change entry references the spec it changes, as [S#]; when no spec's wording changes, log it as decision [T#] instead", id)
		}
		for _, ref := range strings.Split(refs, ",") {
			if ref != "" && !specs[ref] && !tasks[ref] {
				r.errorf(l.n, "%s references %s, which the document does not define", id, ref)
			}
		}
		_, rest, _ := strings.Cut(l.text, ": ")
		closed := closedBy(rest)
		open = slices.DeleteFunc(open, closed)
		pending = slices.DeleteFunc(pending, func(o outlived) bool { return closed(o.cp) })
		if kind == "user" {
			for _, cp := range open {
				if !slices.ContainsFunc(pending, func(o outlived) bool { return o.cp == cp }) {
					pending = append(pending, outlived{l.n, cp, id})
				}
			}
		}
		if kind == "checkpoint" {
			open = append(open, id)
		}
		prevNum, prevDate, first = num, date, false
	}
	for _, o := range pending {
		r.warnf(o.line, "checkpoint %s is still open after user entry %s; if the stop was honoured or the user continued, append an entry saying \"closes %s\"", o.cp, o.user, o.cp)
	}
	index.archivedTo = archivedTo
	return index
}

// OpenCheckpoint returns the last open checkpoint of the Log; see openCheckpoints.
func OpenCheckpoint(src []byte) (id, text string, open bool) {
	cps := openCheckpoints(src)
	if len(cps) == 0 {
		return "", "", false
	}
	return cps[len(cps)-1].id, cps[len(cps)-1].text, true
}

type checkpoint struct{ id, text string }

// openCheckpoints lists, in Log order, the checkpoint entries no later entry closes by saying
// "closes L<n>": a stop the user asked for stays open until it was honoured or the user explicitly
// continued, so an unrelated user answer in between leaves it open.
func openCheckpoints(src []byte) []checkpoint {
	var open []checkpoint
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
		_, rest, _ := strings.Cut(l, ": ")
		closed := closedBy(rest)
		open = slices.DeleteFunc(open, func(cp checkpoint) bool { return closed(cp.id) })
		if m[3] == "checkpoint" {
			open = append(open, checkpoint{m[1], strings.TrimSpace(rest)})
		}
	}
	return open
}

// closedBy reports whether an entry text closes a given Log ID with "closes L<n>" (also close, closed,
// closing, and a list such as "closes L2, L5").
func closedBy(text string) func(id string) bool {
	var ids []string
	for _, phrase := range closesEntry.FindAllString(text, -1) {
		ids = append(ids, entryID.FindAllString(phrase, -1)...)
	}
	return func(id string) bool {
		return slices.ContainsFunc(ids, func(c string) bool { return strings.EqualFold(c, id) })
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
