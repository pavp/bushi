package claude

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// folderOfRepos returns a directory in no repository holding app on feat/x and web on feat/y, each with the task
// document of its branch.
func folderOfRepos(t *testing.T) (parent, app, web string) {
	t.Helper()
	parent, app = devRepo(t)
	web = filepath.Join(parent, "web")
	if err := os.Rename(repoOnBranch(t, "feat/y"), web); err != nil {
		t.Fatal(err)
	}
	base := "base-commit: " + shortRef(t, app, "main")
	putDoc(t, app, "x", strings.NewReplacer("task: demo", "task: x", "branch: feat/demo", "branch: feat/x", "base-commit: b850a76", base).Replace(hookDoc))
	putDoc(t, web, "y", strings.NewReplacer("task: demo", "task: y", "branch: feat/demo", "branch: feat/y", "base-commit: b850a76", base).Replace(hookDoc))
	return parent, app, web
}

func startOutside(t *testing.T, cwd, source string) string {
	t.Helper()
	return runSessionStart(t, map[string]any{"cwd": cwd, "session_id": "s1", "source": source})
}

func TestSessionStartInAFolderNamesTheTasksOfItsRepositories(t *testing.T) {
	parent, app, web := folderOfRepos(t)
	if err := os.Rename(repoOnBranch(t, "feat/none"), filepath.Join(parent, "bare")); err != nil {
		t.Fatal(err)
	}
	for _, source := range []string{"startup", "clear", "resume", "compact"} {
		got := startOutside(t, parent, source)
		for _, want := range []string{
			"- app, branch feat/x: " + filepath.Join(app, ".bushi", "tasks", "x.md") + "\n",
			"- web, branch feat/y: " + filepath.Join(web, ".bushi", "tasks", "y.md") + "\n",
			"config directory is ",
		} {
			if !strings.Contains(got, want) {
				t.Errorf("%s: context lacks %q: %q", source, want, got)
			}
		}
		if strings.Contains(got, "bare") || strings.Contains(got, "Active task document") {
			t.Errorf("%s: context names a repository without a task, or orders one resumed: %q", source, got)
		}
	}
}

func TestSessionStartInAFolderFindsTheTaskOfALinkedWorktree(t *testing.T) {
	parent, app, _ := folderOfRepos(t)
	gitIn(t, app, "switch", "-q", "main")
	gitIn(t, app, "worktree", "add", "-q", filepath.Join(parent, "app-x"), "feat/x")
	if got, want := startOutside(t, parent, "startup"), "- app-x, branch feat/x: "+filepath.Join(app, ".bushi", "tasks", "x.md"); !strings.Contains(got, want) {
		t.Errorf("context = %q, want it to hold %q", got, want)
	}
}

func TestSessionStartInAFolderSaysHowManyRepositoriesItDidNotRead(t *testing.T) {
	parent, _, _ := folderOfRepos(t)
	for i := range folderReposRead {
		if err := os.MkdirAll(filepath.Join(parent, fmt.Sprintf("a%02d", i), ".git"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.MkdirAll(filepath.Join(parent, fmt.Sprintf("a%02d", i), ".bushi", "tasks"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if got, want := startOutside(t, parent, "startup"), "2 more repositories here were not read"; !strings.Contains(got, want) {
		t.Errorf("context = %q, want it to hold %q", got, want)
	}
}

func TestAResumedFolderSessionAnnouncesOnlyWhereItWorked(t *testing.T) {
	for _, tc := range []struct {
		name string
		work func(t *testing.T, parent, web string)
	}{
		{"an edit", func(t *testing.T, parent, web string) {
			writeFile(t, web, "a.go", "package x\n")
			postToolUse(t, parent, filepath.Join(web, "a.go"))
		}},
		{"a commit", func(t *testing.T, parent, web string) {
			writeFile(t, web, "a.go", "package x\n")
			runBash(t, parent, parent, "cd web && git add a.go && git -c user.email=t@e -c user.name=t commit -qm 'feat: a'")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			parent, app, web := folderOfRepos(t)
			withDefaultLevels(t)
			postBashFrom(t, parent, "s1", "git -C "+app+" log")
			tc.work(t, parent, web)
			doc := filepath.Join(web, ".bushi", "tasks", "y.md")
			for _, source := range []string{"resume", "compact"} {
				got := startOutside(t, parent, source)
				if !strings.Contains(got, "Active task document for branch feat/y: "+doc) || !strings.Contains(got, "reconcile") || strings.Contains(got, "x.md") {
					t.Errorf("%s: context = %q, want only %s, to be reconciled", source, got, doc)
				}
			}
			if got := runPreCompact(t, map[string]any{"cwd": parent, "session_id": "s1"}); !strings.Contains(got, "the task document "+doc) || strings.Contains(got, "x.md") {
				t.Errorf("summary instructions = %q, want only %s", got, doc)
			}
			if got := startOutside(t, parent, "startup"); !strings.Contains(got, "x.md") || !strings.Contains(got, "y.md") {
				t.Errorf("startup: context = %q, want both tasks", got)
			}
		})
	}
}

func TestAFolderSessionKeepsEveryTaskItWorkedOnThroughCompaction(t *testing.T) {
	parent, app, web := folderOfRepos(t)
	for _, repo := range []string{app, web} {
		writeFile(t, repo, "a.go", "package x\n")
		postToolUse(t, parent, filepath.Join(repo, "a.go"))
	}
	for what, got := range map[string]string{"summary": runPreCompact(t, map[string]any{"cwd": parent, "session_id": "s1"}), "start": startOutside(t, parent, "compact")} {
		if !strings.Contains(got, "x.md") || !strings.Contains(got, "y.md") {
			t.Errorf("%s = %q, want both tasks", what, got)
		}
	}
}

func TestASessionInARepositoryIsNotToldOfAnotherOneItEdited(t *testing.T) {
	_, app, web := folderOfRepos(t)
	writeFile(t, web, "a.go", "package x\n")
	postToolUse(t, app, filepath.Join(web, "a.go"))
	for what, got := range map[string]string{"summary": runPreCompact(t, map[string]any{"cwd": app, "session_id": "s1"}), "start": startOutside(t, app, "compact")} {
		if !strings.Contains(got, "x.md") || strings.Contains(got, "y.md") {
			t.Errorf("%s = %q, want only its own repository's task", what, got)
		}
	}
}
