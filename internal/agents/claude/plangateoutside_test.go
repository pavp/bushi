package claude

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// outsidePlan returns a repository whose two-slice plan was written from parent, a directory in no repository.
func outsidePlan(t *testing.T) (parent, repo, doc string) {
	t.Helper()
	repo, doc = repoOnBranch(t, "feat/x"), ""
	parent, doc = t.TempDir(), filepath.Join(repo, ".bushi", "tasks", "x.md")
	writePlanFrom(t, parent, repo, doc)
	return parent, repo, doc
}

func writePlanFrom(t *testing.T, cwd, repo, doc string) {
	t.Helper()
	putPlan(t, repo, doc)
	postToolUse(t, cwd, doc)
}

// putPlan writes a two-slice plan without any hook seeing it.
func putPlan(t *testing.T, repo, doc string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(doc), 0o755); err != nil {
		t.Fatal(err)
	}
	src := strings.NewReplacer("DELIVERY", "", "BASE", shortRef(t, repo, "main")).Replace(gateDoc)
	if err := os.WriteFile(doc, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
}

const planWaitsText = "waits for the user's approval"

func wantWaits(t *testing.T, what, got string) {
	t.Helper()
	if !strings.Contains(got, planWaitsText) {
		t.Errorf("%s: got %q, want the plan's refusal", what, got)
	}
}

func wantRuns(t *testing.T, what, got string) {
	t.Helper()
	if got != "" {
		t.Errorf("%s: got %q, want it to run", what, got)
	}
}

func writerLaunch(t *testing.T, cwd, repo string) string {
	t.Helper()
	return launchDecision(t, cwd, "bushi-writer", "Work in "+repo+" on T1 (S1) of .bushi/tasks/x.md.\n\n## Edit surfaces\n\n- a.go\n")
}

func TestAPlanWrittenOutsideItsRepositoryWaitsForTheUser(t *testing.T) {
	withBushiConfig(t)
	parent, repo, doc := outsidePlan(t)
	source := filepath.Join(repo, "new", "a.go")
	relative, err := filepath.Rel(parent, source)
	if err != nil {
		t.Fatal(err)
	}
	commit := "git -C " + repo + " commit --allow-empty -m 'feat: x'"

	wantWaits(t, "edit", editRefusal(t, parent, "Edit", source))
	wantWaits(t, "relative edit", editRefusal(t, parent, "Write", relative))
	wantWaits(t, "commit", runPreToolUseBashAs(t, parent, "s1", commit))
	wantWaits(t, "writer launch", writerLaunch(t, parent, repo))
	wantRuns(t, "the task document", editRefusal(t, parent, "Edit", doc))
	wantRuns(t, "a file in no repository", editRefusal(t, parent, "Edit", filepath.Join(parent, "a.go")))
	wantRuns(t, "a repository without a plan", editRefusal(t, parent, "Edit", filepath.Join(repoOnBranch(t, "feat/y"), "a.go")))

	userSays(t, parent, "ok, stacked")

	wantRuns(t, "edit after the reply", editRefusal(t, parent, "Edit", source))
	wantRuns(t, "edit from inside after the reply", editRefusal(t, repo, "Edit", source))
	if got := runPreToolUseBashAs(t, parent, "s1", commit); strings.Contains(got, planWaitsText) {
		t.Errorf("commit after the reply: %q", got)
	}
	wantRuns(t, "writer launch after the reply", writerLaunch(t, parent, repo))
}

func TestAPlanAShellCommandWroteOutsideItsRepositoryWaits(t *testing.T) {
	for name, command := range map[string]func(repo, doc string) string{
		"redirect":          func(_, doc string) string { return "cat > " + doc + " <<'EOF'\nx\nEOF" },
		"after cd":          func(repo, _ string) string { return "cd " + repo + " && python3 plan.py" },
		"copied into place": func(_, doc string) string { return "cp /somewhere/x.md " + doc },
	} {
		t.Run(name, func(t *testing.T) {
			withBushiConfig(t)
			parent, repo := t.TempDir(), repoOnBranch(t, "feat/x")
			doc := filepath.Join(repo, ".bushi", "tasks", "x.md")
			putPlan(t, repo, doc)
			hookText(t, PostToolUseBash, map[string]any{"cwd": parent, "session_id": "s1", "tool_name": "Bash", "tool_input": map[string]any{"command": command(repo, doc)}})
			source := filepath.Join(repo, "a.go")
			wantWaits(t, "edit", editRefusal(t, parent, "Edit", source))
			userSays(t, parent, "ok")
			wantRuns(t, "edit after the reply", editRefusal(t, parent, "Edit", source))
		})
	}
}

func TestAReplyOutsideReleasesAnotherSessionsPlanThatStoppedThisOne(t *testing.T) {
	repo, _ := gateRepo(t, "")
	parent, source := t.TempDir(), filepath.Join(repo, "a.go")
	promptFrom(t, parent, "hello", map[string]any{"session_id": "s2"})
	wantWaits(t, "edit before the reply", editRefusalFor(t, parent, "s2", "Edit", source))
	promptFrom(t, parent, "go ahead", map[string]any{"session_id": "s2"})
	wantRuns(t, "edit after the reply", editRefusalFor(t, parent, "s2", "Edit", source))
}

func TestAReplyReleasesThePlanWhenTheSessionLeftItsRepository(t *testing.T) {
	for name, cwd := range map[string]string{"no repository": t.TempDir(), "another repository": repoOnBranch(t, "feat/y")} {
		t.Run(name, func(t *testing.T) {
			repo, _ := gateRepo(t, "")
			source := filepath.Join(repo, "a.go")
			wantWaits(t, "edit before the reply", editRefusal(t, repo, "Edit", source))
			userSays(t, cwd, "ok")
			wantRuns(t, "edit after the reply", editRefusal(t, repo, "Edit", source))
		})
	}
}

func TestSkipWordsOutsideReachOnlyTheRepositoryThatStoppedLast(t *testing.T) {
	withBushiConfig(t)
	parent, first, _ := outsidePlan(t)
	second := repoOnBranch(t, "feat/x")
	writePlanFrom(t, parent, second, filepath.Join(second, ".bushi", "tasks", "x.md"))
	wantWaits(t, "second", editRefusal(t, parent, "Edit", filepath.Join(second, "a.go")))
	wantWaits(t, "first", editRefusal(t, parent, "Edit", filepath.Join(first, "a.go")))
	userSays(t, parent, skipWords)
	wantRuns(t, "first after the skip", editRefusal(t, parent, "Edit", filepath.Join(first, "a.go")))
	wantWaits(t, "second after the skip", editRefusal(t, parent, "Edit", filepath.Join(second, "a.go")))
}

func TestSkipWordsInsideARepositoryLeaveAnotherOneWaiting(t *testing.T) {
	withBushiConfig(t)
	_, repo, _ := outsidePlan(t)
	userSays(t, repoOnBranch(t, "feat/y"), skipWords)
	wantWaits(t, "edit", editRefusal(t, repo, "Edit", filepath.Join(repo, "a.go")))
}

func TestASessionInARepositoryStillEditsAnotherOneWhosePlanWaits(t *testing.T) {
	repo, _ := gateRepo(t, "")
	wantRuns(t, "edit", editRefusal(t, repoOnBranch(t, "feat/y"), "Edit", filepath.Join(repo, "a.go")))
}
