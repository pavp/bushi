package taskdoc

import (
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/pavp/bushi/internal/content"
)

// Limits are the size thresholds behind warnings W1-W3.
type Limits struct{ DocTokensK, LogEntries, NotesLines int }

func LimitsFrom(t content.Thresholds) Limits {
	return Limits{DocTokensK: t.TaskDocTokensK, LogEntries: t.TaskLogEntries, NotesLines: t.TaskNotesLines}
}

func DefaultLimits() Limits { return LimitsFrom(content.DefaultThresholds) }

func compactHint(name string) string {
	return fmt.Sprintf("run bushi task compact %[1]s, which moves L2 to the tenth-last entry to .bushi/tasks/archive/%[1]s/log.md and notes the move under L1; if that command is denied, move them there yourself and add the line '  L2-L<n> are archived in .bushi/tasks/archive/%[1]s/log.md' under L1", name)
}

func checkSize(r *Result, name string, src []byte, body map[string][]bodyLine, lim Limits) {
	entries := 0
	for _, l := range body["Log"] {
		if logLine.MatchString(l.text) {
			entries++
		}
	}
	logOver := entries > lim.LogEntries
	if tokens := utf8.RuneCount(src) / 4; tokens > lim.DocTokensK*1000 {
		hint := compactHint(name)
		if logOver {
			hint = "compact the Log as the taskLogEntries warning says"
		}
		r.warnf(1, "the document is about %d estimated tokens, over taskDocTokensK (%dK); %s", tokens, lim.DocTokensK, hint)
	}
	if logOver {
		r.warnf(lineOf(body["Log"]), "the Log has %d entries, over taskLogEntries (%d); %s", entries, lim.LogEntries, compactHint(name))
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
