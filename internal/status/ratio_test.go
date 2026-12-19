package status

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// ratioRepo is a repository on feat/x-1-a whose main has one commit per test line count, each with 10 source lines.
func ratioRepo(t *testing.T, tests ...int) (dir, baseCommit string) {
	t.Helper()
	dir = t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@e", "-c", "user.name=t"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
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
	baseCommit = git("rev-parse", "--short", "HEAD")
	git("switch", "-q", "-c", "feat/x-1-a")
	if err := os.WriteFile(filepath.Join(dir, "f.go"), []byte("1\n2\n3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("add", "f.go")
	git("commit", "-q", "-m", "f")
	return dir, baseCommit
}

func ratioSrc(base string) []byte {
	return []byte("---\ntask: x\nbranch: feat/x\nbase: main\nbase-commit: " + base + "\nbudget: 400\nslices:\n  - 1 a T1 " + base + "\n---\n\n## Tasks\n\n- [ ] T1 S1 a: next. Route: inline.\n")
}

func TestWritePrintsTheRatioLineAfterTheSliceLine(t *testing.T) {
	dir, base := ratioRepo(t, 10, 12, 14, 16, 18)
	var out bytes.Buffer
	Write(&out, Input{Repo: dir, Path: "x.md", Branch: "feat/x-1-a", Src: ratioSrc(base), Base: "main"})
	want := "x.md (branch feat/x-1-a)\n" +
		"tasks: 0 of 1 done; next: T1 a (slice 1 a)\n" +
		"slice: 1 a since " + base + ": 3 of 400 committed changed lines\n" +
		"Forecast tests at 1.2-1.6 times the source lines (test:source ratio over the last 20 commits of main, median 1.4); give each item a source range and a test range, plus a docs range for passive docs, not multiplied by the ratio.\n" +
		"backup: missing\n" +
		"check: ok\n"
	if out.String() != want {
		t.Errorf("status =\n%s\nwant\n%s", out.String(), want)
	}
}

func TestWriteSaysTheRatioIsNotMeasuredUnderFiveCommits(t *testing.T) {
	dir, base := ratioRepo(t, 10, 12, 14, 16)
	var out bytes.Buffer
	Write(&out, Input{Repo: dir, Path: "x.md", Branch: "feat/x-1-a", Src: ratioSrc(base), Base: "main"})
	want := "Test:source ratio not measured (fewer than 5 commits of main with source changes); forecast tests at 1.5-3.5 times the source lines until it is, and passive docs as a docs range.\n"
	if !strings.Contains(out.String(), "\n"+want+"backup:") {
		t.Errorf("status lacks the not-measured line before backup:\n%s", out.String())
	}
}

func TestWriteSaysTheRatioIsNotMeasuredWhenTheBaseCannotBeRead(t *testing.T) {
	dir, base := ratioRepo(t, 10, 12, 14, 16, 18)
	var out bytes.Buffer
	Write(&out, Input{Repo: dir, Path: "x.md", Branch: "feat/x-1-a", Src: ratioSrc(base), Base: "gone"})
	want := "Test:source ratio not measured (fewer than 5 commits of gone with source changes); forecast tests at 1.5-3.5 times the source lines until it is, and passive docs as a docs range.\n"
	if !strings.Contains(out.String(), "\n"+want+"backup:") {
		t.Errorf("status lacks the not-measured line for an unreadable base:\n%s", out.String())
	}
}

func TestWriteKeepsEveryOtherLineWithTheRatioLine(t *testing.T) {
	dir, base := ratioRepo(t, 10, 12, 14, 16, 18)
	src := append(ratioSrc(base), "- [x] T2 S1 b: done. Route: inline. Commit "+base+".\n"...)
	var with, without bytes.Buffer
	Write(&without, Input{Repo: dir, Path: "x.md", Branch: "feat/x-1-a", Src: src})
	Write(&with, Input{Repo: dir, Path: "x.md", Branch: "feat/x-1-a", Src: src, Base: "main"})
	var kept []string
	for _, line := range strings.SplitAfter(with.String(), "\n") {
		if !strings.HasPrefix(line, "Forecast tests at ") {
			kept = append(kept, line)
		}
	}
	if got := strings.Join(kept, ""); got != without.String() {
		t.Errorf("status without the ratio line =\n%s\nwant\n%s", got, without.String())
	}
	if strings.Count(with.String(), "\n") != strings.Count(without.String(), "\n")+1 {
		t.Errorf("the ratio line is not exactly one added line:\n%s", with.String())
	}
}
