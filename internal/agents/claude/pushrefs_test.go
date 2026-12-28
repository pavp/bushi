package claude

import (
	"fmt"
	"strings"
	"testing"
	"time"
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
	for _, cmd := range []string{"git push origin feat/a:main", "git push -u origin feat/a:heads/main", "git push origin refs/heads/feat/a:refs/heads/main"} {
		if got := runPreToolUseBash(t, repo, cmd, ""); got != "" {
			t.Errorf("%s pushes only the verified feat/a from an unverified HEAD: %q", cmd, got)
		}
	}
	gitIn(t, repo, "switch", "-q", "feat/a")
	for _, cmd := range []string{"git push origin feat/b:main", "git push origin feat/b feat/a:main", "git push origin +feat/b:feat/b feat/a:main"} {
		if got := runPreToolUseBash(t, repo, cmd, ""); !strings.Contains(got, b) {
			t.Errorf("%s pushes the unverified feat/b from a verified HEAD: %q", cmd, got)
		}
	}
	if got := runPreToolUseBash(t, repo, "git push origin HEAD:main", ""); got != "" {
		t.Errorf("a push of the verified current branch: %q", got)
	}
	gitIn(t, repo, "tag", "v1", "feat/b")
	if got := runPreToolUseBash(t, repo, "git push origin v1:main", ""); !strings.Contains(got, b) {
		t.Errorf("a tag on the unverified commit is not checked on its commit: %q", got)
	}
}

func TestAPushWhoseRefsTheHookCannotNameIsDenied(t *testing.T) {
	withBushiConfig(t)
	repo, _, _ := twoBranches(t)
	gitIn(t, repo, "switch", "-q", "feat/a")
	for _, cmd := range []string{"git push origin feat/typo:main", "git push --all origin", "git push --branches", "git push origin 'refs/heads/*:refs/heads/*'", "git push origin :", "git push --tags origin HEAD:main", "git -c push.default=matching push origin", "GIT_CONFIG_COUNT=1 GIT_CONFIG_KEY_0=push.default GIT_CONFIG_VALUE_0=matching git push"} {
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

func TestAStackOfFiveBranchesIsCheckedInOneCommandNamingOnlyTheUnverifiedSlice(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "s1")
	names := []string{"s1", "s2", "s3", "s4", "s5"}
	for i, n := range names {
		if i > 0 {
			gitIn(t, repo, "switch", "-q", "-c", n)
		}
		commitFile(t, repo, "internal/auth/"+n+".go", "package auth\n", "feat(auth): "+n+"\n\nRisk: item 2 (auth)")
		verifierReported(t, repo, "agent_"+n, "S1: met\n\nVerdict: pass")
	}
	gitIn(t, repo, "switch", "-q", "s1")
	push := "git push origin " + strings.Join(names, " ") + ":main"
	if got := runPreToolUseBash(t, repo, push, ""); got != "" {
		t.Errorf("a verified stack of five pushed in one command: %q", got)
	}
	gitIn(t, repo, "switch", "-q", "s5")
	commitFile(t, repo, "internal/auth/late.go", "package auth\n", "feat(auth): late\n\nRisk: item 2 (auth)")
	late := shortHead(t, repo)
	gitIn(t, repo, "switch", "-q", "s1")
	got := runPreToolUseBash(t, repo, push, "")
	if !strings.Contains(got, "pushing s5: ") || !strings.Contains(got, late) || strings.Contains(got, "pushing s4") {
		t.Errorf("the stack with an unverified s5 is not denied on s5 alone: %q", got)
	}
}

func TestAPushOfMoreThanTwentySourcesOrPastTheTimeBudgetIsDenied(t *testing.T) {
	withBushiConfig(t)
	repo, _, _ := twoBranches(t)
	gitIn(t, repo, "switch", "-q", "feat/a")
	var many []string
	for i := 0; i < 21; i++ {
		name := fmt.Sprintf("x%d", i)
		gitIn(t, repo, "branch", name, "feat/a")
		many = append(many, name)
	}
	if got := runPreToolUseBash(t, repo, "git push origin "+strings.Join(many, " ")+":main", ""); !strings.Contains(got, "21 branches or tags") {
		t.Errorf("21 sources: %q", got)
	}
	defer func(b time.Duration) { pushBudget = b }(pushBudget)
	pushBudget = time.Nanosecond
	if got := runPreToolUseBash(t, repo, "git push origin feat/b:main", ""); !strings.Contains(got, "did not finish in time") {
		t.Errorf("a check past its budget is not denied: %q", got)
	}
}
