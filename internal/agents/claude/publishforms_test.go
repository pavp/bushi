package claude

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestACommandThatBringsWorkToTheDefaultBranchAndPushesItIsHeld(t *testing.T) {
	repo := pushDeleteRepo(t)
	withDefaultLevels(t)
	dir := withBushiConfig(t)
	commitFile(t, repo, ".github/workflows/ci.yml", "on: push\n", "ci: job")
	gitIn(t, repo, "branch", "clean", "main")
	gitIn(t, repo, "switch", "-q", "-c", "other", "main")
	for cmd, held := range map[string]bool{
		"git switch main && git merge feat/x && git push origin main":                          true,
		"git checkout main && git merge --no-ff -m 'chore: x' feat/x && git push":              true,
		"git switch main && git reset --hard feat/x && git push origin main":                   true,
		"git switch main && git rebase feat/x && git push":                                     true,
		"git switch feat/x && git push origin HEAD:main":                                       true,
		"git switch main && git merge clean && git push origin main":                           false,
		"git merge feat/x && git push origin other":                                            false,
		"git switch -C main feat/x && git push origin main":                                    true,
		"git switch main && git merge clean && git switch feat/x && git push origin HEAD:main": true,
		"git switch -c mid feat/x && git switch main && git merge mid && git push":             true,
		"git rebase feat/x main && git push":                                                   true,
		"git switch feat/x && git switch main && git merge - && git push":                      true,
		"git switch feat/x && git push":                                                        false,
		"git checkout feat/x && git push -u origin HEAD":                                       false,
		"git switch -c feat/new feat/x && git push -u origin HEAD":                             false,
		"git checkout feat/x && git rebase main && git push --force-with-lease":                false,
		"git checkout feat/x -- README.md && git push origin main":                             false,
		"git switch feat/x && git push origin main":                                            false,
		"git switch feat/x && make test && git switch main && git push origin main":            false,
		"git merge feat/x && git push origin main":                                             false,
		"git switch main && git merge feat/x && git reset --hard origin/main && git push":      false,
	} {
		if out, got := pushRules(t, repo, dir, cmd); strings.Contains(got, "refused merge-unverified") != held || held && !strings.Contains(out, "ci: job") {
			t.Errorf("%s: logged %q; want held %v\n%s", cmd, got, held, out)
		}
	}
}

func TestAPushThroughEnvIsReadWhereItRuns(t *testing.T) {
	repo := pushDeleteRepo(t)
	withDefaultLevels(t)
	dir := withBushiConfig(t)
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", wt, "main")
	commitFile(t, wt, ".github/workflows/ci.yml", "on: push\n", "ci: job")
	rel, err := filepath.Rel(realPath(repo), realPath(wt))
	if err != nil {
		t.Fatal(err)
	}
	for _, env := range []string{"env -C " + wt, "env -C" + wt, "env --chdir=" + wt, "env --chdir " + wt, "env -iC " + wt, "env -u X -C " + rel, "/usr/bin/env -C " + wt + " A=1", "command env -C " + wt, "env -P/opt/Cellar/bin -C " + wt} {
		for _, push := range []string{" git push", " git push origin main", " git push -u origin main"} {
			if out, got := pushRules(t, repo, dir, env+push); !strings.Contains(got, "refused merge-unverified") {
				t.Errorf("%s: logged %q\n%s", env+push, got, out)
			}
		}
	}
}
