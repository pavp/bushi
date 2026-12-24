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

func postBashFrom(t *testing.T, cwd, session, command string) {
	t.Helper()
	hookText(t, PostToolUseBash, map[string]any{"cwd": cwd, "session_id": session, "tool_name": "Bash", "tool_input": map[string]any{"command": command}})
}

// devRepo returns a repository at ~/dev/app on feat/x and its parent directory, under a scratch home.
func devRepo(t *testing.T) (parent, repo string) {
	t.Helper()
	withBushiConfig(t)
	home := realPath(t.TempDir())
	t.Setenv("HOME", home)
	parent, repo = filepath.Join(home, "dev"), filepath.Join(home, "dev", "app")
	if err := os.MkdirAll(parent, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(repoOnBranch(t, "feat/x"), repo); err != nil {
		t.Fatal(err)
	}
	return parent, repo
}

func TestAPlanWrittenByAnyShellFormOutsideWaits(t *testing.T) {
	for name, command := range map[string]string{
		"tilde":    "cat > ~/dev/app/.bushi/tasks/x.md <<'EOF'\nx\nEOF",
		"home":     "cat > \"$HOME/dev/app/.bushi/tasks/x.md\" <<'EOF'\nx\nEOF",
		"variable": "R=/x; cat > $R/.bushi/tasks/x.md <<'EOF'\nx\nEOF",
		"cd tilde": "cd ~/dev/app && python3 gen.py",
		"pushd":    "pushd app && cat > .bushi/tasks/x.md <<'EOF'\nx\nEOF",
		"python":   "python3 - <<'EOF'\nopen('x','w')\nEOF",
	} {
		for action, try := range map[string]func(t *testing.T, parent, repo string) string{
			"edit": func(t *testing.T, parent, repo string) string {
				return editRefusal(t, parent, "Edit", filepath.Join(repo, "a.go"))
			},
			"commit": func(t *testing.T, parent, repo string) string {
				return runPreToolUseBashAs(t, parent, "s1", "git -C "+repo+" commit --allow-empty -m 'feat: x'")
			},
			"launch": writerLaunch,
		} {
			t.Run(name+" "+action, func(t *testing.T) {
				parent, repo := devRepo(t)
				putPlan(t, repo, filepath.Join(repo, ".bushi", "tasks", "x.md"))
				postBashFrom(t, parent, "s1", command)
				wantWaits(t, action, try(t, parent, repo))
				userSays(t, parent, "ok")
				if got := try(t, parent, repo); strings.Contains(got, planWaitsText) {
					t.Errorf("%s after the reply: %q", action, got)
				}
			})
		}
	}
}

func TestAPlanAShellCommandWroteOutsideTakesTheReplyAfterItsFirstStop(t *testing.T) {
	parent, repo := devRepo(t)
	putPlanIn(t, repo)
	postBashFrom(t, parent, "s1", "cat > ~/dev/app/.bushi/tasks/x.md <<'EOF'\nx\nEOF")
	userSays(t, parent, "ok")
	wantWaits(t, "edit after a reply no hook could match to the plan", editRefusal(t, parent, "Edit", filepath.Join(repo, "a.go")))
	userSays(t, parent, "ok")
	wantRuns(t, "edit after the next reply", editRefusal(t, parent, "Edit", filepath.Join(repo, "a.go")))
}

func TestAPlanWaitsOutsideOnceItsBranchIsCheckedOut(t *testing.T) {
	parent, repo := devRepo(t)
	mustGit(t, repo, "switch", "-q", "main")
	doc := filepath.Join(repo, ".bushi", "tasks", "x.md")
	putPlan(t, repo, doc)
	postBashFrom(t, parent, "s1", "cat > "+doc+" <<'EOF'\nx\nEOF")
	mustGit(t, repo, "switch", "-q", "feat/x")
	wantWaits(t, "edit", editRefusal(t, parent, "Edit", filepath.Join(repo, "a.go")))
}

func TestAWriterLaunchOutsideAnswersToEveryWorktreeItNames(t *testing.T) {
	parent, app := devRepo(t)
	mustGit(t, app, "switch", "-q", "main")
	wt := filepath.Join(parent, "app-wt")
	mustGit(t, app, "worktree", "add", "-q", wt, "feat/x")
	writePlanFrom(t, parent, wt, filepath.Join(wt, ".bushi", "tasks", "x.md"))
	for _, named := range []string{app + ". Worktree: " + wt, wt + ", not " + app, "~/dev/app-wt", "`app-wt/`"} {
		wantWaits(t, "launch naming "+named, writerLaunch(t, parent, named))
	}
	wantRuns(t, "launch naming only the main checkout", writerLaunch(t, parent, app))
}

func TestAReplyReleasesThePlanOfOneRepositoryAtATime(t *testing.T) {
	withBushiConfig(t)
	parent, first, _ := outsidePlan(t)
	second := repoOnBranch(t, "feat/x")
	writePlanFrom(t, parent, second, filepath.Join(second, ".bushi", "tasks", "x.md"))
	userSays(t, parent, "ok")
	wantRuns(t, "the latest plan", editRefusal(t, parent, "Edit", filepath.Join(second, "a.go")))
	wantWaits(t, "the other plan", editRefusal(t, parent, "Edit", filepath.Join(first, "a.go")))
	userSays(t, parent, "ok")
	wantRuns(t, "the other plan after its own reply", editRefusal(t, parent, "Edit", filepath.Join(first, "a.go")))
}

func TestABashCallInItsOwnRepositoryDoesNotTakeTheReplyFromThePlanThatStoppedLast(t *testing.T) {
	own, _ := gateRepo(t, "")
	parent, other, _ := outsidePlan(t)
	wantWaits(t, "other", editRefusal(t, parent, "Edit", filepath.Join(other, "a.go")))
	postBashFrom(t, own, "s1", "ls")
	userSays(t, own, "ok")
	wantRuns(t, "the plan that stopped last", editRefusal(t, parent, "Edit", filepath.Join(other, "a.go")))
	wantWaits(t, "its own repository's plan", editRefusal(t, own, "Edit", filepath.Join(own, "a.go")))
}

func TestAReplyLeavesAnotherSessionsPlanThisOneNeverSaw(t *testing.T) {
	for _, tc := range []struct {
		name string
		// before is what this session did in the repository.
		before func(t *testing.T, parent, repo string)
	}{
		{"after its own plan was approved", func(t *testing.T, parent, repo string) {
			writePlanFrom(t, parent, repo, filepath.Join(repo, ".bushi", "tasks", "x.md"))
			userSays(t, parent, "ok")
		}},
		{"after its own plan was never answered", func(t *testing.T, parent, repo string) {
			writePlanFrom(t, parent, repo, filepath.Join(repo, ".bushi", "tasks", "x.md"))
		}},
	} {
		for _, inside := range []bool{false, true} {
			t.Run(tc.name, func(t *testing.T) {
				withBushiConfig(t)
				parent, repo := t.TempDir(), repoOnBranch(t, "feat/x")
				cwd := parent
				if inside {
					cwd = repoOnBranch(t, "feat/mine")
				}
				tc.before(t, parent, repo)
				mustGit(t, repo, "switch", "-q", "-c", "feat/n", "main")
				doc := filepath.Join(repo, ".bushi", "tasks", "n.md")
				putPlan(t, repo, doc)
				src, err := os.ReadFile(doc)
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(doc, []byte(strings.NewReplacer("task: x", "task: n", "branch: feat/x", "branch: feat/n").Replace(string(src))), 0o644); err != nil {
					t.Fatal(err)
				}
				hookText(t, PostToolUse, map[string]any{"cwd": repo, "session_id": "s2", "tool_name": "Write", "tool_input": map[string]any{"file_path": doc}})
				userSays(t, cwd, "run the tests here please")
				userSays(t, cwd, "and what time is it?")
				wantWaits(t, "the other session's edit", editRefusalFor(t, repo, "s2", "Edit", filepath.Join(repo, "a.go")))
			})
		}
	}
}

func TestABashCallOutsideNeverTakesAnotherSessionsPlan(t *testing.T) {
	for _, stopped := range []bool{false, true} {
		for _, command := range []string{"ls", "python3 gen.py", "cd app && git status", "cat REPO/.bushi/tasks/x.md", "edit"} {
			t.Run(command, func(t *testing.T) {
				parent, repo := devRepo(t)
				other := repoOnBranch(t, "feat/x")
				if stopped {
					hookText(t, PostToolUse, map[string]any{"cwd": other, "session_id": "s3", "tool_name": "Write", "tool_input": map[string]any{"file_path": putPlanIn(t, other)}})
					wantWaits(t, "other", editRefusal(t, parent, "Edit", filepath.Join(other, "a.go")))
				}
				putPlanIn(t, repo)
				if command == "edit" {
					wantRuns(t, "notes", editRefusal(t, parent, "Edit", filepath.Join(repo, ".bushi", "notes.md")))
				} else {
					postBashFrom(t, parent, "s1", strings.ReplaceAll(command, "REPO", repo))
				}
				hookText(t, PostToolUseBash, map[string]any{"cwd": repo, "session_id": "s2", "tool_name": "Bash", "tool_input": map[string]any{"command": "python3 gen.py"}})
				userSays(t, parent, "thanks, what time is it?")
				wantWaits(t, "the other session's edit", editRefusalFor(t, repo, "s2", "Edit", filepath.Join(repo, "a.go")))
				if stopped {
					wantRuns(t, "the plan that stopped this session", editRefusal(t, parent, "Edit", filepath.Join(other, "a.go")))
				}
			})
		}
	}
}

// putPlanIn writes the plan of repo's feat/x to disk with no hook seeing it, and returns its document.
func putPlanIn(t *testing.T, repo string) string {
	t.Helper()
	doc := filepath.Join(repo, ".bushi", "tasks", "x.md")
	putPlan(t, repo, doc)
	return doc
}

func TestAReplyOutsideDoesNotApproveAnOlderPlanUntilItStopsTheSessionAgain(t *testing.T) {
	for _, stopped := range []bool{false, true} {
		withBushiConfig(t)
		parent, first, _ := outsidePlan(t)
		if stopped {
			wantWaits(t, "first", editRefusal(t, parent, "Edit", filepath.Join(first, "a.go")))
		}
		second := repoOnBranch(t, "feat/x")
		writePlanFrom(t, parent, second, filepath.Join(second, ".bushi", "tasks", "x.md"))
		userSays(t, parent, "ok")
		userSays(t, parent, "and what time is it?")
		wantRuns(t, "the latest plan", editRefusal(t, parent, "Edit", filepath.Join(second, "a.go")))
		wantWaits(t, "the older plan", editRefusal(t, parent, "Edit", filepath.Join(first, "a.go")))
		userSays(t, parent, "ok")
		wantRuns(t, "the older plan after its own reply", editRefusal(t, parent, "Edit", filepath.Join(first, "a.go")))
	}
}

func TestAWriterLaunchOutsideReadsAPathHoweverItIsMarked(t *testing.T) {
	parent, repo := devRepo(t)
	writePlanFrom(t, parent, repo, filepath.Join(repo, ".bushi", "tasks", "x.md"))
	for _, named := range []string{"repo:" + repo, "**" + repo + "**", "**~/dev/app**", "[app](" + repo + ")", repo + "/new.go:12", "\"" + repo + "\"."} {
		wantWaits(t, "launch naming "+named, writerLaunch(t, parent, named))
	}
}

func TestAWriterLaunchOutsideFollowsALinkIntoARepository(t *testing.T) {
	parent, repo := devRepo(t)
	writePlanFrom(t, parent, repo, putPlanIn(t, repo))
	if err := os.MkdirAll(filepath.Join(repo, "pkg"), 0o755); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(parent, "sub")
	if err := os.Symlink(filepath.Join(repo, "pkg"), link); err != nil {
		t.Fatal(err)
	}
	wantWaits(t, "launch", writerLaunch(t, parent, link))
}

// secondPlan writes the plan of a new branch feat/n in dir's repository and returns its document.
func secondPlan(t *testing.T, dir string) string {
	t.Helper()
	doc := filepath.Join(dir, ".bushi", "tasks", "n.md")
	putPlan(t, dir, doc)
	src, err := os.ReadFile(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(doc, []byte(strings.NewReplacer("task: x", "task: n", "branch: feat/x", "branch: feat/n").Replace(string(src))), 0o644); err != nil {
		t.Fatal(err)
	}
	return doc
}

func writesAs(t *testing.T, cwd, session, doc string) {
	t.Helper()
	hookText(t, PostToolUse, map[string]any{"cwd": cwd, "session_id": session, "tool_name": "Write", "tool_input": map[string]any{"file_path": doc}})
}

func TestAReplyOutsideReachesOnePlanOfARepositoryWithTwo(t *testing.T) {
	for _, words := range []string{"ok", "bushi skip plan", "bushi release"} {
		t.Run(words, func(t *testing.T) {
			withBushiConfig(t)
			parent, repo, _ := outsidePlan(t)
			wt := filepath.Join(t.TempDir(), "wt")
			mustGit(t, repo, "worktree", "add", "-q", "-b", "feat/n", wt, "main")
			writesAs(t, parent, "s1", secondPlan(t, wt))
			userSays(t, parent, words)
			wantRuns(t, "the latest plan", editRefusal(t, parent, "Edit", filepath.Join(wt, "a.go")))
			wantWaits(t, "the other plan", editRefusal(t, parent, "Edit", filepath.Join(repo, "a.go")))
		})
	}
}

func TestSkipWordsOutsideLeaveThePlanOfABranchCheckedOutLater(t *testing.T) {
	for _, words := range []string{"bushi skip plan", "bushi release"} {
		t.Run(words, func(t *testing.T) {
			withBushiConfig(t)
			parent, repo, _ := outsidePlan(t)
			mustGit(t, repo, "switch", "-q", "-c", "feat/n", "main")
			writesAs(t, repo, "s2", secondPlan(t, repo))
			userSays(t, parent, words)
			wantWaits(t, "the other session's edit", editRefusalFor(t, repo, "s2", "Edit", filepath.Join(repo, "a.go")))
			mustGit(t, repo, "switch", "-q", "feat/x")
			wantRuns(t, "the plan the words were for", editRefusal(t, parent, "Edit", filepath.Join(repo, "a.go")))
		})
	}
}

func TestAReplyInsideReleasesItsOwnPlanBeforeTheOneOfAnotherWorktree(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	writesAs(t, repo, "s2", putPlanIn(t, repo))
	wt := filepath.Join(t.TempDir(), "wt")
	mustGit(t, repo, "worktree", "add", "-q", "-b", "feat/n", wt, "main")
	writesAs(t, wt, "s2", secondPlan(t, wt))
	commit := func() string {
		return runPreToolUseBashAs(t, repo, "s1", "git -C "+wt+" commit --allow-empty -m 'feat: n'")
	}
	wantWaits(t, "the commit", commit())
	userSays(t, repo, "ok")
	wantRuns(t, "its own branch's plan", editRefusal(t, repo, "Edit", filepath.Join(repo, "a.go")))
	userSays(t, repo, "and what time is it?")
	wantWaits(t, "the commit after replies that reached its own plan", commit())
	userSays(t, repo, "ok")
	if got := commit(); strings.Contains(got, planWaitsText) {
		t.Errorf("the commit after its own reply: %q", got)
	}
}

func TestAWriterLaunchOutsideReadsPathsInProse(t *testing.T) {
	parent, _ := devRepo(t)
	spaced := filepath.Join(parent, "My App")
	if err := os.Rename(repoOnBranch(t, "feat/x"), spaced); err != nil {
		t.Fatal(err)
	}
	writePlanFrom(t, parent, spaced, putPlanIn(t, spaced))
	for _, named := range []string{
		"Don't touch other folders: work in `" + spaced + "`, the user's repository.",
		"Don't push. Work in \"" + spaced + "\"; it's on feat/x.",
		"“" + spaced + "”", "‘" + spaced + "’", "«" + spaced + "»", spaced + "…", spaced + "\\nThen stop", "_" + spaced + "_",
		spaced + " on feat/x", strings.ReplaceAll(spaced, " ", "\\ ") + " now", "~/dev/My App/pkg/new.go:12", "./My App/", "${HOME}/dev/My App.",
	} {
		wantWaits(t, "launch naming "+named, writerLaunch(t, parent, named))
	}
	wantRuns(t, "launch naming a folder that only starts alike", writerLaunch(t, parent, parent+"/app-new"))
}

func TestAWriterLaunchOutsideReadsPathsNotCreatedYet(t *testing.T) {
	parent, repo := devRepo(t)
	writePlanFrom(t, parent, repo, putPlanIn(t, repo))
	for _, named := range []string{repo + "/newpkg/x.go", repo + "/newpkg/", "app/newpkg/x.go", "~/dev/app/internal/foo/bar.go", repo + "/missing/../a.go"} {
		wantWaits(t, "launch naming "+named, writerLaunch(t, parent, named))
	}
	// The last folders of a path elsewhere are not folders of the session's directory.
	wantRuns(t, "launch naming another app", writerLaunch(t, parent, "/elsewhere/app/x.go and and/or"))
}

func TestAWriterLaunchOutsideReadsRelativeFoldersOfAnyName(t *testing.T) {
	for _, name := range []string{"Client Work", "bob's app", "_priv", "@acme", ".dot"} {
		parent, app := devRepo(t)
		repo := filepath.Join(parent, name)
		if err := os.Rename(app, repo); err != nil {
			t.Fatal(err)
		}
		writePlanFrom(t, parent, repo, putPlanIn(t, repo))
		for _, named := range []string{"`" + name + "/a.go`", "\"" + name + "/new/a.go\"", "the file " + name + "/a.go", "`" + name + "/`"} {
			wantWaits(t, "launch naming "+named, writerLaunch(t, parent, named))
		}
	}
}

func TestAPlanReleasedByWordsOutsideIsNotApprovedByTheNextMessage(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	writesAs(t, repo, "s2", putPlanIn(t, repo))
	parent := t.TempDir()
	wantWaits(t, "this session's edit", editRefusal(t, parent, "Edit", filepath.Join(repo, "a.go")))
	userSays(t, parent, "bushi release")
	userSays(t, parent, "thanks, what time is it?")
	wantWaits(t, "the other session's edit", editRefusalFor(t, repo, "s2", "Edit", filepath.Join(repo, "a.go")))
}
