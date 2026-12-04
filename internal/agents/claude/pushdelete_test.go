package claude

import "testing"

func pushDeleteRepo(t *testing.T) string {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/old")
	commitFile(t, repo, "a.go", "package x\n", "feat: a\n\nRisk: none")
	gitIn(t, repo, "switch", "-q", "-c", "feat/other", "main")
	commitFile(t, repo, "b.go", "package x\n", "feat: b\n\nRisk: none")
	remote := t.TempDir()
	gitIn(t, remote, "init", "-q", "--bare", "-b", "main")
	gitIn(t, repo, "remote", "add", "origin", remote)
	gitIn(t, repo, "push", "-q", "origin", "main", "feat/old", "feat/other")
	gitIn(t, repo, "push", "-q", "origin", "feat/old:main")
	gitIn(t, repo, "fetch", "-q", "origin")
	gitIn(t, repo, "remote", "set-head", "origin", "main")
	gitIn(t, repo, "switch", "-q", "-c", "feat/x", "main")
	return repo
}

func assertPushes(t *testing.T, repo string, allow bool, cmds ...string) {
	t.Helper()
	for _, c := range cmds {
		got := runPreToolUseBash(t, repo, c, "")
		if allow && got != "" {
			t.Errorf("want allowed: %s -> %q", c, got)
		}
		if !allow && got == "" {
			t.Errorf("want denied: %s", c)
		}
	}
}

func TestDeletingABranchWithoutItsTrackingRefIsAllowedWhenMergedIntoOriginMain(t *testing.T) {
	repo := pushDeleteRepo(t)
	gitIn(t, repo, "update-ref", "-d", "refs/remotes/origin/feat/old")
	assertPushes(t, repo, true, "git push origin --delete feat/old")
}

func TestPushDeletesStayDeniedWhileLocalMainIsStale(t *testing.T) {
	repo := pushDeleteRepo(t)
	assertPushes(t, repo, false,
		"git push origin --delete feat/other", "git push origin :feat/other", "git push origin --delete feat/missing",
		"git push origin --delete main", "git push origin :main", "git push origin :refs/heads/main",
		"git push origin --delete feat/old feat/other",
		"git push -f origin main", "git push origin +main", "git push --force origin feat/x:main", "git push origin +HEAD:refs/heads/main",
		"git push origin --delete v1", "git push origin :refs/tags/v1",
		"git push --mirror origin", "git push --prune origin")
}

func TestATagNamedLikeTheDefaultBranchDoesNotMakeABranchMerged(t *testing.T) {
	repo := pushDeleteRepo(t)
	gitIn(t, repo, "tag", "main", "feat/other")
	assertPushes(t, repo, false, "git push origin --delete feat/other")
}

func TestALocalBranchNamedOriginMainDoesNotMakeABranchMerged(t *testing.T) {
	repo := pushDeleteRepo(t)
	gitIn(t, repo, "branch", "origin/main", "feat/other")
	assertPushes(t, repo, false, "git push origin --delete feat/other")
}

func TestOnlyOriginsDefaultBranchCountsAsMerged(t *testing.T) {
	repo := pushDeleteRepo(t)
	fork := t.TempDir()
	gitIn(t, fork, "init", "-q", "--bare", "-b", "main")
	gitIn(t, repo, "remote", "add", "fork", fork)
	gitIn(t, repo, "push", "-q", "fork", "feat/other:main", "feat/other", "feat/old")
	gitIn(t, repo, "fetch", "-q", "fork")
	assertPushes(t, repo, false, "git push fork --delete feat/other")
	assertPushes(t, repo, true, "git push fork --delete feat/old")
}

func TestWithoutOriginMainOnlyLocalMainCounts(t *testing.T) {
	repo := pushDeleteRepo(t)
	gitIn(t, repo, "remote", "set-head", "origin", "-d")
	gitIn(t, repo, "update-ref", "-d", "refs/remotes/origin/main")
	assertPushes(t, repo, false, "git push origin --delete feat/old", "git push origin --delete feat/other")
	gitIn(t, repo, "branch", "-f", "main", "feat/old")
	assertPushes(t, repo, true, "git push origin --delete feat/old")
	assertPushes(t, repo, false, "git push origin --delete feat/other")
}
