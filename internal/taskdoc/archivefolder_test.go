package taskdoc

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// flatArchive turns what Compact wrote into the layout older versions left: the archive as
// archive/x.md and the document's marker line naming it.
func flatArchive(t *testing.T, repo, path string) string {
	t.Helper()
	flat := filepath.Join(repo, Dir, "archive", "x.md")
	if err := os.Rename(filepath.Join(repo, Dir, "archive", "x", "log.md"), flat); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(repo, Dir, "archive", "x")); err != nil {
		t.Fatal(err)
	}
	doc, _ := os.ReadFile(path)
	doc = []byte(strings.Replace(string(doc), "archive/x/log.md", "archive/x.md", 1))
	if err := os.WriteFile(path, doc, 0o644); err != nil {
		t.Fatal(err)
	}
	return flat
}

func compactedDoc(t *testing.T) (repo, path string) {
	t.Helper()
	repo, path = writeTaskDoc(t, sizedDoc(15, 0))
	if moved, _, err := Compact(repo, path); err != nil || moved != 4 {
		t.Fatalf("Compact = %d, %v", moved, err)
	}
	return repo, path
}

func TestCompactMovesAFlatArchiveIntoTheFolderBeforeAppending(t *testing.T) {
	repo, path := compactedDoc(t)
	flat := flatArchive(t, repo, path)
	oldArchive, _ := os.ReadFile(flat)
	doc, _ := os.ReadFile(path)
	doc = append(doc, "- L16 2026-11-28 note: entry 16\n- L17 2026-11-28 note: entry 17\n"...)
	if err := os.WriteFile(path, doc, 0o644); err != nil {
		t.Fatal(err)
	}
	moved, archive, err := Compact(repo, path)
	if err != nil || moved != 2 {
		t.Fatalf("Compact = %d, %v", moved, err)
	}
	if _, err := os.Stat(flat); !os.IsNotExist(err) {
		t.Errorf("the flat archive is still there: %v", err)
	}
	got, _ := os.ReadFile(archive)
	if !strings.HasPrefix(string(got), string(oldArchive)) || !strings.Contains(string(got), "- L6 ") {
		t.Errorf("the folder archive lost the flat content or the new entries:\n%s", got)
	}
	after, _ := os.ReadFile(path)
	if !strings.Contains(string(after), "  L2-L7 are archived in .bushi/tasks/archive/x/log.md\n") || strings.Contains(string(after), "archive/x.md") {
		t.Errorf("the marker line was not fixed:\n%s", after)
	}
	if r := Check("x", after); len(r.Errors) > 0 {
		t.Errorf("invalid after the move: %v", r.Errors)
	}
}

func TestCompactMovesAFlatArchiveWhenNothingIsLeftToCompact(t *testing.T) {
	repo, path := compactedDoc(t)
	flat := flatArchive(t, repo, path)
	oldArchive, _ := os.ReadFile(flat)
	before, _ := os.ReadFile(path)
	moved, archive, err := Compact(repo, path)
	if err != nil || moved != 0 {
		t.Fatalf("Compact = %d, %v", moved, err)
	}
	if _, err := os.Stat(flat); !os.IsNotExist(err) {
		t.Errorf("the flat archive is still there: %v", err)
	}
	if got, _ := os.ReadFile(archive); string(got) != string(oldArchive) {
		t.Errorf("the archive content changed in the move:\n%s", got)
	}
	want := strings.Replace(string(before), "archive/x.md", "archive/x/log.md", 1)
	after, _ := os.ReadFile(path)
	if string(after) != want {
		t.Errorf("only the marker line should change:\n%s", after)
	}
	if copyPath, _ := BackupPath(repo, path); copyPath != "" {
		if c, _ := os.ReadFile(copyPath); string(c) != want {
			t.Error("the backup copy was not refreshed")
		}
	}
	if moved, _, err := Compact(repo, path); moved != 0 || err != nil {
		t.Errorf("a second compact moved %d, %v", moved, err)
	}
	if again, _ := os.ReadFile(path); string(again) != want {
		t.Error("a second compact rewrote the document")
	}
}

func TestCompactMovesAFlatArchiveWhenTheDocumentHoldsNoMarker(t *testing.T) {
	repo, path := writeTaskDoc(t, sizedDoc(3, 0))
	flat := filepath.Join(repo, Dir, "archive", "x.md")
	if err := os.MkdirAll(filepath.Dir(flat), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(flat, []byte("# Archived Log of x\n\n- L2 old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(path)
	if _, _, err := Compact(repo, path); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(filepath.Join(repo, Dir, "archive", "x", "log.md"))
	if err != nil || !strings.Contains(string(got), "- L2 old") {
		t.Errorf("the archive was not moved: %q, %v", got, err)
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Errorf("a document without a marker line changed:\n%s", after)
	}
}

func TestCompactOfAnUnfilledScaffoldStillMovesAFlatArchive(t *testing.T) {
	dir := committedRepo(t)
	if out, err := exec.Command("git", "-C", dir, "switch", "-q", "-c", "feat/demo").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	path, err := New(NewOptions{Repo: dir, Name: "demo", Budget: 400, BudgetSource: "default", Today: "2026-11-28"})
	if err != nil {
		t.Fatal(err)
	}
	flat := filepath.Join(dir, Dir, "archive", "demo.md")
	if err := os.MkdirAll(filepath.Dir(flat), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(flat, []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if moved, _, err := Compact(dir, path); moved != 0 || err != nil {
		t.Fatalf("Compact = %d, %v", moved, err)
	}
	if got, err := os.ReadFile(filepath.Join(dir, Dir, "archive", "demo", "log.md")); err != nil || string(got) != "old\n" {
		t.Errorf("the flat archive was not moved: %q, %v", got, err)
	}
}

func TestCompactRefusesWhenBothArchivesExist(t *testing.T) {
	repo, path := compactedDoc(t)
	flat := flatArchive(t, repo, path)
	folder := filepath.Join(repo, Dir, "archive", "x", "log.md")
	if err := os.MkdirAll(filepath.Dir(folder), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(folder, []byte("# Archived Log of x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(path)
	_, _, err := Compact(repo, path)
	if err == nil || !strings.Contains(err.Error(), flat) || !strings.Contains(err.Error(), folder) {
		t.Fatalf("err = %v, want one naming %s and %s", err, flat, folder)
	}
	if after, _ := os.ReadFile(path); string(after) != string(before) {
		t.Error("the document changed")
	}
	if _, err := os.Stat(flat); err != nil {
		t.Errorf("the flat archive was touched: %v", err)
	}
}

func TestCompactKeepsAnArchiveFolderUntouchedWhenNothingIsLeft(t *testing.T) {
	repo, path := compactedDoc(t)
	archive := filepath.Join(repo, Dir, "archive", "x", "log.md")
	doc, _ := os.ReadFile(path)
	arch, _ := os.ReadFile(archive)
	if moved, _, err := Compact(repo, path); moved != 0 || err != nil {
		t.Fatalf("Compact = %d, %v", moved, err)
	}
	if d, _ := os.ReadFile(path); string(d) != string(doc) {
		t.Error("the document changed")
	}
	if a, _ := os.ReadFile(archive); string(a) != string(arch) {
		t.Error("the archive changed")
	}
}

func TestNewRefusesAnArchivedNameAndKeepsTheBranchFree(t *testing.T) {
	dir := committedRepo(t)
	if out, err := exec.Command("git", "-C", dir, "switch", "-q", "-c", "feat/demo").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if err := os.MkdirAll(filepath.Join(dir, Dir, "archive", "demo"), 0o755); err != nil {
		t.Fatal(err)
	}
	opts := NewOptions{Repo: dir, Name: "demo", Budget: 400, BudgetSource: "default", Today: "2026-11-28"}
	_, err := New(opts)
	if !errors.Is(err, ErrArchived) {
		t.Fatalf("err = %v, want ErrArchived", err)
	}
	for _, want := range []string{"archive/demo/", "pick another name"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("the refusal lacks %q: %v", want, err)
		}
	}
	if _, err := os.Stat(filepath.Join(dir, Dir, "demo.md")); !os.IsNotExist(err) {
		t.Errorf("a document was written: %v", err)
	}
	opts.Name = "demo-2"
	if _, err := New(opts); err != nil {
		t.Errorf("the branch of an archived task stays free: %v", err)
	}
}

func TestNewIgnoresAnArchiveFolderOfAnotherName(t *testing.T) {
	dir := committedRepo(t)
	if out, err := exec.Command("git", "-C", dir, "switch", "-q", "-c", "feat/demo").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if err := os.MkdirAll(filepath.Join(dir, Dir, "archive", "other"), 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := New(NewOptions{Repo: dir, Name: "demo", Budget: 400, BudgetSource: "default", Today: "2026-11-28"}); err != nil {
		t.Errorf("err = %v", err)
	}
}

func TestSizeHintNamesTheArchiveFolder(t *testing.T) {
	hint := compactHint("demo")
	if n := strings.Count(hint, ".bushi/tasks/archive/demo/log.md"); n != 2 || strings.Contains(hint, "archive/demo.md") {
		t.Errorf("hint = %s", hint)
	}
}
