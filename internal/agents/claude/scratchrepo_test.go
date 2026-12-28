package claude

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// scratchPair is the session's repository and a repository of a probe beside it, without a remote, with a
// file staged in the probe.
func scratchPair(t *testing.T) (session, scratch string) {
	t.Helper()
	session, scratch = repoOnBranch(t, "feat/x"), repoOnBranch(t, "feat/probe")
	stage(t, scratch, "a.go", "package x\n")
	return session, scratch
}

func TestCommitHookSkipsAScratchRepositoryOutsideTheSession(t *testing.T) {
	session, scratch := scratchPair(t)
	resolved, err := filepath.EvalSymlinks(scratch)
	if err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{
		"git -C " + scratch + " commit -q -m 1",
		"git -C " + resolved + " commit -q -m 1",
		"cd " + scratch + " && git add -A && git commit -q -m init",
	} {
		if got := runPreToolUseBash(t, session, cmd, "bushi-verifier"); got != "" {
			t.Errorf("%s: denied in a scratch repository: %q", cmd, got)
		}
	}
	if file, ok := postCheckFile(scratch); ok {
		if _, err := os.Stat(file); err == nil {
			t.Errorf("the pre-check was recorded in the scratch repository: %s", file)
		}
	}
}

func TestCommitHookStillChecksRepositoriesThatAreNotScratch(t *testing.T) {
	cmd := func(dir string) string { return "git -C " + dir + " commit -q -m 1" }
	t.Run("with a remote", func(t *testing.T) {
		session, scratch := scratchPair(t)
		gitIn(t, scratch, "remote", "add", "origin", "https://example.invalid/x.git")
		if got := runPreToolUseBash(t, session, cmd(scratch), ""); !strings.Contains(got, "Conventional Commit") {
			t.Errorf("a temp repository with a remote: %q", got)
		}
	})
	t.Run("outside the temp roots", func(t *testing.T) {
		session, scratch := scratchPair(t)
		old := scratchRoots
		scratchRoots = []string{"/nonexistent-root"}
		t.Cleanup(func() { scratchRoots = old })
		if got := runPreToolUseBash(t, session, cmd(scratch), ""); !strings.Contains(got, "Conventional Commit") {
			t.Errorf("a repository outside the temp roots: %q", got)
		}
	})
	t.Run("the session's linked worktree", func(t *testing.T) {
		session, _ := scratchPair(t)
		wt := filepath.Join(t.TempDir(), "wt")
		gitIn(t, session, "worktree", "add", "-q", "-b", "feat/wt", wt)
		stage(t, wt, "b.go", "package x\n")
		if got := runPreToolUseBash(t, session, cmd(wt), ""); !strings.Contains(got, "Conventional Commit") {
			t.Errorf("a worktree of the session's repository: %q", got)
		}
	})
	t.Run("a session outside any repository", func(t *testing.T) {
		_, scratch := scratchPair(t)
		if got := runPreToolUseBash(t, t.TempDir(), cmd(scratch), ""); !strings.Contains(got, "Conventional Commit") {
			t.Errorf("a cwd outside any repository: %q", got)
		}
	})
	t.Run("the session's own repository", func(t *testing.T) {
		session, _ := scratchPair(t)
		stage(t, session, "c.go", "package x\n")
		if got := runPreToolUseBash(t, session, cmd(session), ""); !strings.Contains(got, "Conventional Commit") {
			t.Errorf("the session's repository: %q", got)
		}
	})
}

func TestPublishGuardStillCoversAScratchRepository(t *testing.T) {
	session, scratch := scratchPair(t)
	stage(t, scratch, "auth.go", "package x\n")
	gitIn(t, scratch, "commit", "-q", "-m", "feat: auth", "-m", "Risk: item 2 (auth)")
	if got := runPreToolUseBash(t, session, "git -C "+scratch+" push origin feat/probe:main", ""); !strings.Contains(got, "verifier") {
		t.Errorf("a push of unverified item 2 work from a scratch repository: %q", got)
	}
}

func TestCommitHookChecksACommitSentToTheSessionFromAScratchDirectory(t *testing.T) {
	session, scratch := scratchPair(t)
	stage(t, session, "c.go", "package x\n")
	for _, cmd := range []string{
		"cd " + scratch + " && GIT_DIR=" + session + "/.git GIT_WORK_TREE=" + session + " git commit -q -m bad",
		"cd " + scratch + " && git --git-dir=" + session + "/.git --work-tree=" + session + " commit -q -m bad",
		"bash -c 'cd " + scratch + " && GIT_DIR=" + session + "/.git GIT_WORK_TREE=" + session + " git commit -q -m bad'",
		"cd " + scratch + " && git --git-dir " + session + "/.git --work-tree " + session + " commit -q -m bad",
		"cd " + scratch + " && export GIT_DIR=" + session + "/.git GIT_WORK_TREE=" + session + "; git commit -q -m bad",
	} {
		if got := runPreToolUseBash(t, session, cmd, ""); !strings.Contains(got, "Conventional Commit") {
			t.Errorf("%s: %q", cmd, got)
		}
	}
}

func TestCommitHookSkipsSecretsAndConflictMarkersInAScratchRepository(t *testing.T) {
	session, scratch := scratchPair(t)
	stage(t, scratch, "k.go", "k = \""+"AKIA"+"IOSFODNN7ABCDEFG\"\n"+"<<<<<<"+"< HEAD\n")
	if got := runPreToolUseBash(t, session, "echo 'Risk: none' && git -C "+scratch+" commit -q -m 'feat: k'", ""); got != "" {
		t.Errorf("secrets and conflict markers in a scratch repository: %q", got)
	}
}

func TestStateAndForcePushGuardsStillCoverAScratchRepository(t *testing.T) {
	session, scratch := scratchPair(t)
	if got := runPreToolUseBash(t, session, "cd "+scratch+" && rm .git/bushi/plan-gate.json", ""); !strings.Contains(got, "Bushi's state") {
		t.Errorf("a state write in a scratch repository: %q", got)
	}
	if got := runPreToolUseBash(t, session, "git -C "+scratch+" push https://example.invalid/x.git HEAD:main --force", ""); !strings.Contains(got, "force-push") {
		t.Errorf("a force push of main from a scratch repository: %q", got)
	}
}

func TestCommitHookSkipsAScratchRepositoryInEveryCommandShape(t *testing.T) {
	session, scratch := scratchPair(t)
	resolved, err := filepath.EvalSymlinks(session)
	if err != nil {
		t.Fatal(err)
	}
	if got := runPreToolUseBash(t, session, "bash -c 'cd "+scratch+" && git commit -m x'", ""); got != "" {
		t.Errorf("a scratch commit inside bash -c: %q", got)
	}
	if got := runPreToolUseBash(t, resolved, "git -C "+scratch+" commit -q -m 1", ""); got != "" {
		t.Errorf("a session cwd given with symlinks resolved: %q", got)
	}
	got := runPreToolUseBash(t, session, "git -C "+scratch+" commit -q -m 1 && git -C "+session+" commit -q --allow-empty -m 2", "")
	if !strings.Contains(got, `subject "2"`) || strings.Contains(got, `subject "1"`) {
		t.Errorf("a scratch commit then a session commit: %q", got)
	}
}

func TestPostCheckStaysSilentAfterAScratchCommit(t *testing.T) {
	session, scratch := scratchPair(t)
	cmd := "git -C " + scratch + " commit -q -m 1"
	if got := runPreToolUseBash(t, session, cmd, ""); got != "" {
		t.Fatalf("pre-check denied: %q", got)
	}
	gitIn(t, scratch, "-c", "user.email=t@e", "-c", "user.name=t", "commit", "-q", "-m", "1")
	if got := runSizeHook(t, map[string]any{"cwd": session, "tool_input": map[string]any{"command": cmd}}); got != "" {
		t.Errorf("post-check after a scratch commit: %q", got)
	}
}
