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
		"git push -u origin feat/x":                 "notice publish-unverified",
		"git push":                                  "notice publish-unverified",
		"git push origin side feat/x":               "notice publish-unverified",
		"gh pr create --fill":                       "notice publish-unverified",
		"git push --all origin":                     "notice publish-unverified",
		"git push --tags":                           "notice publish-unverified",
		"git push origin 'refs/heads/*'":            "notice publish-unverified",
		"git tag v1 && git push origin v1":          "notice publish-unverified",
		"git push origin --delete feat/other":       "notice push-delete-branch",
		"git push origin --delete feat/old":         "",
		"gh pr merge":                               "refused merge-unverified",
		"git push origin feat/x:main":               "refused merge-unverified",
		"git push origin side feat/x:main":          "refused merge-unverified",
		"git push origin HEAD:refs/heads/main":      "refused merge-unverified",
		"git push origin --delete main":             "refused push-scope",
		"git push --mirror origin":                  "refused push-scope",
		"git push --force --all origin":             "refused push-scope",
		"git push origin '+refs/heads/*'":           "refused push-scope",
		"git push -f origin feat/old:main":          "refused push-scope",
		"git -c push.default=matching push --force": "refused push-scope",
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

func TestAnIndirectNameOfTheDefaultBranchKeepsItsProtection(t *testing.T) {
	repo := pushDeleteRepo(t)
	withDefaultLevels(t)
	dir := withBushiConfig(t)
	commitFile(t, repo, ".github/workflows/ci.yml", "on: push\n", "ci: job")
	gitIn(t, repo, "branch", "feat/main")
	check := func(cmd, want string) {
		t.Helper()
		out, got := pushRules(t, repo, dir, cmd)
		if want == "" && got != "" || !strings.Contains(got, want) || strings.HasPrefix(want, "notice") && refusedCall(out) {
			t.Errorf("%s: logged %q; want %q\n%s", cmd, got, want, out)
		}
	}
	for cmd, want := range map[string]string{
		"git push origin --delete heads/main":                                  "refused push-scope",
		"git push origin :heads/main":                                          "refused push-scope",
		"B=main; git push origin --delete $B":                                  "refused push-scope",
		"git push origin --delete \"$UNKNOWN\"":                                "refused push-scope",
		"B=main; git push --force origin $B":                                   "refused push-scope",
		"git push --force origin \"HEAD:$UNKNOWN\"":                            "refused push-scope",
		"git switch main && git push --force":                                  "refused push-scope",
		"git push origin feat/x:heads/main":                                    "refused merge-unverified",
		"B=main; git push origin HEAD:$B":                                      "refused merge-unverified",
		"B='HEAD:main'; git push origin ${B}":                                  "refused merge-unverified",
		"git push origin HEAD:$UNKNOWN":                                        "refused merge-unverified",
		"git push origin $(git branch --show-current):main":                    "refused merge-unverified",
		"git switch main && git merge feat/x && git push":                      "refused merge-unverified",
		"git checkout main && git merge feat/x && git push origin HEAD":        "refused merge-unverified",
		"git checkout -B main && git push":                                     "refused merge-unverified",
		"git push origin 'refs/heads/feat/*:refs/heads/*'":                     "refused merge-unverified",
		"git push origin feat/x && git push origin feat/x:main":                "refused merge-unverified",
		"git push origin $(git branch --show-current)":                         "notice publish-unverified",
		"git push origin \"HEAD:$(git branch --show-current)\"":                "notice publish-unverified",
		"B=feat/x; git push -u origin $B":                                      "notice publish-unverified",
		"git switch -c feat/y main && git switch feat/x && git push -u origin": "notice publish-unverified",
		"git checkout main -- a.txt && git push origin feat/x":                 "notice publish-unverified",
		"git push origin 'refs/heads/feat/*:refs/heads/feat/*'":                "notice publish-unverified",
	} {
		check(cmd, want)
	}
	for spec, want := range map[string]string{
		"+refs/heads/*:refs/heads/*":          "refused push-scope",
		"+refs/heads/main:refs/heads/main":    "refused push-scope",
		"HEAD:refs/heads/main":                "refused merge-unverified",
		"refs/heads/feat/x:refs/heads/main":   "refused merge-unverified",
		"refs/heads/feat/x:refs/heads/feat/x": "notice publish-unverified",
	} {
		gitIn(t, repo, "config", "remote.origin.push", spec)
		check("git push", want)
		check("git push origin", want)
	}
	gitIn(t, repo, "config", "--unset", "remote.origin.push")
	gitIn(t, repo, "config", "remote.fork.push", "refs/heads/feat/x:refs/heads/main")
	check("git push fork feat/x", "refused merge-unverified")
	check("git push fork", "refused merge-unverified")
	check("git push origin feat/x", "notice publish-unverified")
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

func TestAPushThatReachesTheDefaultBranchWithoutNamingItLands(t *testing.T) {
	repo := pushDeleteRepo(t)
	withDefaultLevels(t)
	dir := withBushiConfig(t)
	commitFile(t, repo, ".github/workflows/ci.yml", "on: push\n", "ci: job")
	gitIn(t, repo, "config", "push.default", "upstream")
	gitIn(t, repo, "config", "branch.feat/x.remote", "origin")
	gitIn(t, repo, "config", "branch.feat/x.merge", "refs/heads/main")
	gitIn(t, repo, "config", "remote.origin.fetch", "+refs/heads/*:refs/remotes/origin/*")
	for cmd, want := range map[string]string{
		"git push":               "refused merge-unverified",
		"git push origin feat/x": "refused merge-unverified",
		"git push --force":       "refused push-scope",
	} {
		if out, got := pushRules(t, repo, dir, cmd); !strings.Contains(got, want) {
			t.Errorf("%s: logged %q; want %q\n%s", cmd, got, want, out)
		}
	}
	gitIn(t, repo, "config", "--unset", "push.default")
	gitIn(t, repo, "switch", "-q", "main")
	commitFile(t, repo, ".github/workflows/cd.yml", "on: push\n", "ci: deploy")
	gitIn(t, repo, "switch", "-q", "feat/x")
	for _, cmd := range []string{"git push --all origin", "git push origin 'refs/heads/*'", "git push origin :"} {
		if out, got := pushRules(t, repo, dir, cmd); !strings.Contains(got, "refused merge-unverified") {
			t.Errorf("%s: logged %q; want the merge refusal\n%s", cmd, got, out)
		}
	}
}
