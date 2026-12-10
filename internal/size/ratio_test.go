package size

import (
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var ratioSeq int

// ratioCommits commits one change per pair of (source lines, test lines) on the current branch.
func ratioCommits(t *testing.T, dir string, git func(args ...string) string, pairs ...[2]int) {
	t.Helper()
	for _, p := range pairs {
		ratioSeq++
		n := ratioSeq
		if p[0] > 0 {
			writeFile(t, dir, fmt.Sprintf("src/f%d.go", n), lines(p[0]))
		}
		if p[1] > 0 {
			writeFile(t, dir, fmt.Sprintf("src/f%d_test.go", n), lines(p[1]))
		}
		git("add", "-A")
		git("commit", "-q", "-m", fmt.Sprintf("c%d", n))
	}
}

func near(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func TestTestRatioIsTheQuartilesOfEachCommitsTestsOverSource(t *testing.T) {
	dir, git := repo(t)
	ratioCommits(t, dir, git, [2]int{10, 10}, [2]int{10, 12}, [2]int{10, 14}, [2]int{10, 16}, [2]int{10, 18})
	got, err := TestRatio(dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	if got.Usable != 5 || !near(got.Q1, 1.2) || !near(got.Median, 1.4) || !near(got.Q3, 1.6) {
		t.Errorf("TestRatio = %+v, want 5 usable commits and quartiles 1.2, 1.4, 1.6", got)
	}
	if !got.Measured() {
		t.Error("5 usable commits are measured")
	}
}

func TestTestRatioInterpolatesBetweenCommits(t *testing.T) {
	dir, git := repo(t)
	for k := 1; k <= 8; k++ {
		ratioCommits(t, dir, git, [2]int{10, 5 * k})
	}
	got, err := TestRatio(dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	if !near(got.Q1, 1.375) || !near(got.Median, 2.25) || !near(got.Q3, 3.125) {
		t.Errorf("TestRatio = %+v, want 1.375, 2.25, 3.125 over 0.5 to 4.0", got)
	}
}

func TestTestRatioSkipsCommitsWithoutSourceLines(t *testing.T) {
	dir, git := repo(t)
	ratioCommits(t, dir, git, [2]int{10, 10}, [2]int{0, 30}, [2]int{10, 12})
	writeFile(t, dir, "go.sum", lines(40))
	writeFile(t, dir, ".bushi/tasks/x.md", lines(40))
	writeFile(t, dir, "ui/__snapshots__/a.snap", lines(40))
	writeFile(t, dir, "testdata/in.txt", lines(40))
	git("add", "-A", "-f")
	git("commit", "-q", "-m", "only excluded and test paths")
	ratioCommits(t, dir, git, [2]int{10, 14}, [2]int{10, 16}, [2]int{10, 18})
	got, err := TestRatio(dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	if got.Usable != 5 || !near(got.Median, 1.4) {
		t.Errorf("TestRatio = %+v, want the 5 commits with source lines, median 1.4", got)
	}
}

func TestTestRatioExcludedPathsDoNotCountAsSource(t *testing.T) {
	dir, git := repo(t)
	writeFile(t, dir, "src/a.go", lines(10))
	writeFile(t, dir, "src/a_test.go", lines(10))
	writeFile(t, dir, "go.sum", lines(500))
	writeFile(t, dir, "gen/api.go", lines(500))
	writeFile(t, dir, ".gitattributes", "gen/** linguist-generated\n")
	git("add", "-A")
	git("commit", "-q", "-m", "one")
	got, err := TestRatio(dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	if got.Usable != 1 || !near(got.Median, 10.0/11.0) {
		t.Errorf("TestRatio = %+v, want 10 test lines over 10 source lines and the 1-line .gitattributes", got)
	}
}

func TestTestRatioDocumentationPathsDoNotCountAsSource(t *testing.T) {
	dir, git := repo(t)
	writeFile(t, dir, ".gitattributes", "docs/** linguist-documentation\n")
	writeFile(t, dir, "src/a.go", lines(10))
	writeFile(t, dir, "src/a_test.go", lines(10))
	writeFile(t, dir, "docs/guide.md", lines(90))
	writeFile(t, dir, "docs/testdata/case.md", lines(5))
	git("add", "-A")
	git("commit", "-q", "-m", "code and docs")
	writeFile(t, dir, "docs/other.md", lines(40))
	git("add", "-A")
	git("commit", "-q", "-m", "docs only")
	got, err := TestRatio(dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	if got.Usable != 1 || !near(got.Median, 15.0/11.0) {
		t.Errorf("TestRatio = %+v, want one usable commit at 15 test lines over 11 source lines (docs left out, the docs-only commit dropped)", got)
	}
}

func TestTestRatioNeedsFiveUsableCommits(t *testing.T) {
	dir, git := repo(t)
	ratioCommits(t, dir, git, [2]int{10, 10}, [2]int{10, 12}, [2]int{0, 9}, [2]int{10, 14}, [2]int{10, 16})
	got, err := TestRatio(dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	if got.Usable != 4 || got.Measured() {
		t.Errorf("TestRatio = %+v, want 4 usable commits, not measured", got)
	}
	if line := got.Line("main"); !strings.Contains(line, "not measured") || !strings.Contains(line, "fewer than 5 commits of main with source changes") || strings.Contains(line, "\n") {
		t.Errorf("Line = %q, want one line saying the ratio is not measured", line)
	}
}

func TestTestRatioReadsOnlyTheLast20Commits(t *testing.T) {
	dir, git := repo(t)
	for range 5 {
		ratioCommits(t, dir, git, [2]int{10, 100})
	}
	for range 20 {
		ratioCommits(t, dir, git, [2]int{10, 10})
	}
	got, err := TestRatio(dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	if got.Usable != 20 || !near(got.Q3, 1.0) {
		t.Errorf("TestRatio = %+v, want the last 20 commits only", got)
	}
}

// mergeSide commits the (source, tests) pairs on a side branch and merges it into main with a merge commit.
func mergeSide(t *testing.T, dir string, git func(args ...string) string, name string, pairs ...[2]int) {
	t.Helper()
	git("switch", "-q", "-c", name)
	ratioCommits(t, dir, git, pairs...)
	git("switch", "-q", "main")
	git("merge", "-q", "--no-ff", "-m", "merge "+name, name)
}

func TestTestRatioCountsMergeCommitsAgainstTheirFirstParent(t *testing.T) {
	dir, git := repo(t)
	ratioCommits(t, dir, git, [2]int{10, 10}, [2]int{10, 20})
	mergeSide(t, dir, git, "side", [2]int{10, 20}, [2]int{10, 40})
	ratioCommits(t, dir, git, [2]int{10, 40}, [2]int{10, 50})
	got, err := TestRatio(dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	if got.Usable != 5 || !near(got.Q1, 2.0) || !near(got.Median, 3.0) || !near(got.Q3, 4.0) {
		t.Errorf("TestRatio = %+v, want 5 usable commits, the merge counted once as 20 source and 60 test lines (3.0): quartiles 2, 3, 4", got)
	}
}

func TestTestRatioCountsMergesWhenDirectCommitsOnlyCarryDocs(t *testing.T) {
	dir, git := repo(t)
	for k := range 5 {
		mergeSide(t, dir, git, fmt.Sprintf("side%d", k), [2]int{10, 10}, [2]int{10, 10})
		writeFile(t, dir, fmt.Sprintf("docs/d%d.md", k), lines(8))
		git("add", "-A")
		git("commit", "-q", "-m", fmt.Sprintf("docs %d", k))
	}
	got, err := TestRatio(dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	if got.Usable != 10 || !near(got.Q3, 1.0) || got.Q1 != 0 {
		t.Errorf("TestRatio = %+v, want the 5 merges (1.0) and the 5 docs commits (0.0) counted", got)
	}
}

func TestTestRatioNeverReadsARefAsAnOption(t *testing.T) {
	dir, git := repo(t)
	ratioCommits(t, dir, git, [2]int{10, 10}, [2]int{10, 12}, [2]int{10, 14}, [2]int{10, 16}, [2]int{10, 18})
	out := filepath.Join(t.TempDir(), "smuggled")
	got, _ := TestRatio(dir, "--output="+out)
	if _, err := os.Stat(out); err == nil {
		t.Errorf("TestRatio created %s: the ref was read as a git option", out)
	}
	if got.Measured() || got.Usable != 0 {
		t.Errorf("TestRatio = %+v, want not measured", got)
	}
}

func TestTestRatioReadsTheWindowNotOlderCommits(t *testing.T) {
	dir, git := repo(t)
	for range 5 {
		ratioCommits(t, dir, git, [2]int{10, 90})
	}
	for range 20 {
		ratioCommits(t, dir, git, [2]int{10, 10})
	}
	got, err := TestRatio(dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	if got.Usable != 20 || !near(got.Q1, 1.0) || !near(got.Median, 1.0) || !near(got.Q3, 1.0) {
		t.Errorf("TestRatio = %+v, want 20 usable commits and quartiles 1.0 from the last 20 only", got)
	}
}

func TestTestRatioTreatsDocsOnlyCommitsAsSource(t *testing.T) {
	dir, git := repo(t)
	ratioCommits(t, dir, git, [2]int{10, 10}, [2]int{10, 20}, [2]int{10, 30}, [2]int{10, 40})
	for k := range 2 {
		writeFile(t, dir, fmt.Sprintf("docs/d%d.md", k), lines(3))
		git("add", "-A")
		git("commit", "-q", "-m", fmt.Sprintf("docs %d", k))
	}
	got, err := TestRatio(dir, "main")
	if err != nil {
		t.Fatal(err)
	}
	if got.Usable != 6 || !near(got.Q1, 0.25) || !near(got.Q3, 2.75) {
		t.Errorf("TestRatio = %+v, want 6 usable commits (two docs-only at 0.0), Q1 0.25, Q3 2.75", got)
	}
}

func TestTestRatioSkipsTheRootCommit(t *testing.T) {
	dir, git := repo(t)
	git("switch", "-q", "--orphan", "fresh")
	ratioCommits(t, dir, git, [2]int{10, 10}, [2]int{10, 10}, [2]int{10, 10}, [2]int{10, 10}, [2]int{10, 10})
	got, err := TestRatio(dir, "fresh")
	if err != nil {
		t.Fatal(err)
	}
	if got.Usable != 4 || got.Measured() {
		t.Errorf("TestRatio = %+v, want the 4 commits after the root, not measured", got)
	}
}

func TestRatioLineIsOneInstructionWithTheQuartiles(t *testing.T) {
	line := Ratio{Q1: 1.14, Median: 1.5, Q3: 2.06, Usable: 12}.Line("main")
	want := "Forecast tests at 1.1-2.1 times the source lines (test:source ratio over the last 20 commits of main, median 1.5); give each item a source range and a test range, plus a docs range for passive docs, not multiplied by the ratio."
	if line != want {
		t.Errorf("Line = %q, want %q", line, want)
	}
}

func TestTestRatioNeverReadsOptionLikeRefs(t *testing.T) {
	dir, git := repo(t)
	ratioCommits(t, dir, git, [2]int{10, 10}, [2]int{10, 12}, [2]int{10, 14}, [2]int{10, 16}, [2]int{10, 18})
	out := filepath.Join(t.TempDir(), "x")
	for _, ref := range []string{"--all", "--branches", "--output=" + out + " main", "-n1"} {
		got, _ := TestRatio(dir, ref)
		if got.Measured() || got.Usable != 0 {
			t.Errorf("TestRatio(%q) = %+v, want not measured with 0 usable commits", ref, got)
		}
		if _, err := os.Stat(out); err == nil {
			t.Errorf("TestRatio(%q) created %s: the ref was read as a git option", ref, out)
		}
	}
}
