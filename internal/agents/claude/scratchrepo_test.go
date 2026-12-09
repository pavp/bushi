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
	if got := runPreToolUseBash(t, session, "git -C "+scratch+" push origin feat/probe", ""); !strings.Contains(got, "verifier") {
		t.Errorf("a push of unverified item 2 work from a scratch repository: %q", got)
	}
}
