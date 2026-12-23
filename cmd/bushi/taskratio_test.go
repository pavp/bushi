package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// ratioRepo is a repository on feat/x whose main has one commit per test line count, each with 10 source lines.
func ratioRepo(t *testing.T, tests ...int) string {
	t.Helper()
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@e", "-c", "user.name=t"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	git("init", "-q", "-b", "main")
	git("commit", "-q", "--allow-empty", "-m", "base")
	for i, n := range tests {
		for name, lines := range map[string]int{fmt.Sprintf("a%d.go", i): 10, fmt.Sprintf("a%d_test.go", i): n} {
			if err := os.WriteFile(filepath.Join(dir, name), []byte(strings.Repeat("x\n", lines)), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		git("add", "-A")
		git("commit", "-q", "-m", fmt.Sprintf("c%d", i))
	}
	git("switch", "-q", "-c", "feat/x")
	t.Chdir(dir)
	return dir
}

func TestTaskNewPrintsTheTestToSourceRatio(t *testing.T) {
	ratioRepo(t, 10, 12, 14, 16, 18)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"task", "new", "x"}, &stdout, &stderr); code != 0 || stderr.Len() != 0 {
		t.Fatalf("task new: exit %d, stderr %q", code, stderr.String())
	}
	out := strings.Split(strings.TrimSuffix(stdout.String(), "\n"), "\n")
	want := "Forecast tests at 1.2-1.6 times the source lines (test:source ratio over the last 20 commits of main, median 1.4); give each item a source range and a test range, plus a docs range for passive docs, not multiplied by the ratio."
	if len(out) != 2 || !strings.HasPrefix(out[0], "wrote ") || !strings.HasSuffix(out[0], filepath.Join(".bushi", "tasks", "x.md")) || out[1] != want {
		t.Errorf("stdout = %q, want the written path and %q", stdout.String(), want)
	}
}

func TestTaskNewSaysTheRatioIsNotMeasuredUnderFiveCommits(t *testing.T) {
	ratioRepo(t, 10, 12, 14, 16)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"task", "new", "x"}, &stdout, &stderr); code != 0 || stderr.Len() != 0 {
		t.Fatalf("task new: exit %d, stderr %q", code, stderr.String())
	}
	out := strings.Split(strings.TrimSuffix(stdout.String(), "\n"), "\n")
	if len(out) != 2 || !strings.HasPrefix(out[0], "wrote ") || !strings.HasPrefix(out[1], "Test:source ratio not measured (fewer than 5 commits of main with source changes)") {
		t.Errorf("stdout = %q, want the written path and the not-measured line", stdout.String())
	}
}

func TestTaskNewKeepsItsDocumentAndFailuresAsTheyWere(t *testing.T) {
	dir := ratioRepo(t, 10, 12, 14, 16, 18)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"task", "new", "x"}, &stdout, &stderr); code != 0 {
		t.Fatalf("task new: exit %d, stderr %q", code, stderr.String())
	}
	src, err := os.ReadFile(filepath.Join(dir, ".bushi", "tasks", "x.md"))
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range []string{"task: x", "branch: feat/x", "base: main", "## Specs", "## Tasks", "## Log"} {
		if !strings.Contains(string(src), line) {
			t.Errorf("document lacks %q", line)
		}
	}
	if strings.Contains(string(src), "test:source") || strings.Contains(string(src), "Forecast tests") {
		t.Errorf("the ratio line is in the document:\n%s", src)
	}
	// An existing document is an error: nothing is written and no ratio line is printed.
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"task", "new", "x"}, &stdout, &stderr); code != 1 || stdout.Len() != 0 || stderr.Len() == 0 {
		t.Errorf("task new of an existing name: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
}

func TestTaskNewCountsTheMergesThatLandWorkOnMain(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@e", "-c", "user.name=t"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	write := func(name string, lines int) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, name), []byte(strings.Repeat("x\n", lines)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-q", "-b", "main")
	git("commit", "-q", "--allow-empty", "-m", "base")
	for i := range 5 {
		git("switch", "-q", "-c", fmt.Sprintf("side%d", i))
		write(fmt.Sprintf("a%d.go", i), 10)
		write(fmt.Sprintf("a%d_test.go", i), 20)
		git("add", "-A")
		git("commit", "-q", "-m", "work")
		git("switch", "-q", "main")
		git("merge", "-q", "--no-ff", "-m", "merge", fmt.Sprintf("side%d", i))
		write(fmt.Sprintf("notes%d.md", i), 3)
		git("add", "-A")
		git("commit", "-q", "-m", "docs")
	}
	git("switch", "-q", "-c", "feat/x")
	t.Chdir(dir)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"task", "new", "x"}, &stdout, &stderr); code != 0 || stderr.Len() != 0 {
		t.Fatalf("task new: exit %d, stderr %q", code, stderr.String())
	}
	if !strings.Contains(stdout.String(), "Forecast tests at 0.0-2.0 times the source lines (test:source ratio over the last 20 commits of main, median 1.0)") {
		t.Errorf("stdout = %q, want the ratio read from the 5 merges and the 5 docs commits", stdout.String())
	}
}

func TestTaskStatusReadsTheRatioFromTheDocumentBase(t *testing.T) {
	dir := ratioRepo(t, 10, 12, 14, 16, 18)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"task", "new", "x"}, &stdout, &stderr); code != 0 {
		t.Fatalf("task new: exit %d, stderr %q", code, stderr.String())
	}
	path := filepath.Join(dir, ".bushi", "tasks", "x.md")
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	// An empty base is a check error, so status exits 1, but it still prints the default branch's ratio.
	for _, tt := range []struct {
		base, want string
		code       int
	}{
		{"nosuch", "Test:source ratio not measured (fewer than 5 commits of nosuch with source changes)", 0},
		{"", "Forecast tests at 1.2-1.6 times the source lines (test:source ratio over the last 20 commits of main, median 1.4)", 1},
	} {
		doc := strings.Replace(string(src), "base: main\n", strings.TrimSpace("base: "+tt.base)+"\n", 1)
		if doc == string(src) {
			t.Fatal("the document has no base: main line")
		}
		if err := os.WriteFile(path, []byte(doc), 0o644); err != nil {
			t.Fatal(err)
		}
		stdout.Reset()
		stderr.Reset()
		if code := run([]string{"task", "status"}, &stdout, &stderr); code != tt.code || !strings.Contains(stdout.String(), tt.want) {
			t.Errorf("base %q: exit %d, stdout %q, stderr %q, want a line with %q", tt.base, code, stdout.String(), stderr.String(), tt.want)
		}
	}
}

func TestTaskNewSaysTheDefaultBranchIsUnknown(t *testing.T) {
	dir := ratioRepo(t, 10)
	for _, args := range [][]string{{"branch", "-m", "main", "develop"}, {"config", "init.defaultBranch", "none"}, {"remote", "add", "origin", t.TempDir()}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"task", "new", "x"}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "git remote set-head origin -a") || strings.Contains(stdout.String(), "ratio") {
		t.Errorf("exit %d, stdout %q, stderr %q; want the command that names the default branch", code, stdout.String(), stderr.String())
	}
}

func TestTaskNewIgnoresAnOptionLikeDefaultBranch(t *testing.T) {
	dir := ratioRepo(t, 10, 12, 14, 16, 18)
	for _, args := range [][]string{
		{"update-ref", "refs/remotes/origin/--output=relnew", "main"},
		{"symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/--output=relnew"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"task", "new", "x"}, &stdout, &stderr); code != 0 {
		t.Fatalf("task new: exit %d, stderr %q", code, stderr.String())
	}
	if want := "Test:source ratio not measured (fewer than 5 commits of --output=relnew"; !strings.Contains(stdout.String(), want) {
		t.Errorf("stdout = %q, want it to contain %q", stdout.String(), want)
	}
	if _, err := os.Stat(filepath.Join(dir, "relnew")); err == nil {
		t.Error("task new created relnew: the default branch was read as a git option")
	}
}
