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
