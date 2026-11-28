package taskdoc

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func writeDoc(t *testing.T, dir, name, branch string) {
	t.Helper()
	src := strings.NewReplacer("task: demo", "task: "+name, "branch: feat/demo", "branch: "+branch).Replace(validFrontmatter) + validBody
	if err := os.WriteFile(filepath.Join(dir, name+".md"), []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestCheckDirFlagsTwoDocumentsOnOneBranch(t *testing.T) {
	dir := t.TempDir()
	writeDoc(t, dir, "one", "feat/same")
	writeDoc(t, dir, "two", "feat/same")
	writeDoc(t, dir, "three", "feat/other")
	got, err := CheckDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"one", "two"} {
		if !strings.Contains(texts(got[filepath.Join(dir, name+".md")].Errors), "feat/same") {
			t.Errorf("%s: errors %v lack the shared branch", name, got[filepath.Join(dir, name+".md")].Errors)
		}
	}
	if errs := got[filepath.Join(dir, "three.md")].Errors; len(errs) != 0 {
		t.Errorf("three: errors %v", errs)
	}
}

func TestCheckDirWithoutDocuments(t *testing.T) {
	got, err := CheckDir(filepath.Join(t.TempDir(), "missing"))
	if err != nil || len(got) != 0 {
		t.Fatalf("got %v, %v", got, err)
	}
}

func gitRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	dir := t.TempDir()
	if out, err := exec.Command("git", "-C", dir, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	return dir
}

func TestEnsureExcludedAddsTheLineOnce(t *testing.T) {
	dir := gitRepo(t)
	for range 2 {
		if err := EnsureExcluded(dir); err != nil {
			t.Fatal(err)
		}
	}
	data, err := os.ReadFile(filepath.Join(dir, ".git", "info", "exclude"))
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(data), ".bushi/\n"); n != 1 {
		t.Errorf("exclude holds .bushi/ %d times:\n%s", n, data)
	}
	if out, err := exec.Command("git", "-C", dir, "check-ignore", "-q", ".bushi/").CombinedOutput(); err != nil {
		t.Errorf("git check-ignore .bushi/: %v %s", err, out)
	}
}

func TestEnsureExcludedCreatesTheInfoDirectory(t *testing.T) {
	dir := gitRepo(t)
	if err := os.RemoveAll(filepath.Join(dir, ".git", "info")); err != nil {
		t.Fatal(err)
	}
	if err := EnsureExcluded(dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, ".git", "info", "exclude")); err != nil {
		t.Fatal(err)
	}
}

func TestEnsureExcludedLeavesAnIgnoredDirectoryAlone(t *testing.T) {
	dir := gitRepo(t)
	if err := os.WriteFile(filepath.Join(dir, ".gitignore"), []byte(".bushi/\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := EnsureExcluded(dir); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(filepath.Join(dir, ".git", "info", "exclude")); strings.Contains(string(data), ".bushi/") {
		t.Errorf("exclude gained .bushi/ although .gitignore already covers it")
	}
}

func TestEnsureExcludedOutsideARepositoryDoesNothing(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	if err := EnsureExcluded(t.TempDir()); err != nil {
		t.Fatal(err)
	}
}
