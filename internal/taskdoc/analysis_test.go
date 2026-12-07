package taskdoc

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNewAnalysisWritesTheScaffoldOnTheBaseBranch(t *testing.T) {
	dir := committedRepo(t)
	path, err := NewAnalysis(dir, "export-csv", "2026-12-02")
	if err != nil {
		t.Fatalf("on the base branch: %v", err)
	}
	if path != filepath.Join(dir, ".bushi", "analysis", "export-csv.md") {
		t.Errorf("path = %s", path)
	}
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(string(src), "---\nanalysis: export-csv\ncreated: 2026-12-02\n---\n") {
		t.Errorf("frontmatter is not analysis and created only:\n%s", src)
	}
	for _, want := range []string{"## Question", "## Findings", "## Decisions", "## Discarded", "## Open", "## Log", "no tasks and no status", "verbatim", "(analysis D1)", ".bushi/analysis/export-csv/", "delete it and write answers O1 in the decision that answers it", "names the task that builds it", "never repeats ## Question"} {
		if !strings.Contains(string(src), want) {
			t.Errorf("scaffold lacks %q", want)
		}
	}
	for _, unwanted := range []string{"status:", "result:"} {
		if strings.Contains(string(src), unwanted) {
			t.Errorf("scaffold carries %q", unwanted)
		}
	}
	if exclude, _ := os.ReadFile(filepath.Join(dir, ".git", "info", "exclude")); !strings.Contains(string(exclude), ".bushi/") {
		t.Error("NewAnalysis did not exclude .bushi/")
	}
	if _, err := New(NewOptions{Repo: dir, Name: "export-csv", Budget: 400, BudgetSource: "default", Today: "2026-12-02"}); !errors.Is(err, ErrOnBase) {
		t.Errorf("task new on the base branch: err = %v, want ErrOnBase", err)
	}
}

func TestNewAnalysisRefusals(t *testing.T) {
	dir := committedRepo(t)
	path, err := NewAnalysis(dir, "export-csv", "2026-12-02")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("kept"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := NewAnalysis(dir, "export-csv", "2026-12-03"); !errors.Is(err, ErrAnalysisExists) {
		t.Errorf("second run: err = %v, want ErrAnalysisExists", err)
	}
	if got, _ := os.ReadFile(path); string(got) != "kept" {
		t.Errorf("second run overwrote the analysis: %q", got)
	}
	for _, name := range []string{"export", "export-csv-file-format", "Export-CSV", "export_csv", "-export-csv", "export--csv", "../export-csv", "x-y/../z", "", "a-b-", "é-b"} {
		if _, err := NewAnalysis(dir, name, "2026-12-02"); !errors.Is(err, ErrAnalysisName) {
			t.Errorf("%q: err = %v, want ErrAnalysisName", name, err)
		}
	}
	for _, name := range []string{"csv-file-format", "v2-api-x"} {
		if _, err := NewAnalysis(dir, name, "2026-12-02"); err != nil {
			t.Errorf("%q: %v", name, err)
		}
	}
	for err, next := range map[error]string{ErrAnalysisName: "as in analysis-document", ErrAnalysisExists: "keep adding to it"} {
		if !strings.Contains(err.Error(), next) {
			t.Errorf("%v names no next step %q", err, next)
		}
	}
}
