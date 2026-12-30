package claude

import (
	"path/filepath"
	"strings"
	"testing"
)

// repoWithAnUnverifiedHead is a repository whose feat/x holds an unverified high-risk commit, which every pull
// request number resolves to; asked holds each lookup as its number and repository.
func repoWithAnUnverifiedHead(t *testing.T) (repo string, asked *[]string) {
	t.Helper()
	withBushiConfig(t)
	repo = repoOnBranch(t, "feat/x")
	commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat(auth): add tokens\n\nRisk: item 2 (auth)")
	head := headOf(t, repo)
	saved := prHead
	t.Cleanup(func() { prHead = saved })
	asked = &[]string{}
	prHead = func(_, target, repoFlag string) (string, error) {
		*asked = append(*asked, target+" "+repoFlag)
		return head, nil
	}
	return repo, asked
}

func TestAPublishBehindTimeoutIsChecked(t *testing.T) {
	repo, _ := repoWithAnUnverifiedHead(t)
	for _, cmd := range []string{
		"timeout 60 gh pr merge 206",
		"gtimeout 60 gh pr merge 206",
		"/usr/bin/timeout 1.5m gh pr merge 206",
		"timeout -k 5 60 gh pr merge 206",
		"timeout -k5 -s KILL 60 gh pr merge 206",
		"timeout -vs KILL 60 gh pr merge 206",
		"timeout --signal KILL --kill-after 5 60 gh pr merge 206",
		"timeout --sig KILL --kill 5 60 gh pr merge 206",
		"timeout --signal=KILL --foreground -- 60 gh pr merge 206",
		"timeout 60 env GH_TOKEN=x gh pr merge 206",
		"GH_TOKEN=x timeout 60 gh pr merge 206",
		"timeout 60 bash -c 'gh pr merge 206'",
		"timeout 60 git push origin HEAD:main",
	} {
		if got := runPreToolUseBash(t, repo, cmd, ""); !strings.Contains(got, "1 high-risk work-unit commit") {
			t.Errorf("%s is not refused: %q", cmd, got)
		}
	}
	for _, cmd := range []string{"timeout 60 git push -u origin feat/x", "timeout 60 gh pr view 206", "timeout 60 go test ./...", "timeout", "timeout 60", "timeout -k", "timeout --help"} {
		if got := runPreToolUseBash(t, repo, cmd, ""); got != "" {
			t.Errorf("%s publishes nothing on the default branch: %q", cmd, got)
		}
	}
}

func TestACommandBehindTimeoutIsReadLikeAnyOther(t *testing.T) {
	repo, _ := repoWithAnUnverifiedHead(t)
	for cmd, want := range map[string]string{
		"timeout 60 git commit --allow-empty -m 'feat: b'": "the commit has no risk declaration",
		"timeout 5 rm .git/bushi/verifier.json":            "this command was not run",
		"{ rm .git/bushi/verifier.json; }":                 "this command was not run",
	} {
		if got := runPreToolUseBash(t, repo, cmd, ""); !strings.Contains(got, want) {
			t.Errorf("%s: %q lacks %q", cmd, got, want)
		}
	}
	for _, cmd := range []string{"echo 'Risk: none' && timeout 60 git commit --allow-empty -m 'feat: b'", "timeout 5 echo 'Risk: none' && git commit --allow-empty -m 'feat: b'"} {
		if got := runPreToolUseBash(t, repo, cmd, ""); got != "" {
			t.Errorf("%s: %q", cmd, got)
		}
	}
}

func TestAPublishInAGroupIsChecked(t *testing.T) {
	repo, asked := repoWithAnUnverifiedHead(t)
	for _, cmd := range []string{
		"{ gh pr merge 206; }",
		"{ timeout 60 gh pr merge 206; }",
		"{ env GH_TOKEN=x gh pr merge 206; }",
		"{ GH_TOKEN=x gh pr merge 206; }",
		"if ! timeout 60 gh pr merge 206; then echo failed; fi",
		"time env gh pr merge 206",
		"{ bash -c 'gh pr merge 206'; }",
		"{ cd " + filepath.Join(repo, "internal") + "; git push origin HEAD:main; }",
	} {
		if got := runPreToolUseBash(t, repo, cmd, ""); !strings.Contains(got, "1 high-risk work-unit commit") {
			t.Errorf("%s is not refused: %q", cmd, got)
		}
	}
	*asked = nil
	runPreToolUseBash(t, repo, "{ GH_REPO=o/r gh pr merge 206; }", "")
	if len(*asked) != 1 || (*asked)[0] != "206 o/r" {
		t.Errorf("asked gh for %q, want the pull request of o/r", *asked)
	}
}

func TestACdThatMayNotMoveTheShellLeavesTheChecksWhereTheyWere(t *testing.T) {
	repo, _ := repoWithAnUnverifiedHead(t)
	other := repoOnBranch(t, "feat/y")
	for _, cmd := range []string{
		"if false; then cd " + other + "; fi; git push origin HEAD:main",
		"if true; then :; else cd " + other + "; fi; git push origin HEAD:main",
		"if true; then :; elif cd " + other + "; then :; fi; git push origin HEAD:main",
		"while false; do cd " + other + "; done; git push origin HEAD:main",
		"{ cd " + other + " && ls; } | tee log; git push origin HEAD:main",
		"{ cd " + other + " && ls; } & git push origin HEAD:main",
		"true || { cd " + other + "; }; git push origin HEAD:main",
		"setup() { cd " + other + "; }\ngit push origin HEAD:main",
		"if ! cd " + other + "; then git push origin HEAD:main; fi",
		"while cd " + other + "; do break; done; git push origin HEAD:main",
		"timeout 5 cd " + other + "; git push origin HEAD:main",
		"A=1 nohup cd " + other + "; git push origin HEAD:main",
	} {
		if got := runPreToolUseBash(t, repo, cmd, ""); !strings.Contains(got, "1 high-risk work-unit commit") {
			t.Errorf("%s is not refused: %q", cmd, got)
		}
	}
	for _, cmd := range []string{"cd " + repo + "; git push origin HEAD:main", "command -p cd " + repo + " && git push origin HEAD:main"} {
		if got := runPreToolUseBash(t, other, cmd, ""); !strings.Contains(got, "1 high-risk work-unit commit") {
			t.Errorf("%s is not followed: %q", cmd, got)
		}
	}
}

func TestAMergeInARepositoryKnownOnlyWhenItRunsIsRefused(t *testing.T) {
	repo, asked := repoWithAnUnverifiedHead(t)
	for _, cmd := range []string{
		"gh pr -R $(cat repo) merge 206",
		"gh -R $(cat repo) pr merge 206",
		"gh pr -R `cat repo` merge 206",
		"gh pr merge 206 -R $(cat repo)",
		"gh pr -R \"$(cat repo)\" merge 206",
		"gh pr merge 206 --repo=$REPO",
		"GH_REPO=$REPO gh pr merge 206",
		"export GH_REPO=$REPO; gh pr merge 206",
		"timeout 60 gh pr -R $(cat repo) merge 206",
	} {
		*asked = nil
		if got := runPreToolUseBash(t, repo, cmd, ""); !strings.Contains(got, "write the repository itself, as in -R owner/name") {
			t.Errorf("%s: %q does not ask for the repository", cmd, got)
		}
		if len(*asked) != 0 {
			t.Errorf("%s asked gh for %q", cmd, *asked)
		}
	}
	for _, cmd := range []string{"gh pr -R $(cat repo) view 206", "gh pr -R $(cat repo) merge 206 --help", "echo $(cat repo) merge 206"} {
		if got := runPreToolUseBash(t, repo, cmd, ""); got != "" {
			t.Errorf("%s merges nothing: %q", cmd, got)
		}
	}
}
