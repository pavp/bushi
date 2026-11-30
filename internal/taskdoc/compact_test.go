package taskdoc

import (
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
	if moved != 4 || archive != filepath.Join(repo, Dir, "archive", "x.md") {
		t.Errorf("Compact = %d, %s", moved, archive)
	}
	got, _ := os.ReadFile(path)
	if r := Check("x", got); len(r.Errors) > 0 {
		t.Errorf("the compacted document is invalid: %v", r.Errors)
	}
	for _, want := range []string{"- L1 ", "  L2-L5 are archived in .bushi/tasks/archive/x.md\n", "- L6 ", "- L15 "} {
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
	if !strings.Contains(string(got), "  L2-L5 are archived in .bushi/tasks/archive/x.md\n") || strings.Contains(string(got), "- L5 ") {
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
