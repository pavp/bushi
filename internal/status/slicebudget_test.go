package status

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestWriteShowsTheSliceBudget(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	dir := t.TempDir()
	git := func(args ...string) string {
		out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@e", "-c", "user.name=t"}, args...)...).Output()
		if err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q", "-b", "main")
	git("commit", "-q", "--allow-empty", "-m", "base")
	base := git("rev-parse", "--short", "HEAD")
	git("switch", "-q", "-c", "feat/x-1-a")
	if err := os.WriteFile(filepath.Join(dir, "a.go"), []byte("1\n2\n3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("add", "a.go")
	git("commit", "-q", "-m", "a")
	src := func(budget string) []byte {
		return []byte("---\ntask: x\nbranch: feat/x\nbase: main\nbase-commit: " + base + "\nbudget: 400\nslices:\n  - 1 a T1 " + base + budget + "\n---\n\n## Tasks\n\n- [ ] T1 S1 a: next. Route: inline.\n")
	}
	for budget, want := range map[string]string{
		" budget=600":       "slice: 1 a since " + base + ": 3 of 600 committed changed lines (slice budget)\n",
		" budget=exception": "slice: 1 a since " + base + ": 3 committed changed lines (slice budget: exception)\n",
		"":                  "slice: 1 a since " + base + ": 3 of 400 committed changed lines\n",
	} {
		var out bytes.Buffer
		Write(&out, Input{Repo: dir, Path: "x.md", Branch: "feat/x-1-a", Src: src(budget)})
		if !strings.Contains(out.String(), want) {
			t.Errorf("row%q: status lacks %q:\n%s", budget, want, out.String())
		}
	}
}
