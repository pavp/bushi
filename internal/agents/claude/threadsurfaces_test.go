package claude

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// approvedThread is thread 1, running slice 2, of a plan whose ## Slices section is slices, with its plan
// approved from the coordinator's.
func approvedThread(t *testing.T, slices string) (wt, parent string) {
	t.Helper()
	wt, parent, worker := threadWorktreeFrom(t, slices, "2 two T2", true, nil)
	if err := ApproveThread(wt, parent, worker); err != nil {
		t.Fatal(err)
	}
	return wt, parent
}

func mkdirs(t *testing.T, dirs ...string) {
	t.Helper()
	for _, d := range dirs {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
}

func symlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
}

func TestAThreadEditsOnlyItsOwnSlicesFiles(t *testing.T) {
	wt, parent := approvedThread(t, threadSlices)
	outside := filepath.Join(t.TempDir(), "a.go")
	for _, tt := range []struct {
		name, tool, path, refused string
	}{
		{"its own file", "Edit", filepath.Join(wt, "main.go"), ""},
		{"a file its glob names", "Write", filepath.Join(wt, "internal", "x", "a.go"), ""},
		{"a new file in new directories under its glob", "Write", filepath.Join(wt, "internal", "x", "new", "deep.go"), ""},
		{"its task document", "Edit", filepath.Join(wt, ".bushi", "tasks", "x.md"), ""},
		{"a path outside the repository", "Write", outside, ""},
		{"another slice's file", "Edit", filepath.Join(wt, "one.go"), "one.go"},
		{"another slice's file named relative to cwd", "Write", "one.go", "one.go"},
		{"a file no slice names", "Write", filepath.Join(wt, "internal", "y.go"), "internal/y.go"},
		{"a file beside its glob's directory", "Write", filepath.Join(wt, "internal", "xy.go"), "internal/xy.go"},
		{"a notebook no slice names", "NotebookEdit", filepath.Join(wt, "nb.ipynb"), "nb.ipynb"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := editRefusal(t, wt, tt.tool, tt.path)
			if tt.refused == "" {
				if got != "" {
					t.Fatalf("refused: %s", got)
				}
				return
			}
			for _, want := range []string{tt.refused + " is outside this thread's files (main.go, internal/x/**)", "coordinator"} {
				if !strings.Contains(got, want) {
					t.Fatalf("refusal %q does not say %q", got, want)
				}
			}
		})
	}
	// The coordinator is no thread: every file stays editable there.
	repo := filepath.Dir(filepath.Dir(filepath.Dir(parent)))
	for _, p := range []string{"one.go", "internal/y.go"} {
		if got := editRefusal(t, repo, "Edit", filepath.Join(repo, p)); got != "" {
			t.Fatalf("the coordinator was refused %s: %s", p, got)
		}
	}
}

func TestAThreadEditThroughASymlinkIsCheckedWhereItLands(t *testing.T) {
	wt, _ := approvedThread(t, threadSlices)
	x := filepath.Join(wt, "internal", "x")
	other := filepath.Join(wt, "other")
	mkdirs(t, x, other)
	if err := os.WriteFile(filepath.Join(wt, "one.go"), []byte("package one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	symlink(t, "one.go", filepath.Join(wt, "link.go"))
	symlink(t, filepath.Join("internal", "x"), filepath.Join(wt, "alias"))
	symlink(t, filepath.Join("..", "..", "one.go"), filepath.Join(x, "esc.go"))
	symlink(t, other, filepath.Join(x, "out"))
	symlink(t, filepath.Join("..", "..", "two.go"), filepath.Join(x, "dang.go"))
	for _, tt := range []struct {
		name, path string
		refused    bool
	}{
		{"a link to another slice's file", filepath.Join(wt, "link.go"), true},
		{"a new file through a link to its directory", filepath.Join(wt, "alias", "b.go"), false},
		{"a link inside its glob to another slice's file", filepath.Join(x, "esc.go"), true},
		{"a new file through a linked directory inside its glob", filepath.Join(x, "out", "new.go"), true},
		{"a dangling link inside its glob to another slice's missing file", filepath.Join(x, "dang.go"), true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := editRefusal(t, wt, "Write", tt.path)
			if tt.refused != (got != "") {
				t.Fatalf("refused %v, want %v: %s", got != "", tt.refused, got)
			}
			if tt.refused && !strings.Contains(got, "outside this thread's files") {
				t.Fatalf("refusal %q does not name the thread's files", got)
			}
		})
	}
}

func TestAThreadWhoseSlicesListNoFilesEditsNothing(t *testing.T) {
	wt, _ := approvedThread(t, "")
	got := editRefusal(t, wt, "Edit", filepath.Join(wt, "main.go"))
	if !strings.Contains(got, "main.go is outside this thread's files (none)") {
		t.Fatalf("got %q", got)
	}
}

func TestThreadFilesNeverRefuseACommitOrALaunch(t *testing.T) {
	wt, _ := approvedThread(t, threadSlices)
	if err := os.WriteFile(filepath.Join(wt, "y.go"), []byte("package y\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, wt, "add", "y.go")
	if _, reason := preToolUseBashDecision(t, wt, "git commit -m 'feat: add y'", ""); strings.Contains(reason, "thread's files") {
		t.Fatalf("a commit was refused for the thread's files: %s", reason)
	}
	prompt := "Spec: .bushi/tasks/x.md, T2, S1. Read it until ## Log.\n\n## Edit surfaces\ny.go\n"
	if reason := launchDecision(t, wt, "bushi-writer", prompt); strings.Contains(reason, "thread's files") {
		t.Fatalf("a launch was refused for the thread's files: %s", reason)
	}
}

func TestAThreadPathSpelledInAnotherCaseIsStillChecked(t *testing.T) {
	wt, _ := approvedThread(t, threadSlices)
	if err := os.WriteFile(filepath.Join(wt, "one.go"), []byte("package one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dir, base := filepath.Split(wt)
	upper := filepath.Join(dir, strings.ToUpper(base))
	if _, err := os.Stat(upper); err != nil {
		t.Skip("the file system is case-sensitive")
	}
	if got := editRefusal(t, wt, "Edit", filepath.Join(upper, "one.go")); !strings.Contains(got, "one.go is outside this thread's files") {
		t.Fatalf("got %q", got)
	}
}

func TestAnUnapprovedThreadIsToldItsPlanWaitsBeforeItsFiles(t *testing.T) {
	wt, _, _ := threadWorktree(t, "2 two T2", false)
	got := editRefusal(t, wt, "Edit", filepath.Join(wt, "one.go"))
	if !strings.Contains(got, "only the coordinator approves a thread's plan") || strings.Contains(got, "outside this thread's files") {
		t.Fatalf("got %q", got)
	}
}

func TestAThreadPathsInAnotherCaseAndDanglingLinksAreChecked(t *testing.T) {
	wt, _ := approvedThread(t, threadSlices)
	x := filepath.Join(wt, "internal", "x")
	mkdirs(t, x)
	for _, f := range []string{"one.go", "main.go"} {
		if err := os.WriteFile(filepath.Join(wt, f), []byte("package p\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	links := map[string]string{
		"dang.go":     filepath.Join("..", "..", "two.go"),
		"dangdeep.go": filepath.Join("..", "..", "nope", "deep", "z.go"),
		"chain1.go":   "chain2.go",
		"chain2.go":   filepath.Join("..", "..", "three.go"),
		"caselink.go": filepath.Join("..", "..", "ONE.GO"),
		"dang2.go":    "inside.go",
		"dangout.go":  filepath.Join(t.TempDir(), "q.go"),
		"loopa.go":    "loopb.go",
		"loopb.go":    "loopa.go",
	}
	for name, target := range links {
		symlink(t, target, filepath.Join(x, name))
	}
	dir, base := filepath.Split(wt)
	upper := filepath.Join(dir, strings.ToUpper(base))
	if _, err := os.Stat(upper); err != nil {
		t.Skip("the file system is case-sensitive")
	}
	for _, tt := range []struct {
		name, tool, path, refused string
	}{
		{"another slice's file under the root in upper case", "Edit", filepath.Join(upper, "one.go"), "one.go"},
		{"a write of it", "Write", filepath.Join(upper, "one.go"), "one.go"},
		{"a notebook under the root in upper case", "NotebookEdit", filepath.Join(upper, "nb.ipynb"), "nb.ipynb"},
		{"a file no slice names under the root in upper case", "Write", filepath.Join(upper, "internal", "y.go"), "internal/y.go"},
		{"another slice's file in upper case", "Edit", filepath.Join(wt, "ONE.GO"), "one.go"},
		{"a dangling link to another slice's missing file", "Write", filepath.Join(x, "dang.go"), "two.go"},
		{"the same link under the root in upper case", "Write", filepath.Join(upper, "internal", "x", "dang.go"), "two.go"},
		{"a dangling link into missing directories", "Write", filepath.Join(x, "dangdeep.go"), "nope/deep/z.go"},
		{"a chain of links to a missing file", "Write", filepath.Join(x, "chain1.go"), "three.go"},
		{"a link to another slice's file in another case", "Write", filepath.Join(x, "caselink.go"), "one.go"},
		{"its own file under the root in upper case", "Edit", filepath.Join(upper, "main.go"), ""},
		{"its own file in upper case", "Edit", filepath.Join(wt, "MAIN.GO"), ""},
		{"its glob in mixed case", "Write", filepath.Join(upper, "INTERNAL", "X", "a.go"), ""},
		{"a new file in new directories under its glob in mixed case", "Write", filepath.Join(upper, "Internal", "X", "n", "new.go"), ""},
		{"its task document under the root in upper case", "Edit", filepath.Join(upper, ".bushi", "tasks", "x.md"), ""},
		{"a dangling link to a missing file inside its glob", "Write", filepath.Join(x, "dang2.go"), ""},
		{"a dangling link out of the repository", "Write", filepath.Join(x, "dangout.go"), ""},
		{"a loop of links", "Write", filepath.Join(x, "loopa.go"), ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := editRefusal(t, wt, tt.tool, tt.path)
			if tt.refused == "" {
				if got != "" {
					t.Fatalf("refused: %s", got)
				}
				return
			}
			if !strings.Contains(got, tt.refused+" is outside this thread's files") {
				t.Fatalf("refusal %q does not name %s", got, tt.refused)
			}
		})
	}
}
