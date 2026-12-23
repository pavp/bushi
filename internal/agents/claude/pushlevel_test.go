package claude

import (
	"os"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/hooklog"
)

// pushRules returns what the hook answers to cmd and the rules it logged for it, "notice" or "refused" before each.
func pushRules(t *testing.T, repo, dir, cmd string) (string, string) {
	t.Helper()
	_ = os.Remove(hooklog.DenialsPath(dir))
	out := hookText(t, PreToolUseBash, map[string]any{"cwd": repo, "session_id": "s1", "tool_name": "Bash", "tool_input": map[string]any{"command": cmd}})
	var got []string
	for _, d := range ledger(t, dir) {
		level := "refused "
		if d.Notice {
			level = "notice "
		}
		got = append(got, level+d.Rule)
	}
	return out, strings.Join(got, ", ")
}

func TestPushesAreRefusedOnlyWhereTheyLandOrCannotBeUndone(t *testing.T) {
	repo := pushDeleteRepo(t)
	withDefaultLevels(t)
	dir := withBushiConfig(t)
	commitFile(t, repo, ".github/workflows/ci.yml", "on: push\n", "ci: job")
	gitIn(t, repo, "branch", "side")
	for cmd, want := range map[string]string{
		"git push -u origin feat/x":            "notice publish-unverified",
		"git push":                             "notice publish-unverified",
		"git push origin side feat/x":          "notice publish-unverified",
		"gh pr create --fill":                  "notice publish-unverified",
		"git push --tags":                      "notice publish-unverified",
		"git tag v1 && git push origin v1":     "notice publish-unverified",
		"git push origin --delete feat/other":  "notice push-delete-branch",
		"git push origin --delete feat/old":    "",
		"gh pr merge":                          "refused merge-unverified",
		"git push origin feat/x:main":          "refused merge-unverified",
		"git push origin side feat/x:main":     "refused merge-unverified",
		"git push origin HEAD:refs/heads/main": "refused merge-unverified",
		"git push origin --delete main":        "refused push-scope",
	} {
		out, got := pushRules(t, repo, dir, cmd)
		if got != want {
			t.Errorf("%s: logged %q; want %q\n%s", cmd, got, want, out)
		}
		if refusedCall(out) != strings.HasPrefix(want, "refused") {
			t.Errorf("%s: output = %s; want %q", cmd, out, want)
		}
	}
}

func TestAPushFromTheDefaultBranchLands(t *testing.T) {
	repo := pushDeleteRepo(t)
	withDefaultLevels(t)
	dir := withBushiConfig(t)
	gitIn(t, repo, "switch", "-q", "main")
	commitFile(t, repo, ".github/workflows/ci.yml", "on: push\n", "ci: job")
	for _, cmd := range []string{"git push", "git push origin main", "git push origin HEAD"} {
		if out, got := pushRules(t, repo, dir, cmd); got != "refused merge-unverified" {
			t.Errorf("%s: logged %q; want the merge refusal\n%s", cmd, got, out)
		}
	}
}

func TestEachRuleHasItsShippedLevel(t *testing.T) {
	withDefaultLevels(t)
	for _, r := range []rule{
		ruleCommitConflictMarkers, ruleCommitSliceBudget, ruleCommitSubject, ruleCommitDefaultBranch, ruleCommitDefaultBranchRisk,
		ruleCommitTestsUnstaged, ruleCommitTestWeakened, ruleLaunchPrompt, ruleLaunchStaleDocument, ruleLaunchContradiction,
		ruleLaunchSurfaces, ruleTaskDocument, rulePublishUnverified, rulePushDeleteBranch,
	} {
		if _, notices := byLevel(t.TempDir(), []problem{{r, "x"}}); len(notices) != 1 {
			t.Errorf("%s does not give a notice by default", r)
		}
	}
}

func TestADeletedBranchIsNamedWithItsLastCommit(t *testing.T) {
	repo := pushDeleteRepo(t)
	withDefaultLevels(t)
	dir := withBushiConfig(t)
	sha, err := gitOutput(repo, "rev-parse", "feat/other")
	if err != nil {
		t.Fatal(err)
	}
	if out, _ := pushRules(t, repo, dir, "git push origin --delete feat/other"); !strings.Contains(out, sha) {
		t.Errorf("output = %s; want the commit %s that restores the branch", out, sha)
	}
}

func TestAPushIsRelaxedOnlyWhenItPlainlyGoesToAnotherBranch(t *testing.T) {
	repo := pushDeleteRepo(t)
	withDefaultLevels(t)
	dir := withBushiConfig(t)
	commitFile(t, repo, ".github/workflows/ci.yml", "on: push\n", "ci: job")
	refused := func(cmds ...string) {
		t.Helper()
		for _, cmd := range cmds {
			if out, _ := pushRules(t, repo, dir, cmd); !refusedCall(out) {
				t.Errorf("%s: output = %s; want a refusal", cmd, out)
			}
		}
	}
	for _, cmd := range []string{
		"git push -u origin HEAD", "git push origin HEAD:feat/y", "git push --force-with-lease origin feat/x",
		"git push -u origin \"$(git branch --show-current)\"",
		"git fetch origin && git rebase origin/main && git push --force-with-lease",
		"echo \"Risk: none\" && git commit --allow-empty -m 'fix(config): switch branch' && git push && gh pr create --fill",
		"git switch main && git pull && git switch feat/x && git push origin feat/x",
		"git checkout main -- a.txt && git push origin feat/x",
		"git switch -c feat/new && git push -u origin feat/new",
	} {
		if out, got := pushRules(t, repo, dir, cmd); refusedCall(out) || !strings.Contains(got, "notice publish-unverified") {
			t.Errorf("%s: logged %q; want a notice\n%s", cmd, got, out)
		}
	}
	refused("git push origin --delete heads/main", "git push origin :heads/main", "B=main; git push origin --delete $B",
		"git push --mirror origin", "git push --all origin", "git push origin 'refs/heads/*'", "git push origin :",
		"git push -f origin feat/old:main", "git -c push.default=matching push --force",
		"git push origin feat/x:heads/main", "git push origin feat/x && git push origin feat/x:main",
		"B=main; git push --force origin $B", "B=main; git push origin HEAD:$B", "git push origin HEAD:{main,x}",
		"git push origin $(git branch --show-current):main", "git push origin `git branch --show-current`:main",
		"OUT=$(git push origin $(git branch --show-current):main 2>&1); echo \"$OUT\"",
		"git push -o 'v=^1$' origin feat/x:main", "git push --repo=fork", "git push --repo fork",
		"git switch main && git merge feat/x && git push", "git checkout main && git merge feat/x && git push origin HEAD",
		"git checkout main -- && git merge feat/x && git push origin HEAD", "git checkout -Bmain && git push origin HEAD",
		"git switch --force-create=main && git push", "git symbolic-ref HEAD refs/heads/main && git push",
		"git rebase origin/main main && git push", "if true; then git checkout main; fi; git push",
		"eval 'git checkout main' && git push", "gh pr checkout 1 && git push",
		"git config push.default upstream && git push", "git branch -u origin/main && git push",
		"git config remote.origin.push HEAD:refs/heads/main && git push origin feat/x")
	for _, c := range [][2]string{{"push.default", "upstream"}, {"push.default", "matching"}, {"remote.origin.push", "HEAD:refs/heads/main"},
		{"remote.fork.push", "refs/heads/feat/x:refs/heads/main"}, {"remote.fork.mirror", "true"}} {
		gitIn(t, repo, "config", c[0], c[1])
		refused("git push", "git push origin feat/x", "git push fork feat/x")
		gitIn(t, repo, "config", "--unset", c[0])
	}
	gitIn(t, repo, "switch", "-q", "--detach")
	refused("git push")
}

func TestCleanupAndTagsNeverTouchTheDefaultBranch(t *testing.T) {
	repo := pushDeleteRepo(t)
	withDefaultLevels(t)
	dir := withBushiConfig(t)
	check := func(cmd, want string) {
		t.Helper()
		if out, got := pushRules(t, repo, dir, cmd); refusedCall(out) != (want == "refused") || !strings.Contains(got, want) {
			t.Errorf("%s: logged %q; want %q\n%s", cmd, got, want, out)
		}
	}
	check("git switch main && git push --force origin \"$(git branch --show-current)\"", "refused")
	check("git switch main && git merge feat/x && git push origin \"$(git branch --show-current)\"", "refused")
	gitIn(t, repo, "switch", "-q", "main")
	wt := t.TempDir() + "/wt"
	gitIn(t, repo, "worktree", "add", "-q", wt, "feat/x")
	check("git -C "+wt+" push --force-with-lease origin \"$(git branch --show-current)\"", "refused")
	check("cd "+wt+" && git push --force-with-lease origin \"$(git branch --show-current)\"", "")
	for _, del := range []string{"--delete", "-d"} {
		check("git push origin "+del+" \"$(git branch --show-current)\"", "refused")
		check("git pull && git push origin "+del+" \"$(git branch --show-current)\"", "refused")
	}
	check("git push --tags --force", "refused")
	for _, cmd := range []string{"git push --tags", "git push origin --tags", "git tag v9 && git push --tags"} {
		check(cmd, "notice publish-unverified")
	}
	for _, cmd := range []string{
		"git branch -D feat/other && git push origin --delete feat/other",
		"git push origin --delete feat/other && git branch -D feat/other && git remote prune origin",
		"git switch main && git pull && git branch -D feat/other && git push origin --delete feat/other",
		"git worktree remove ../w && git push origin --delete feat/other",
	} {
		check(cmd, "notice push-delete-branch")
	}
	for _, cmd := range []string{"git branch -m feat/other main && git push", "git remote set-url origin x && git push", "git stash branch main && git push"} {
		if plainPush(cmd, shellCommands(cmd, repo), repo, []string{"origin", "feat/other"}) {
			t.Errorf("%s: the push counts as plain", cmd)
		}
	}
}

func TestAPushWithNothingUnverifiedStaysSilentAfterASwitchToMain(t *testing.T) {
	repo := pushDeleteRepo(t)
	withDefaultLevels(t)
	dir := withBushiConfig(t)
	commitFile(t, repo, "c.txt", "c\n", "feat: c\n\nRisk: none")
	if out, got := pushRules(t, repo, dir, "git switch main && git pull && git switch feat/x && git push --force-with-lease"); out != "" || got != "" {
		t.Errorf("logged %q; want silence\n%s", got, out)
	}
}
