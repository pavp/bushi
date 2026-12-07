package taskdoc

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCompactMovesOldLogEntriesToTheArchive(t *testing.T) {
	repo := repoOnFeature(t, "feat/x")
	src := string(sizedDoc(15, 0))
	src = strings.Replace(src, "- L3 2026-11-28 note: entry 3\n", "- L3 2026-11-28 note: entry 3\n  continued\n", 1)
	path := filepath.Join(repo, Dir, "x.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	moved, archive, err := Compact(repo, path)
	if err != nil {
		t.Fatal(err)
	}
	if moved != 4 || archive != filepath.Join(repo, Dir, "archive", "x", "log.md") {
		t.Errorf("Compact = %d, %s", moved, archive)
	}
	got, _ := os.ReadFile(path)
	if r := Check("x", got); len(r.Errors) > 0 {
		t.Errorf("the compacted document is invalid: %v", r.Errors)
	}
	for _, want := range []string{"- L1 ", "  L2-L5 are archived in .bushi/tasks/archive/x/log.md\n", "- L6 ", "- L15 "} {
		if !strings.Contains(string(got), want) {
			t.Errorf("document lacks %q", want)
		}
	}
	for _, gone := range []string{"- L2 ", "- L5 ", "continued"} {
		if strings.Contains(string(got), gone) {
			t.Errorf("document still holds %q", gone)
		}
	}
	arch, _ := os.ReadFile(archive)
	if !strings.Contains(string(arch), "- L2 ") || !strings.Contains(string(arch), "  continued\n") || !strings.Contains(string(arch), "- L5 ") {
		t.Errorf("archive = %q", arch)
	}
	if copyPath, _ := BackupPath(repo, path); true {
		if c, _ := os.ReadFile(copyPath); string(c) != string(got) {
			t.Error("the backup copy was not refreshed")
		}
	}
	if moved, _, err := Compact(repo, path); moved != 0 || err != nil {
		t.Errorf("a second compact moved %d, %v", moved, err)
	}
	more := string(got) + "- L16 2026-11-28 note: entry 16\n- L17 2026-11-28 note: entry 17\n"
	if err := os.WriteFile(path, []byte(more), 0o644); err != nil {
		t.Fatal(err)
	}
	if moved, _, _ := Compact(repo, path); moved != 2 {
		t.Errorf("third compact moved %d, want 2", moved)
	}
	got, _ = os.ReadFile(path)
	if !strings.Contains(string(got), "  L2-L7 are archived in") || strings.Contains(string(got), "L2-L5") {
		t.Errorf("the archive line was not updated:\n%s", got)
	}
	if r := Check("x", got); len(r.Errors) > 0 {
		t.Errorf("the twice-compacted document is invalid: %v", r.Errors)
	}
	arch, _ = os.ReadFile(archive)
	if !strings.Contains(string(arch), "- L2 ") || !strings.Contains(string(arch), "- L7 ") {
		t.Errorf("the archive was not appended to: %q", arch)
	}
}

func TestCompactKeepsAFenceAtTheBoundaryIntact(t *testing.T) {
	repo := repoOnFeature(t, "feat/x")
	src := strings.Replace(string(sizedDoc(20, 0)), "- L10 2026-11-28 note: entry 10\n", "- L10 2026-11-28 note: entry 10\n```\n- L99 2026-01-01 note: x\nplain fenced line\n```\n", 1)
	path := filepath.Join(repo, Dir, "x.md")
	os.MkdirAll(filepath.Dir(path), 0o755)
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	if r := Check("x", []byte(src)); len(r.Errors) > 0 {
		t.Fatalf("fixture invalid: %v", r.Errors)
	}
	if _, _, err := Compact(repo, path); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	if r := Check("x", got); len(r.Errors) > 0 {
		t.Errorf("compaction split the fence: %v\n%s", r.Errors, got)
	}
	if !strings.Contains(string(got), "  L2-L10 are archived in") || strings.Count(string(got), "\n- L") != 11 {
		t.Errorf("want L2-L10 archived and 11 entries kept:\n%s", got)
	}
}

func TestCompactRejectsCRLF(t *testing.T) {
	repo := repoOnFeature(t, "feat/x")
	path := filepath.Join(repo, Dir, "x.md")
	os.MkdirAll(filepath.Dir(path), 0o755)
	os.WriteFile(path, []byte(strings.ReplaceAll(string(sizedDoc(30, 0)), "\n", "\r\n")), 0o644)
	if moved, _, err := Compact(repo, path); err == nil || moved != 0 {
		t.Errorf("a CRLF document: moved %d, err %v; want an error, not a silent no-op", moved, err)
	}
}

func TestCompactRefusesAnInvalidDocument(t *testing.T) {
	repo := repoOnFeature(t, "feat/x")
	path := filepath.Join(repo, Dir, "x.md")
	os.MkdirAll(filepath.Dir(path), 0o755)
	os.WriteFile(path, []byte("broken"), 0o644)
	if _, _, err := Compact(repo, path); err == nil || !strings.Contains(err.Error(), "bushi task check") {
		t.Errorf("Compact of an invalid document: %v", err)
	}
}

func TestOneLogGapIsAllowedOnlyAfterL1(t *testing.T) {
	base := string(sizedDoc(1, 0))
	if r := Check("x", []byte(base+"  L2-L6 are archived in .bushi/tasks/archive/x.md\n- L7 2026-11-28 note: kept\n- L8 2026-11-28 note: kept\n")); len(r.Errors) > 0 {
		t.Errorf("a gap after L1 with the archive line is an error: %v", r.Errors)
	}
	if r := Check("x", []byte(base+"- L7 2026-11-28 note: kept\n")); len(r.Errors) == 0 {
		t.Error("a gap after L1 without the archive line is accepted")
	}
	if r := Check("x", []byte(base+"```\n  L2-L6 are archived in .bushi/tasks/archive/x.md\n```\n- L7 2026-11-28 note: kept\n")); len(r.Errors) == 0 {
		t.Error("an archive line inside a fence is accepted")
	}
	if r := Check("x", []byte(base+"- L2 2026-11-28 note: a\n- L4 2026-11-28 note: b\n")); len(r.Errors) == 0 {
		t.Error("a gap later in the Log is accepted")
	}
}

func TestCompactKeepsAnOpenCheckpoint(t *testing.T) {
	repo := repoOnFeature(t, "feat/x")
	path := filepath.Join(repo, Dir, "x.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name, from, to string
		moved          int
		keep           string
	}{
		{"open checkpoint older than the last ten", "- L4 2026-11-28 note: entry 4\n", "- L4 2026-11-28 checkpoint: stop after T1\n", 2, "- L4 2026-11-28 checkpoint: stop after T1"},
		{"open checkpoint right after L1", "- L2 2026-11-28 note: entry 2\n", "- L2 2026-11-28 checkpoint: stop here\n", 0, "- L2 2026-11-28 checkpoint: stop here"},
		{"closed checkpoint", "- L4 2026-11-28 note: entry 4\n", "- L4 2026-11-28 checkpoint: stop\n- L5 2026-11-28 user: go on; closes L4\n", 4, ""},
		{"checkpoint an unrelated user entry follows", "- L4 2026-11-28 note: entry 4\n", "- L4 2026-11-28 checkpoint: stop\n- L5 2026-11-28 user: unrelated answer\n", 2, "- L4 2026-11-28 checkpoint: stop"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			src := strings.Replace(string(sizedDoc(15, 0)), tt.from, tt.to, 1)
			if strings.Contains(tt.to, "L5") {
				src = strings.Replace(src, "- L5 2026-11-28 note: entry 5\n", "", 1)
			}
			if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
				t.Fatal(err)
			}
			os.RemoveAll(filepath.Join(repo, Dir, "archive"))
			moved, _, err := Compact(repo, path)
			got, _ := os.ReadFile(path)
			if err != nil || moved != tt.moved {
				t.Fatalf("Compact moved %d, %v; want %d\n%s", moved, err, tt.moved, got)
			}
			if r := Check("x", got); len(r.Errors) > 0 {
				t.Errorf("the compacted document is invalid: %v", r.Errors)
			}
			if tt.keep != "" && !strings.Contains(string(got), tt.keep) {
				t.Errorf("the open checkpoint left the document:\n%s", got)
			}
			if _, _, open := OpenCheckpoint(got); open != (tt.keep != "") {
				t.Errorf("OpenCheckpoint after compaction = %v", open)
			}
		})
	}
}

func TestCompactRerunAfterAFailedDocumentWriteArchivesEachEntryOnce(t *testing.T) {
	repo := repoOnFeature(t, "feat/x")
	path := filepath.Join(repo, Dir, "x.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	src := sizedDoc(15, 0)
	if err := os.WriteFile(path, src, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Compact(repo, path); err != nil {
		t.Fatal(err)
	}
	// The archive was written but the document write failed: the document still holds L2-L5.
	if err := os.WriteFile(path, src, 0o644); err != nil {
		t.Fatal(err)
	}
	moved, archive, err := Compact(repo, path)
	if err != nil || moved != 4 {
		t.Fatalf("rerun moved %d, %v; want 4", moved, err)
	}
	arch, _ := os.ReadFile(archive)
	for _, id := range []string{"- L2 ", "- L3 ", "- L4 ", "- L5 "} {
		if n := strings.Count(string(arch), id); n != 1 {
			t.Errorf("archive holds %q %d times, want once:\n%s", id, n, arch)
		}
	}
	got, _ := os.ReadFile(path)
	if !strings.Contains(string(got), "  L2-L5 are archived in .bushi/tasks/archive/x/log.md\n") || strings.Contains(string(got), "- L5 ") {
		t.Errorf("document after the rerun:\n%s", got)
	}
	if r := Check("x", got); len(r.Errors) > 0 {
		t.Errorf("the document after the rerun is invalid: %v", r.Errors)
	}
}

func TestTheArchiveLineMustMatchTheGap(t *testing.T) {
	base := string(sizedDoc(1, 0))
	r := Check("x", []byte(base+"  L2-L6 are archived in .bushi/tasks/archive/x.md\n- L8 2026-11-28 note: kept\n"))
	if len(r.Errors) == 0 || !strings.Contains(r.Errors[0].Text, "L2-L6") {
		t.Errorf("an archive line that does not match the gap: %v", r.Errors)
	}
	if r := Check("x", []byte(base+"  L2-L6 are archived in .bushi/tasks/archive/x.md\n- L2 2026-11-28 note: kept\n")); len(r.Errors) == 0 {
		t.Error("an archive line followed by L2 is accepted")
	}
}

// evidenceDoc has 40 Log entries, every task done, the evidence of S1-S3 and the closing proof inside
// L2-L10; without s2, S2's evidence entry is a note instead.
func evidenceDoc(s2 bool) []byte {
	src := string(sizedDoc(40, 0))
	src = strings.Replace(src, "## Specs\n", "## Specs\n\n- S1 [walk]: one\n- S2 [walk]: two\n- S3 [demo]: three\n", 1)
	src = strings.Replace(src, "## Scope\n", "## Scope\n\n- In: all\n", 1)
	src = strings.Replace(src, "## Tasks\n", "## Tasks\n\n- [x] T1 S1,S2 a: a. Route: inline. Commit abcdef1\n- [x] T2 S3 b: b. Route: inline. Commit abcdef2\n", 1)
	s2Kind := "evidence [S2]"
	if !s2 {
		s2Kind = "note"
	}
	for from, to := range map[string]string{
		"- L2 2026-11-28 note:":  "- L2 2026-11-28 evidence [S1]:",
		"- L3 2026-11-28 note:":  "- L3 2026-11-28 " + s2Kind + ":",
		"- L5 2026-11-28 note:":  "- L5 2026-11-28 evidence [S3,T2]:",
		"- L6 2026-11-28 note:":  "- L6 2026-11-28 evidence [S1]:",
		"- L8 2026-11-28 note:":  "- L8 2026-11-28 evidence:",
		"- L40 2026-11-28 note:": "- L40 2026-11-28 user:",
	} {
		src = strings.Replace(src, from+" entry", to+" entry", 1)
	}
	src = strings.Replace(src, "- L6 2026-11-28 evidence [S1]: entry 6\n", "- L6 2026-11-28 evidence [S1]: entry 6\n  continued\n", 1)
	return []byte(src)
}

func writeTaskDoc(t *testing.T, src []byte) (repo, path string) {
	t.Helper()
	repo = repoOnFeature(t, "feat/x")
	path = filepath.Join(repo, Dir, "x.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, src, 0o644); err != nil {
		t.Fatal(err)
	}
	return repo, path
}

// logEntries returns each Log entry, with its continuation lines, by number, failing on a duplicate.
func logEntries(t *testing.T, srcs ...[]byte) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, src := range srcs {
		id := ""
		for _, l := range strings.SplitAfter(string(src), "\n") {
			if m := logLine.FindStringSubmatch(strings.TrimRight(l, "\n")); m != nil {
				id = m[1]
				if _, dup := out[id]; dup {
					t.Errorf("%s appears twice", id)
				}
				out[id] = l
			} else if id != "" && strings.HasPrefix(l, "  ") && !archiveMarker.MatchString(l) {
				out[id] += l
			} else {
				id = ""
			}
		}
	}
	return out
}

var noLogLimit = Limits{DocTokensK: 100, LogEntries: 100, NotesLines: 60}

func TestCompactKeepsTheLatestEvidenceOfEachSpecAndTheClosingProof(t *testing.T) {
	src := evidenceDoc(true)
	repo, path := writeTaskDoc(t, src)
	before := CheckWith("x", src, noLogLimit)
	if len(before.Errors) > 0 {
		t.Fatalf("fixture invalid: %v", before.Errors)
	}
	if strings.Contains(texts(before.Warnings), "evidence") {
		t.Fatalf("fixture warns about evidence: %v", before.Warnings)
	}
	moved, _, err := Compact(repo, path)
	if err != nil || moved != 25 {
		t.Fatalf("Compact moved %d, %v; want 25", moved, err)
	}
	got, _ := os.ReadFile(path)
	after := CheckWith("x", got, noLogLimit)
	if len(after.Errors) > 0 || texts(after.Warnings) != texts(before.Warnings) {
		t.Errorf("task check changed: before %v, after %v %v\n%s", before.Warnings, after.Warnings, after.Errors, got)
	}
	_, log, _ := strings.Cut(string(got), "## Log\n")
	var ids []string
	for _, l := range strings.Split(log, "\n") {
		if m := logLine.FindStringSubmatch(l); m != nil {
			ids = append(ids, m[1])
		}
	}
	if want := "L1 L3 L5 L6 L8 L31 L32 L33 L34 L35 L36 L37 L38 L39 L40"; strings.Join(ids, " ") != want {
		t.Errorf("live entries %v, want %s", ids, want)
	}
	if !strings.Contains(string(got), "\n  L2-L30 are archived in .bushi/tasks/archive/x/log.md, except entries kept below\n- L3 ") {
		t.Errorf("the archive line is not under L1 with the kept-entries wording:\n%s", got)
	}
	if !strings.Contains(string(got), "- L6 2026-11-28 evidence [S1]: entry 6\n  continued\n") {
		t.Errorf("a kept entry lost its continuation line:\n%s", got)
	}
}

func TestCompactTwiceChangesNothing(t *testing.T) {
	repo, path := writeTaskDoc(t, evidenceDoc(true))
	if _, _, err := Compact(repo, path); err != nil {
		t.Fatal(err)
	}
	doc, _ := os.ReadFile(path)
	archive := filepath.Join(repo, Dir, "archive", "x", "log.md")
	arch, _ := os.ReadFile(archive)
	moved, _, err := Compact(repo, path)
	if moved != 0 || err != nil {
		t.Errorf("a second compact moved %d, %v", moved, err)
	}
	doc2, _ := os.ReadFile(path)
	arch2, _ := os.ReadFile(archive)
	if string(doc2) != string(doc) || string(arch2) != string(arch) {
		t.Errorf("a second compact rewrote the document or the archive:\n%s\n---\n%s", doc2, arch2)
	}
	if !strings.Contains(string(doc2), "- L3 ") || !strings.Contains(string(doc2), "- L8 ") {
		t.Errorf("the kept entries left the document:\n%s", doc2)
	}
}

func TestCompactNeitherLosesNorDuplicatesAnEntry(t *testing.T) {
	src := evidenceDoc(true)
	repo, path := writeTaskDoc(t, src)
	archive := filepath.Join(repo, Dir, "archive", "x", "log.md")
	if _, _, err := Compact(repo, path); err != nil {
		t.Fatal(err)
	}
	doc, _ := os.ReadFile(path)
	arch, _ := os.ReadFile(archive)
	if got, want := logEntries(t, doc, arch), logEntries(t, src); !maps.Equal(got, want) {
		t.Errorf("live plus archive differs from the original:\n%v\nwant\n%v", got, want)
	}
	// A newer S1 entry supersedes L6 and becomes the closing proof in place of L8; a later compact
	// archives both after L30.
	var more strings.Builder
	more.WriteString("- L41 2026-11-29 evidence [S1]: entry 41\n")
	for i := 42; i <= 50; i++ {
		fmt.Fprintf(&more, "- L%d 2026-11-29 note: entry %d\n", i, i)
	}
	more.WriteString("- L51 2026-11-29 user: entry 51\n")
	grown := string(doc) + more.String()
	if err := os.WriteFile(path, []byte(grown), 0o644); err != nil {
		t.Fatal(err)
	}
	moved, _, err := Compact(repo, path)
	if err != nil || moved != 12 {
		t.Fatalf("the later compact moved %d, %v; want L6, L8 and L31-L40", moved, err)
	}
	doc, _ = os.ReadFile(path)
	arch2, _ := os.ReadFile(archive)
	if !strings.HasPrefix(string(arch2), string(arch)) {
		t.Error("the archive was rewritten, not appended to")
	}
	if got, want := logEntries(t, doc, arch2), logEntries(t, src, []byte(more.String())); !maps.Equal(got, want) {
		t.Errorf("live plus archive differs from the original after a second compact")
	}
	if strings.Contains(string(doc), "- L6 ") || strings.Contains(string(doc), "- L8 ") || !strings.Contains(string(doc), "  L2-L41 are archived in .bushi/tasks/archive/x/log.md, except entries kept below\n") {
		t.Errorf("document after the later compact:\n%s", doc)
	}
	if r := Check("x", doc); len(r.Errors) > 0 {
		t.Errorf("the twice-compacted document is invalid: %v", r.Errors)
	}
}

func TestCompactKeepsAMissingEvidenceWarning(t *testing.T) {
	src := evidenceDoc(false)
	repo, path := writeTaskDoc(t, src)
	const want = "S2 is [walk] and T1, its last task, is done, but no evidence entry is tagged [S2]"
	if !strings.Contains(texts(Check("x", src).Warnings), want) {
		t.Fatalf("fixture lacks the S2 warning: %v", Check("x", src).Warnings)
	}
	if _, _, err := Compact(repo, path); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	before, after := CheckWith("x", src, noLogLimit), CheckWith("x", got, noLogLimit)
	if !strings.Contains(texts(after.Warnings), want) || texts(after.Warnings) != texts(before.Warnings) {
		t.Errorf("warnings changed by compact: before %v, after %v", before.Warnings, after.Warnings)
	}
}

func TestKeptEntriesDoNotCountTowardTheLogLimit(t *testing.T) {
	repo, path := writeTaskDoc(t, evidenceDoc(true))
	if _, _, err := Compact(repo, path); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	if strings.Count(string(got), "\n- L") != 15 {
		t.Fatalf("want L1, four kept entries and the last ten:\n%s", got)
	}
	lim := Limits{DocTokensK: 100, LogEntries: 11, NotesLines: 60}
	if warningsWith(t, got, lim, "taskLogEntries") {
		t.Error("L1, four kept entries and the last ten warn over taskLogEntries (11)")
	}
	if !warningsWith(t, []byte(string(got)+"- L41 2026-11-28 user: one more\n"), lim, "the Log has 12 entries, over taskLogEntries (11)") {
		t.Error("twelve entries besides the kept ones did not warn")
	}
}

func TestCompactWithoutEvidenceEntriesIsUnchanged(t *testing.T) {
	src := strings.Replace(string(sizedDoc(14, 0)), "## Tasks\n", "## Tasks\n\n- [x] T1 S1 a: a. Route: inline. Commit abcdef1\n", 1)
	src = strings.Replace(src, "## Specs\n", "## Specs\n\n- S1 [test]: one\n", 1)
	src = strings.Replace(src, "- L14 2026-11-28 note:", "- L14 2026-11-28 user:", 1)
	repo, path := writeTaskDoc(t, []byte(src))
	moved, archive, err := Compact(repo, path)
	if err != nil || moved != 3 {
		t.Fatalf("Compact moved %d, %v; want 3", moved, err)
	}
	got, _ := os.ReadFile(path)
	want := strings.Replace(src, "- L2 2026-11-28 note: entry 2\n- L3 2026-11-28 note: entry 3\n- L4 2026-11-28 note: entry 4\n", "  L2-L4 are archived in .bushi/tasks/archive/x/log.md\n", 1)
	if string(got) != want {
		t.Errorf("document:\n%s\nwant\n%s", got, want)
	}
	arch, _ := os.ReadFile(archive)
	if want := "# Archived Log of x\n\n- L2 2026-11-28 note: entry 2\n- L3 2026-11-28 note: entry 3\n- L4 2026-11-28 note: entry 4\n"; string(arch) != want {
		t.Errorf("archive = %q, want %q", arch, want)
	}
}

// roundsDoc has 40 Log entries, every task done, evidence [S1] at L3 and L8, [S2] at L5, [S3] at L7 and
// [T1] at L9, the closing proof; roundsMore is L41-L60, whose evidence at L45 and L50 supersedes L8, L5
// and L9.
func roundsDoc() (src, more []byte) {
	s := string(sizedDoc(40, 0))
	s = strings.Replace(s, "## Specs\n", "## Specs\n\n- S1 [walk]: one\n- S2 [walk]: two\n- S3 [demo]: three\n", 1)
	s = strings.Replace(s, "## Scope\n", "## Scope\n\n- In: all\n", 1)
	s = strings.Replace(s, "## Tasks\n", "## Tasks\n\n- [x] T1 S1,S2 a: a. Route: inline. Commit abcdef1\n- [x] T2 S3 b: b. Route: inline. Commit abcdef2\n", 1)
	for n, refs := range map[int]string{3: "S1", 5: "S2", 7: "S3", 8: "S1", 9: "T1"} {
		s = strings.Replace(s, fmt.Sprintf("- L%d 2026-11-28 note:", n), fmt.Sprintf("- L%d 2026-11-28 evidence [%s]:", n, refs), 1)
	}
	var m strings.Builder
	for i := 41; i <= 60; i++ {
		kind := "note"
		switch i {
		case 45:
			kind = "evidence [S1]"
		case 50:
			kind = "evidence [S2]"
		}
		fmt.Fprintf(&m, "- L%d 2026-11-29 %s: entry %d\n", i, kind, i)
	}
	return []byte(s), []byte(m.String())
}

func TestCompactKeepsEveryEntryAcrossRounds(t *testing.T) {
	src, more := roundsDoc()
	repo, path := writeTaskDoc(t, src)
	archive := filepath.Join(repo, Dir, "archive", "x", "log.md")
	compactTwice := func(round int) (doc, arch []byte) {
		t.Helper()
		if _, _, err := Compact(repo, path); err != nil {
			t.Fatalf("round %d: %v", round, err)
		}
		doc, _ = os.ReadFile(path)
		arch, _ = os.ReadFile(archive)
		moved, _, err := Compact(repo, path)
		doc2, _ := os.ReadFile(path)
		arch2, _ := os.ReadFile(archive)
		if moved != 0 || err != nil || string(doc2) != string(doc) || string(arch2) != string(arch) {
			t.Errorf("round %d: the second compact moved %d, %v, or rewrote a file", round, moved, err)
		}
		if r := Check("x", doc); len(r.Errors) > 0 {
			t.Errorf("round %d: the compacted document is invalid: %v", round, r.Errors)
		}
		return doc, arch
	}
	doc, arch1 := compactTwice(1)
	if got, want := logEntries(t, doc, arch1), logEntries(t, src); !maps.Equal(got, want) {
		t.Errorf("round 1: live plus archive differs from the original:\n%v\nwant\n%v", got, want)
	}
	if err := os.WriteFile(path, append(doc, more...), 0o644); err != nil {
		t.Fatal(err)
	}
	doc, arch2 := compactTwice(2)
	if got, want := logEntries(t, doc, arch2), logEntries(t, src, more); !maps.Equal(got, want) {
		t.Errorf("round 2: live plus archive differs from the original:\n%v\nwant\n%v", got, want)
	}
	live, inArch1, inArch2 := logEntries(t, doc), logEntries(t, arch1), logEntries(t, arch2)
	for _, id := range []string{"L5", "L8", "L9"} {
		if _, ok := inArch1[id]; ok {
			t.Errorf("%s was archived in round 1", id)
		}
		if _, ok := inArch2[id]; !ok {
			t.Errorf("%s was not archived in round 2", id)
		}
		if _, ok := live[id]; ok {
			t.Errorf("%s is still live after round 2", id)
		}
	}
	for _, id := range []string{"L7", "L45", "L50"} {
		if _, ok := live[id]; !ok {
			t.Errorf("%s left the document in round 2:\n%s", id, doc)
		}
	}
}

func TestCompactRerunAfterArchiveWriteInSecondRound(t *testing.T) {
	src, more := roundsDoc()
	repo, path := writeTaskDoc(t, src)
	archive := filepath.Join(repo, Dir, "archive", "x", "log.md")
	if _, _, err := Compact(repo, path); err != nil {
		t.Fatal(err)
	}
	doc, _ := os.ReadFile(path)
	grown := append(doc, more...)
	if err := os.WriteFile(path, grown, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Compact(repo, path); err != nil {
		t.Fatal(err)
	}
	want, _ := os.ReadFile(path)
	// The archive was written but the document write failed: the document is as before that compact.
	if err := os.WriteFile(path, grown, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Compact(repo, path); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	arch, _ := os.ReadFile(archive)
	if string(got) != string(want) {
		t.Errorf("the rerun left a different document:\n%s\nwant\n%s", got, want)
	}
	if got, want := logEntries(t, got, arch), logEntries(t, src, more); !maps.Equal(got, want) {
		t.Errorf("live plus archive differs from the original:\n%v\nwant\n%v", got, want)
	}
}

func TestCompactKeepsTheOnlyEvidenceOfADoneTestSpec(t *testing.T) {
	src := strings.Replace(string(sizedDoc(21, 0)), "## Tasks\n", "## Tasks\n\n- [x] T1 S1 a: a. Route: inline. Commit abcdef1\n", 1)
	src = strings.Replace(src, "## Specs\n", "Goal of x.\n\n## Specs\n\n- S1 [test]: one\n", 1)
	src = strings.Replace(src, "## Scope\n", "## Scope\n\n- In: all\n", 1)
	src = strings.Replace(src, "- L2 2026-11-28 note:", "- L2 2026-11-28 evidence [T1,S1]:", 1)
	src = strings.Replace(src, "- L21 2026-11-28 note:", "- L21 2026-11-28 user:", 1)
	if r := Check("x", []byte(src)); len(r.Errors) != 0 || len(r.Warnings) != 0 {
		t.Fatalf("fixture: errors %v, warnings %v", r.Errors, r.Warnings)
	}
	repo, path := writeTaskDoc(t, []byte(src))
	if _, _, err := Compact(repo, path); err != nil {
		t.Fatal(err)
	}
	got, _ := os.ReadFile(path)
	if !strings.Contains(string(got), "- L2 2026-11-28 evidence [T1,S1]: entry 2\n") || strings.Contains(string(got), "- L3 ") {
		t.Errorf("L2 left the document:\n%s", got)
	}
	if r := Check("x", got); len(r.Errors) != 0 || len(r.Warnings) != 0 {
		t.Errorf("after compact: errors %v, warnings %v\n%s", r.Errors, r.Warnings, got)
	}
}

func TestCompactKeepsTheDecisionThatDropsASpec(t *testing.T) {
	repo := repoOnFeature(t, "feat/x")
	src := string(sizedDoc(15, 0))
	src = strings.Replace(src, "## Specs\n", "## Specs\n\n- S1 [test]: \"a\"\n- S2 [test]: \"b\"\n", 1)
	src = strings.Replace(src, "## Tasks\n", "## Tasks\n\n- [ ] T1 S1 one: a. Route: inline.\n", 1)
	src = strings.Replace(src, "- L2 2026-11-28 note: entry 2\n", "- L2 2026-11-28 decision [S2]: dropped, moved to another milestone\n", 1)
	path := filepath.Join(repo, Dir, "x.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(texts(Check("x", []byte(src)).Warnings), "S2 is not referenced") {
		t.Fatal("fixture: the drop decision does not account for S2")
	}
	if _, _, err := Compact(repo, path); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "- L2 2026-11-28 decision [S2]: dropped") || strings.Contains(texts(Check("x", got).Warnings), "S2 is not referenced") {
		t.Errorf("compaction archived the decision that drops S2:\n%s", got)
	}
}

func compactSrc(t *testing.T, src string) string {
	t.Helper()
	repo := repoOnFeature(t, "feat/x")
	path := filepath.Join(repo, Dir, "x.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, _, err := Compact(repo, path); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(got)
}

func TestCompactKeepsOnlyTheLatestDecisionOfAnUncitedSpec(t *testing.T) {
	src := string(sizedDoc(20, 0))
	src = strings.Replace(src, "## Specs\n", "## Specs\n\n- S1 [test]: \"a\"\n- S2 [test]: \"b\"\n", 1)
	src = strings.Replace(src, "## Tasks\n", "## Tasks\n\n- [ ] T1 S1 one: a. Route: inline.\n", 1)
	src = strings.Replace(src, "- L2 2026-11-28 note: entry 2\n", "- L2 2026-11-28 decision [S2]: first\n", 1)
	src = strings.Replace(src, "- L3 2026-11-28 note: entry 3\n", "- L3 2026-11-28 decision [S1]: cited spec decision\n", 1)
	src = strings.Replace(src, "- L4 2026-11-28 note: entry 4\n", "- L4 2026-11-28 decision [S2]: latest\n", 1)
	src = strings.Replace(src, "- L5 2026-11-28 note: entry 5\n", "- L5 2026-11-28 evidence [S1]: go test ok\n", 1)
	got := compactSrc(t, src)
	if strings.Contains(got, "decision [S2]: first") || !strings.Contains(got, "- L4 2026-11-28 decision [S2]: latest") ||
		strings.Contains(got, "cited spec decision") || !strings.Contains(got, "- L5 2026-11-28 evidence [S1]: go test ok") {
		t.Errorf("unexpected compaction")
	}
	r := Check("x", []byte(got))
	if len(r.Errors) != 0 || strings.Contains(texts(r.Warnings), "S2 is not referenced") {
		t.Errorf("after compact: %v %s", r.Errors, texts(r.Warnings))
	}
}
