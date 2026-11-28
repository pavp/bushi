package taskdoc

import (
	"strings"

	"github.com/pavp/bushi/internal/content"
)

// Limits are the size thresholds behind warnings W1-W3.
type Limits struct{ DocTokensK, LogEntries, NotesLines int }

func LimitsFrom(t content.Thresholds) Limits {
	return Limits{DocTokensK: t.TaskDocTokensK, LogEntries: t.TaskLogEntries, NotesLines: t.TaskNotesLines}
}

func DefaultLimits() Limits { return LimitsFrom(content.DefaultThresholds) }

const compactHint = "run bushi task compact <name>, which moves L2 to the tenth-last entry to .bushi/tasks/archive/<name>.md; if that command is denied, move them there yourself and keep L1"

func checkSize(r *Result, src []byte, body map[string][]bodyLine, lim Limits) {
	if tokens := len(src) / 4; tokens > lim.DocTokensK*1000 {
		r.warnf(1, "the document is about %d estimated tokens, over taskDocTokensK (%dK); %s", tokens, lim.DocTokensK, compactHint)
	}
	entries := 0
	for _, l := range body["Log"] {
		if logLine.MatchString(l.text) {
			entries++
		}
	}
	if entries > lim.LogEntries {
		r.warnf(lineOf(body["Log"]), "the Log has %d entries, over taskLogEntries (%d); %s", entries, lim.LogEntries, compactHint)
	}
	notes := 0
	for _, l := range body["Notes"] {
		if strings.TrimSpace(l.text) != "" {
			notes++
		}
	}
	if notes > lim.NotesLines {
		r.warnf(lineOf(body["Notes"]), "## Notes has %d lines, over taskNotesLines (%d); trim it by hand (bushi task compact leaves Notes alone)", notes, lim.NotesLines)
	}
}

func lineOf(lines []bodyLine) int {
	if len(lines) == 0 {
		return 1
	}
	return lines[0].n
}
