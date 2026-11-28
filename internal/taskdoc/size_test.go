package taskdoc

import (
	"fmt"
	"strings"
	"testing"
)

func sizedDoc(logEntries, notesLines int) []byte {
	var b strings.Builder
	b.WriteString(Scaffold{Name: "x", Branch: "feat/x", Base: "main", BaseCommit: "abcdef1", Test: "go test ./...", Created: "2026-11-28", Budget: "400", BudgetSource: "default"}.Render())
	s := b.String()
	notes := strings.Repeat("- a note line\n", notesLines)
	s = strings.Replace(s, "## Notes\n", "## Notes\n\n"+notes, 1)
	var log strings.Builder
	for i := 1; i <= logEntries; i++ {
		kind := "note"
		if i == 1 {
			kind = "user"
		}
		fmt.Fprintf(&log, "- L%d 2026-11-28 %s: entry %d\n", i, kind, i)
	}
	return []byte(s + log.String())
}

func warningsWith(t *testing.T, src []byte, lim Limits, want string) bool {
	t.Helper()
	r := CheckWith("x", src, lim)
	if len(r.Errors) > 0 {
		t.Fatalf("errors: %v", r.Errors)
	}
	for _, w := range r.Warnings {
		if strings.Contains(w.Text, want) {
			return true
		}
	}
	return false
}

func TestSizeWarnings(t *testing.T) {
	def := DefaultLimits()
	if def != (Limits{DocTokensK: 6, LogEntries: 30, NotesLines: 60}) {
		t.Errorf("DefaultLimits = %+v", def)
	}
	if !warningsWith(t, sizedDoc(31, 0), def, "the Log has 31 entries, over taskLogEntries (30)") {
		t.Error("31 Log entries did not warn")
	}
	if warningsWith(t, sizedDoc(30, 0), def, "taskLogEntries") {
		t.Error("30 Log entries warned")
	}
	if !warningsWith(t, sizedDoc(31, 0), def, "bushi task compact x,") {
		t.Error("the Log warning does not name the document")
	}
	if !warningsWith(t, sizedDoc(31, 0), def, "bushi task compact") {
		t.Error("the Log warning does not name bushi task compact")
	}
	if !warningsWith(t, sizedDoc(1, 61), def, "## Notes has 61 lines, over taskNotesLines (60); trim it by hand") {
		t.Error("61 Notes lines did not warn")
	}
	if !warningsWith(t, sizedDoc(1, 300), Limits{DocTokensK: 1, LogEntries: 30, NotesLines: 1000}, "over taskDocTokensK (1K)") {
		t.Error("a document over 1K estimated tokens did not warn")
	}
	doc := string(sizedDoc(1, 0))
	pad := strings.Repeat("é", 4000-len([]rune(doc))-4)
	exact := []byte(strings.Replace(doc, "## Notes\n", "## Notes\n\n- "+pad+"\n", 1))
	if n := len([]rune(string(exact))); n != 4000 {
		t.Fatalf("fixture has %d characters", n)
	}
	if warningsWith(t, exact, Limits{DocTokensK: 1, LogEntries: 30, NotesLines: 60}, "taskDocTokensK") {
		t.Error("4,000 characters (some two-byte) warned at 1K: W1 counts bytes")
	}
	if !warningsWith(t, []byte(strings.Replace(string(exact), "## Notes\n", "## Notes\n\n- ab\n", 1)), Limits{DocTokensK: 1, LogEntries: 30, NotesLines: 60}, "taskDocTokensK") {
		t.Error("4,004 characters did not warn at 1K")
	}
	if warningsWith(t, sizedDoc(31, 0), Limits{DocTokensK: 6, LogEntries: 40, NotesLines: 60}, "taskLogEntries") {
		t.Error("a raised limit still warned")
	}
}
