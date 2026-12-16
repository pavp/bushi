package claude

import (
	"strings"
	"testing"
)

// twoBranches leaves feat/a with a verified item-2 commit and feat/b, made from it, with an unverified one, on feat/b.
func twoBranches(t *testing.T) (repo, a, b string) {
	repo = repoOnBranch(t, "feat/a")
	commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat(auth): a\n\nRisk: item 2 (auth)")
	verifierReported(t, repo, "agent_1", "S1: met\n\nVerdict: pass")
	a = shortHead(t, repo)
	gitIn(t, repo, "switch", "-q", "-c", "feat/b")
	commitFile(t, repo, "internal/auth/b.go", "package auth\n", "feat(auth): b\n\nRisk: item 2 (auth)")
	return repo, a, shortHead(t, repo)
}

func TestAPushIsCheckedOnTheBranchesItPushesNotOnHead(t *testing.T) {
	withBushiConfig(t)
	repo, _, b := twoBranches(t)
	for _, cmd := range []string{"git push origin feat/a", "git push -u origin feat/a:feat/a", "git push origin refs/heads/feat/a:refs/heads/feat/a"} {
		if got := runPreToolUseBash(t, repo, cmd, ""); got != "" {
			t.Errorf("%s pushes only the verified feat/a from an unverified HEAD: %q", cmd, got)
		}
	}
	gitIn(t, repo, "switch", "-q", "feat/a")
	for _, cmd := range []string{"git push origin feat/b", "git push origin feat/a feat/b", "git push origin +feat/b:feat/b"} {
		if got := runPreToolUseBash(t, repo, cmd, ""); !strings.Contains(got, b) {
			t.Errorf("%s pushes the unverified feat/b from a verified HEAD: %q", cmd, got)
		}
	}
	if got := runPreToolUseBash(t, repo, "git push origin", ""); got != "" {
		t.Errorf("a default push of the verified current branch: %q", got)
	}
	gitIn(t, repo, "tag", "v1", "feat/b")
	if got := runPreToolUseBash(t, repo, "git push origin v1", ""); !strings.Contains(got, b) {
		t.Errorf("a tag on the unverified commit is not checked on its commit: %q", got)
	}
}

func TestAPushWhoseRefsTheHookCannotNameIsDenied(t *testing.T) {
	withBushiConfig(t)
	repo, _, _ := twoBranches(t)
	gitIn(t, repo, "switch", "-q", "feat/a")
	for _, cmd := range []string{"git push origin feat/typo", "git push --all origin", "git push --branches", "git push origin 'refs/heads/*:refs/heads/*'", "git push origin :", "git push --tags origin", "git push origin feat/a feat/b v1 main", "git -c push.default=matching push origin", "GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=push.default GIT_CONFIG_VALUE_0=matching git push"} {
		if got := runPreToolUseBash(t, repo, cmd, ""); !strings.Contains(got, "push named branches") {
			t.Errorf("%s: %q", cmd, got)
		}
	}
	gitIn(t, repo, "config", "push.default", "matching")
	if got := runPreToolUseBash(t, repo, "git push origin", ""); !strings.Contains(got, "push named branches") {
		t.Errorf("a default push with push.default=matching: %q", got)
	}
	gitIn(t, repo, "config", "--unset", "push.default")
	gitIn(t, repo, "config", "remote.fork.push", "refs/heads/feat/b:refs/heads/feat/b")
	gitIn(t, repo, "config", "remote.pushDefault", "fork")
	if got := runPreToolUseBash(t, repo, "git push", ""); !strings.Contains(got, "push named branches") {
		t.Errorf("a default push to a remote with push refspecs set: %q", got)
	}
}
