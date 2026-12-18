package size

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
)

func repo(t *testing.T) (string, func(args ...string) string) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	dir := t.TempDir()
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
	return dir, git
}

func writeFile(t *testing.T, dir, name, content string) {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func lines(n int) string { return strings.Repeat("x\n", n) }

func TestMeasureSkipsWhatTheSkillsSkip(t *testing.T) {
	dir, git := repo(t)
	base := git("rev-parse", "HEAD")
	writeFile(t, dir, "main.go", lines(10))
	writeFile(t, dir, "old.go", lines(20))
	writeFile(t, dir, "go.sum", lines(50))
	writeFile(t, dir, "web/package-lock.json", lines(50))
	writeFile(t, dir, "ui/__snapshots__/a.snap", lines(50))
	writeFile(t, dir, "gen/api.pb.go", lines(50))
	writeFile(t, dir, ".gitattributes", "gen/** linguist-generated\n")
	writeFile(t, dir, ".bushi/tasks/x.md", lines(50))
	writeFile(t, dir, "logo.png", "\x00\x01\x02binary")
	git("add", "-A", "-f")
	git("commit", "-q", "-m", "one")
	got, err := Measure(dir, base)
	if err != nil {
		t.Fatal(err)
	}
	if got != 31 {
		t.Errorf("Measure = %d, want 31 (main.go 10, old.go 20, .gitattributes 1)", got)
	}
	start := git("rev-parse", "HEAD")
	git("mv", "old.go", "renamed.go")
	writeFile(t, dir, "renamed.go", lines(21))
	git("commit", "-q", "-am", "rename")
	if got, err := Measure(dir, start); err != nil || got != 1 {
		t.Errorf("rename with one added line measured %d, %v; want 1", got, err)
	}
}

func TestMeasureCountsDocumentationInTheTotalAndApart(t *testing.T) {
	dir, git := repo(t)
	base := git("rev-parse", "HEAD")
	writeFile(t, dir, ".gitattributes", "docs/** linguist-documentation\nREADME.md linguist-documentation\n")
	writeFile(t, dir, "main.go", lines(10))
	writeFile(t, dir, "README.md", lines(20))
	writeFile(t, dir, "docs/a.md", lines(30))
	writeFile(t, dir, "docs/testdata/x.md", lines(5))
	git("add", "-A")
	git("commit", "-q", "-m", "one")
	got, err := MeasureLines(dir, base)
	if err != nil {
		t.Fatal(err)
	}
	if want := (Lines{Total: 67, Tests: 5, Docs: 50}); got != want {
		t.Errorf("MeasureLines = %+v, want %+v (docs in the total, the testdata file a test)", got, want)
	}
}

func TestTheRepositoryMarksItsDocumentation(t *testing.T) {
	src, err := os.ReadFile("../../.gitattributes")
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"docs/** linguist-documentation", "README.md linguist-documentation"} {
		if !strings.Contains(string(src), want) {
			t.Errorf(".gitattributes lacks %q", want)
		}
	}
}

func TestMeasureSkipsTheLockfilesOfOtherEcosystems(t *testing.T) {
	dir, git := repo(t)
	base := git("rev-parse", "HEAD")
	writeFile(t, dir, "main.py", lines(10))
	for _, name := range []string{"poetry.lock", "uv.lock", "Pipfile.lock", "Gemfile.lock", "composer.lock", "pubspec.lock", "Package.resolved", "Podfile.lock", "mix.lock", "flake.lock", "bun.lock", "packages.lock.json", "gradle.lockfile"} {
		writeFile(t, dir, "pkg/"+name, lines(50))
	}
	git("add", "-A")
	git("commit", "-q", "-m", "one")
	if got, err := Measure(dir, base); err != nil || got != 10 {
		t.Errorf("Measure = %d, %v; want 10 (main.py alone)", got, err)
	}
}

func TestLockfilesMatchTheSlicingSkill(t *testing.T) {
	src, err := os.ReadFile("../content/skills/bushi-slice-diff/references/slicing-details.md")
	if err != nil {
		t.Fatal(err)
	}
	m := regexp.MustCompile("lockfiles \\(([^)]*)\\)").FindSubmatch(src)
	if m == nil {
		t.Fatal("slicing-details.md no longer lists its lockfiles")
	}
	var named []string
	for _, name := range regexp.MustCompile("`([^`]+)`").FindAllSubmatch(m[1], -1) {
		if !slices.Contains(lockfiles, string(name[1])) {
			t.Errorf("the skill skips %s but Measure counts it", name[1])
		}
		named = append(named, string(name[1]))
	}
	for _, name := range lockfiles {
		if !slices.Contains(named, name) {
			t.Errorf("Measure skips %s but the skill does not list it", name)
		}
	}
}

func doc(budget string, rows ...string) []byte {
	s := "---\ntask: x\nbranch: feat/x\nbase: main\nbase-commit: BASE\ntest: go test ./...\ncreated: 2026-11-28\nbudget: " + budget + "\nbudget-source: default\nforecast:\ndelivery:\nslices:\n"
	for _, r := range rows {
		s += "  - " + r + "\n"
	}
	return []byte(s + "---\n")
}

func TestStart(t *testing.T) {
	tests := []struct {
		name, branch string
		rows         []string
		want         string
	}{
		{"no rows uses base-commit", "feat/x", nil, "BASE"},
		{"unstarted rows use base-commit", "feat/x", []string{"1 a T1", "2 b T2"}, "BASE"},
		{"the last started row", "feat/x", []string{"1 a T1 aaaaaaa", "2 b T2 bbbbbbb", "3 c T3"}, "bbbbbbb"},
		{"the slice branch's own row", "feat/x-1-a", []string{"1 a T1 aaaaaaa", "2 b T2 bbbbbbb"}, "aaaaaaa"},
		{"a slice branch whose row is unstarted", "feat/x-3-c", []string{"1 a T1 aaaaaaa", "3 c T3"}, "aaaaaaa"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := Start(t.TempDir(), doc("400", tt.rows...), tt.branch); got != tt.want {
				t.Errorf("Start = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestSliceOnAChainTrackerCountsOnlyItsOwnCommits(t *testing.T) {
	dir, git := repo(t)
	base := git("rev-parse", "--short", "HEAD")
	chain := []byte(strings.Replace(strings.Replace(string(doc("5", "1 a T1 "+base)), "delivery:\n", "delivery: chain\n", 1), "BASE", base, 1))
	git("switch", "-q", "-c", "feat/x")
	git("switch", "-q", "-c", "feat/x-1-a")
	writeFile(t, dir, "a.txt", lines(300))
	git("add", "-A")
	git("commit", "-q", "-m", "slice 1")
	if _, n, err := Slice(dir, chain, "feat/x-1-a", nil); err != nil || n != 300 {
		t.Errorf("slice branch measured %d, %v; want 300", n, err)
	}
	git("switch", "-q", "feat/x")
	git("merge", "-q", "--no-ff", "-m", "merge slice 1", "feat/x-1-a")
	if row, n, err := Slice(dir, chain, "feat/x", nil); err != nil || n != 0 || row.Start != base {
		t.Errorf("tracker after a merge = %q, %d, %v; want %q, 0: merged slices are measured on their branches", row.Start, n, err, base)
	}
	if _, ok, err := Observe(dir, chain, "feat/x"); err != nil || ok {
		t.Errorf("reported the merged chain on the tracker: %v, %v", ok, err)
	}
	writeFile(t, dir, "b.txt", lines(7))
	git("add", "-A")
	git("commit", "-q", "-m", "direct")
	if _, n, err := Slice(dir, chain, "feat/x", nil); err != nil || n != 7 {
		t.Errorf("tracker with a direct commit measured %d, %v; want 7", n, err)
	}
	if r, ok, err := Observe(dir, chain, "feat/x"); err != nil || !ok || r.Lines != 7 || r.Start != base {
		t.Errorf("direct tracker work over budget not reported: %+v, %v, %v", r, ok, err)
	}
	writeFile(t, dir, "c.txt", lines(2))
	git("add", "c.txt")
	if _, n, err := Slice(dir, chain, "feat/x", &Next{}); err != nil || n != 9 {
		t.Errorf("tracker with a staged commit measured %d, %v; want 9", n, err)
	}
}

func TestStartInfersAnUnstartedSliceFromThePreviousSliceBranch(t *testing.T) {
	dir, git := repo(t)
	git("switch", "-q", "-c", "feat/x")
	git("switch", "-q", "-c", "feat/x-1-a")
	writeFile(t, dir, "a.txt", lines(300))
	git("add", "-A")
	git("commit", "-q", "-m", "slice 1")
	first := git("rev-parse", "--short", "feat/x")
	end1 := git("rev-parse", "--short", "HEAD")
	git("switch", "-q", "-c", "feat/x-2-b")
	writeFile(t, dir, "b.txt", lines(3))
	git("add", "-A")
	git("commit", "-q", "-m", "slice 2")
	d := doc("400", "1 a T1 "+first, "2 b T2")

	start := Start(dir, d, "feat/x-2-b")
	if start != end1 {
		t.Fatalf("Start = %q, want the tip of feat/x-1-a %q", start, end1)
	}
	if n, err := Measure(dir, start); err != nil || n != 3 {
		t.Errorf("Measure = %d, %v; want 3 (slice 2 alone)", n, err)
	}
	git("switch", "-q", "feat/x-1-a")
	if got := Start(dir, doc("400", "1 a T1", "2 b T2"), "feat/x-1-a"); got != first {
		t.Errorf("Start of an unstarted slice 1 = %q, want the feature branch %q", got, first)
	}
}

func TestObserveReportsOncePerSliceStartAndBudget(t *testing.T) {
	dir, git := repo(t)
	base := git("rev-parse", "HEAD")
	d := func(budget string) []byte { return []byte(strings.Replace(string(doc(budget)), "BASE", base, 1)) }
	commit := func(name string, n int) {
		writeFile(t, dir, name, lines(n))
		git("add", "-A")
		git("commit", "-q", "-m", name)
	}
	observe := func(src []byte) (Report, bool) {
		t.Helper()
		r, ok, err := Observe(dir, src, "feat/x")
		if err != nil {
			t.Fatal(err)
		}
		return r, ok
	}
	commit("a.go", 30)
	if _, ok := observe(d("50")); ok {
		t.Error("reported a slice under budget")
	}
	commit("b.go", 30)
	r, ok := observe(d("50"))
	if !ok || r.Lines != 60 || r.Budget != 50 || r.Start != base {
		t.Errorf("over budget: %+v, %v", r, ok)
	}
	if _, ok := observe(d("50")); ok {
		t.Error("reported again without a HEAD change")
	}
	commit("c.go", 5)
	if r, ok := observe(d("50")); !ok || r.New {
		t.Errorf("a landed commit over a budget already reported is not a new overrun: %+v, %v", r, ok)
	}
	commit("d.go", 5)
	if r, ok := observe(d("60")); !ok || !r.New || r.Budget != 60 {
		t.Errorf("a new budget was not reported: %+v, %v", r, ok)
	}
	commit("e.go", 5)
	if r, ok := observe(d("exception")); !ok || !r.Exception || r.New {
		t.Errorf("a landed commit under budget: exception: %+v, %v", r, ok)
	}
	gitDir := git("rev-parse", "--absolute-git-dir")
	if _, err := os.Stat(filepath.Join(gitDir, "bushi", "size.json")); err != nil {
		t.Errorf("no state under the git dir: %v", err)
	}
}
