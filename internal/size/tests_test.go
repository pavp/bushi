package size

import "testing"

func TestMeasureLinesCountsTestsApartFromTheTotal(t *testing.T) {
	dir, git := repo(t)
	base := git("rev-parse", "HEAD")
	writeFile(t, dir, "main.go", lines(10))
	writeFile(t, dir, "main_test.go", lines(5))
	writeFile(t, dir, "pkg/testdata/fixture.txt", lines(7))
	writeFile(t, dir, "pkg/render.golden", lines(3))
	writeFile(t, dir, "web/a.spec.ts", lines(2))
	writeFile(t, dir, "go.sum", lines(50))
	writeFile(t, dir, "pkg/testdata/go.sum", lines(50))
	writeFile(t, dir, "ui/__snapshots__/a_test.snap", lines(50))
	writeFile(t, dir, ".bushi/tasks/x_test.md", lines(50))
	writeFile(t, dir, "gen/api_test.go", lines(50))
	writeFile(t, dir, ".gitattributes", "gen/** linguist-generated\n")
	git("add", "-A", "-f")
	git("commit", "-q", "-m", "one")
	got, err := MeasureLines(dir, base)
	if err != nil {
		t.Fatal(err)
	}
	if want := (Lines{Total: 28, Tests: 17}); got != want {
		t.Errorf("MeasureLines = %+v, want %+v (excluded paths count in neither)", got, want)
	}
	if n, err := Measure(dir, base); err != nil || n != 28 {
		t.Errorf("Measure = %d, %v; want the total 28", n, err)
	}
}

func TestSliceLinesAddsTheNextCommitsTests(t *testing.T) {
	dir, git := repo(t)
	base := git("rev-parse", "--short", "HEAD")
	src := doc("400", "1 a T1 "+base)
	writeFile(t, dir, "a.go", lines(4))
	writeFile(t, dir, "a_test.go", lines(6))
	git("add", "-A")
	git("commit", "-q", "-m", "one")
	writeFile(t, dir, "testdata/b.txt", lines(3))
	writeFile(t, dir, "b.go", lines(2))
	git("add", "-A")
	row, got, err := SliceLines(dir, src, "feat/x", &Next{})
	if err != nil || row.Start != base {
		t.Fatalf("SliceLines = %q, %v", row.Start, err)
	}
	if want := (Lines{Total: 15, Tests: 9}); got != want {
		t.Errorf("SliceLines = %+v, want %+v", got, want)
	}
	if _, n, err := Slice(dir, src, "feat/x", &Next{}); err != nil || n != 15 {
		t.Errorf("Slice = %d, %v; want 15", n, err)
	}
}

func TestObserveReportCarriesTheTestLines(t *testing.T) {
	dir, git := repo(t)
	base := git("rev-parse", "--short", "HEAD")
	writeFile(t, dir, "a.go", lines(4))
	writeFile(t, dir, "a_test.go", lines(6))
	git("add", "-A")
	git("commit", "-q", "-m", "one")
	r, ok, err := Observe(dir, doc("5", "1 a T1 "+base), "feat/x")
	if err != nil || !ok || r.Lines != 10 || r.Tests != 6 {
		t.Errorf("Observe = %+v, %v, %v; want 10 lines, 6 of them tests", r, ok, err)
	}
}

func TestIsTestNamesWhatTheCommitHookAndTheSizeCount(t *testing.T) {
	for p, want := range map[string]bool{
		"a_test.go": true, "x/a.test.ts": true, "a.spec.js": true, "test_a.py": true, "ATest.java": true,
		"pkg/testdata/f.txt": true, "testdata/a/b.json": true, "x/render.golden": true,
		"abTest.ts": false, "main.go": false, "mytestdata/f.txt": false, "a.golden.go": false,
	} {
		if got := IsTest(p); got != want {
			t.Errorf("IsTest(%q) = %v, want %v", p, got, want)
		}
	}
	for _, p := range []string{"pkg/testdata/f.txt", "x/render.golden"} {
		if IsTestFile(p) {
			t.Errorf("IsTestFile(%q) = true: the commit hook counts name forms only", p)
		}
	}
	if dir, stem, ext, ok := TestParts("pkg/a_test.go"); !ok || dir != "pkg/" || stem != "a" || ext != ".go" {
		t.Errorf("TestParts = %q %q %q %v", dir, stem, ext, ok)
	}
}
