package claude

import (
	"strings"
	"testing"
)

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

func TestAPushMayDeleteAnyBranchButTheDefault(t *testing.T) {
	repo := pushDeleteRepo(t)
	assertPushes(t, repo, true,
		"git push origin --delete feat/other", "git push -d origin feat/other", "git push origin :feat/other", "git push origin :refs/heads/feat/other",
		"git push origin --delete feat/old feat/other", "git push origin --delete feat/missing", "git push origin --delete feat/main",
		"git push origin --delete v1", "git push origin :refs/tags/v1",
		"git push origin HEAD :feat/other", "git push origin --delete 'fix/#12'", "git push origin :feat/a,b", "git push origin --delete fix/ñandú dep/a=b x%y", "git branch -D feat/other && git push origin --delete feat/other")
	assertPushes(t, repo, false,
		"git push origin --delete main", "git push -d origin main", "git push origin :main", "git push origin +:main", "git push origin :refs/heads/main",
		"git push origin --delete heads/main", "git push origin :heads/main", "git push origin --delete Main",
		"git push origin --delete feat/other main", "git push -f origin main", "git push origin +main", "git push --force origin feat/x:main",
		"git push origin +HEAD:refs/heads/main", "git push --mirror origin", "git push --prune origin")
}

func TestADeletedBranchWhoseNameCannotBeReadIsRefused(t *testing.T) {
	repo := pushDeleteRepo(t)
	withDefaultLevels(t)
	for _, cmd := range []string{
		"B=main; git push origin --delete $B", "B=main; git push origin :$B", "git push origin --delete \"$(git branch --show-current)\"",
		"for b in main feat/other; do git push origin --delete \"$b\"; done", "git push origin --delete {main,feat/other}", "HOME=main; git push origin --delete ~", "git push origin --delete ma^x",
		"R='origin main'; git push $R --delete feat/other", "R='origin main'; git push --delete $R", "R='origin :main'; git push $R :feat/other",
		"git push {origin,main} --delete feat/other", "git push \"$@\" --delete feat/other", "git push origin --delete feat/other --$X", "git push -o $X origin :feat/other",
		"git push origin --delete `git branch --show-current`",
	} {
		if out := bashAs(t, repo, "s1", cmd); !refusedCall(out) || !strings.Contains(out, "write out") {
			t.Errorf("%s: %s; want a refusal that asks for the name", cmd, out)
		}
	}
}
