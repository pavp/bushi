package taskdoc

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func committedRepo(t *testing.T) string {
	t.Helper()
	dir := gitRepo(t)
	for _, args := range [][]string{
		{"checkout", "-q", "-b", "main"},
		{"-c", "user.email=t@example.com", "-c", "user.name=t", "commit", "-q", "--allow-empty", "-m", "init"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	return dir
}

func TestNewWritesAValidScaffoldOnTheFeatureBranch(t *testing.T) {
	dir := committedRepo(t)
	if out, err := exec.Command("git", "-C", dir, "switch", "-q", "-c", "feat/demo").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	path, err := New(NewOptions{Repo: dir, Name: "demo", Test: "go test ./...", Budget: 400, BudgetSource: "default", Today: "2026-11-28"})
	if err != nil {
		t.Fatal(err)
	}
	if path != filepath.Join(dir, ".bushi", "tasks", "demo.md") {
		t.Errorf("path = %s", path)
	}
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if r := Check("demo", src); len(r.Errors) != 0 {
		t.Fatalf("errors %v", r.Errors)
	}
	for key, want := range map[string]string{"branch": "feat/demo", "base": "main", "test": "go test ./...", "budget": "400", "created": "2026-11-28"} {
		if got := FrontmatterValue(src, key); got != want {
			t.Errorf("%s = %q, want %q", key, got, want)
		}
	}
	if got := FrontmatterValue(src, "base-commit"); !sha.MatchString(got) {
		t.Errorf("base-commit = %q", got)
	}
	if exclude, _ := os.ReadFile(filepath.Join(dir, ".git", "info", "exclude")); !strings.Contains(string(exclude), ".bushi/") {
		t.Error("New did not exclude .bushi/")
	}
}

func TestNewRefusesAnUnbornRepository(t *testing.T) {
	dir := t.TempDir()
	for _, branch := range []string{"main", "feat/demo"} {
		if out, err := exec.Command("git", "-C", dir, "init", "-q", "-b", branch).CombinedOutput(); err != nil {
			t.Fatalf("%v %s", err, out)
		}
		if _, err := New(NewOptions{Repo: dir, Name: "demo", Budget: 400, BudgetSource: "default", Today: "2026-11-28"}); !errors.Is(err, ErrUnborn) {
			t.Errorf("on unborn %s: err = %v, want ErrUnborn", branch, err)
		}
		if _, err := os.Stat(filepath.Join(dir, Dir, "demo.md")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("on unborn %s: the document was written (%v)", branch, err)
		}
		if err := os.RemoveAll(filepath.Join(dir, ".git")); err != nil {
			t.Fatal(err)
		}
	}
}

func TestNewRefusals(t *testing.T) {
	dir := committedRepo(t)
	if _, err := New(NewOptions{Repo: dir, Name: "demo", Budget: 400, BudgetSource: "default", Today: "2026-11-28"}); !errors.Is(err, ErrOnBase) {
		t.Errorf("on the base branch: err = %v, want ErrOnBase", err)
	}
	if out, err := exec.Command("git", "-C", dir, "switch", "-q", "-c", "feat/demo").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	opts := NewOptions{Repo: dir, Name: "demo", Budget: 400, BudgetSource: "default", Today: "2026-11-28"}
	if _, err := New(opts); err != nil {
		t.Fatal(err)
	}
	if _, err := New(opts); !errors.Is(err, ErrExists) {
		t.Errorf("second run: err = %v, want ErrExists", err)
	}
	if _, err := New(NewOptions{Repo: dir, Name: "Bad Name", Budget: 400, BudgetSource: "default", Today: "2026-11-28"}); !errors.Is(err, ErrName) {
		t.Errorf("bad name: err = %v, want ErrName", err)
	}
}
