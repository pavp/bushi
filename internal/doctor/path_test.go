package doctor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/check"
)

func executable(t *testing.T, dir string) string {
	t.Helper()
	p := filepath.Join(dir, "bushi")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestBushiDuplicatesOnPath(t *testing.T) {
	a, b, c, empty := t.TempDir(), t.TempDir(), t.TempDir(), t.TempDir()
	first := executable(t, a)
	executable(t, b)
	os.Symlink(first, filepath.Join(c, "bushi"))
	os.WriteFile(filepath.Join(empty, "bushi"), []byte("not executable"), 0o644)
	path := strings.Join([]string{a, c, empty, b}, string(os.PathListSeparator))
	got := pathFinding(path)
	if got.ID != "bushi-on-path" || got.Level != check.Warn || !strings.Contains(got.Message, filepath.Join(b, "bushi")) || !strings.Contains(got.Remedy, first) {
		t.Errorf("finding = %+v, want a warn naming the second binary and the one that runs", got)
	}
	if strings.Contains(got.Message, filepath.Join(c, "bushi")) || strings.Contains(got.Message, filepath.Join(empty, "bushi")) {
		t.Errorf("a symlink to the first binary or a non-executable file counted as a duplicate: %q", got.Message)
	}
	if got := pathFinding(strings.Join([]string{a, c}, string(os.PathListSeparator))); got.Level != check.OK {
		t.Errorf("one binary plus a symlink to it = %+v, want ok", got)
	}
}

func TestJSONHasASchemaAndStableIDs(t *testing.T) {
	report := Report{Findings: []check.Finding{
		{ID: "manifest", Level: check.OK, Message: "readable"},
		{ID: "artifacts", Level: check.Fail, Message: "x missing", Remedy: "run bushi install"},
	}}
	var out strings.Builder
	if err := report.WriteJSON(&out); err != nil {
		t.Fatal(err)
	}
	want := `{"schema":1,"failed":true,"findings":[{"id":"manifest","level":"ok","message":"readable"},{"id":"artifacts","level":"fail","message":"x missing","remedy":"run bushi install"}]}` + "\n"
	if out.String() != want {
		t.Errorf("json =\n%s\nwant\n%s", out.String(), want)
	}
}
