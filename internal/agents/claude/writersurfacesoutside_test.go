package claude

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAWriterOutsideARepositoryKeepsToItsSurfaces(t *testing.T) {
	parent, repo := devRepo(t)
	fromRepo := writerTranscript(t, "a491d275c31365759", writerPromptText)
	fromParent := writerTranscript(t, "a491d275c31365759", "## Edit surfaces\n- app/internal/a.go\n- app/docs/\n")
	for _, tc := range []struct{ name, transcript, path, rel string }{
		{"a file the repository's paths leave out", fromRepo, filepath.Join(repo, "internal", "c.go"), "app/internal/c.go"},
		{"a relative path", fromRepo, "app/README.md", "app/README.md"},
		{"a file the folder's paths leave out", fromParent, filepath.Join(repo, "internal", "c.go"), "app/internal/c.go"},
		{"a directory not created yet", fromParent, filepath.Join(repo, "new", "sub", "c.go"), "app/new/sub/c.go"},
		{"a git hook", fromParent, filepath.Join(repo, ".git", "hooks", "x"), "app/.git/hooks/x"},
	} {
		wantSurfaceRefusal(t, tc.name, writerEdit(t, parent, "bushi-writer", tc.transcript, tc.path), tc.rel)
	}
	for _, tc := range []struct{ name, transcript, path string }{
		{"a file the repository's paths list", fromRepo, filepath.Join(repo, "internal", "a.go")},
		{"a relative path to it", fromRepo, "app/internal/a.go"},
		{"a file the folder's paths list", fromParent, filepath.Join(repo, "internal", "a.go")},
		{"a file under a directory of the folder's paths", fromParent, filepath.Join(repo, "docs", "x", "new.md")},
		{"a file in no repository", fromParent, filepath.Join(parent, "notes.md")},
	} {
		wantRuns(t, tc.name, writerEdit(t, parent, "bushi-writer", tc.transcript, tc.path))
	}
}

func TestASurfaceThatNamesAWholeRepositoryFromOutsideGrantsNothing(t *testing.T) {
	parent, repo := devRepo(t)
	for _, entry := range []string{"app", "app/", "app/*", "app/**", "a*/**", "*"} {
		tr := writerTranscript(t, "a491d275c31365759", "## Edit surfaces\n- "+entry+"\n")
		out := writerEdit(t, parent, "bushi-writer", tr, filepath.Join(repo, "internal", "c.go"))
		wantSurfaceRefusal(t, entry, out, "app/internal/c.go")
		if want := `drop "` + entry + `" from ## Edit surfaces: it covers the whole repository`; !strings.Contains(strings.ReplaceAll(out, `\"`, `"`), want) {
			t.Errorf("%s: got %s, want it to hold %q", entry, out, want)
		}
	}
}

func TestAWriterOutsideReachesANestedRepositoryByAnyEnclosingOne(t *testing.T) {
	parent, repo := devRepo(t)
	gitIn(t, repo, "init", "-q", filepath.Join(repo, "vendor", "lib"))
	inner := filepath.Join(repo, "vendor", "lib", "x.go")
	for _, entry := range []string{"x.go", "vendor/lib/", "app/vendor/lib/x.go"} {
		tr := writerTranscript(t, "a491d275c31365759", "## Edit surfaces\n- "+entry+"\n")
		wantRuns(t, entry, writerEdit(t, parent, "bushi-writer", tr, inner))
	}
	tr := writerTranscript(t, "a491d275c31365759", writerPromptText)
	wantSurfaceRefusal(t, "a nested file no entry lists", writerEdit(t, parent, "bushi-writer", tr, inner), "app/vendor/lib/x.go")
}

func TestAWriterOutsideReadsNamesThatStartWithTwoDots(t *testing.T) {
	parent, repo := devRepo(t)
	tr := writerTranscript(t, "a491d275c31365759", "## Edit surfaces\n- internal/a.go\n- ..listed\n")
	for _, rel := range []string{"..data", "..d/f"} {
		wantSurfaceRefusal(t, rel, writerEdit(t, parent, "bushi-writer", tr, filepath.Join(repo, rel)), "app/"+rel)
	}
	wantRuns(t, "a listed name", writerEdit(t, parent, "bushi-writer", tr, filepath.Join(repo, "..listed")))
}

func TestASurfaceThatAlsoMatchesTheRepositorysNameStillListsItsFiles(t *testing.T) {
	parent, repo := devRepo(t)
	next := filepath.Join(parent, "next.js")
	if err := os.Rename(repoOnBranch(t, "feat/x"), next); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ entry, listed, unlisted, rel string }{
		{"*.js", filepath.Join(next, "src", "i.js"), filepath.Join(next, "src", "i.go"), "next.js/src/i.go"},
		{"app/", filepath.Join(repo, "app", "models.py"), filepath.Join(repo, "internal", "c.go"), "app/internal/c.go"},
	} {
		tr := writerTranscript(t, "a491d275c31365759", "## Edit surfaces\n- "+tc.entry+"\n")
		wantRuns(t, tc.entry, writerEdit(t, parent, "bushi-writer", tr, tc.listed))
		wantSurfaceRefusal(t, tc.entry, writerEdit(t, parent, "bushi-writer", tr, tc.unlisted), tc.rel)
	}
}
