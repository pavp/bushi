package claude

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestPreToolUseBashDeniesPublishingWhileHighRiskCommitsAreUnverified(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	commitFile(t, repo, "a.go", "package x\n", "feat: plain\n\nRisk: none")
	for _, cmd := range []string{"git push -u origin feat/x", "gh pr create --fill"} {
		if got := runPreToolUseBash(t, repo, cmd, ""); got != "" {
			t.Errorf("%s with no high-risk commit: %q", cmd, got)
		}
	}
	commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat(auth): add tokens\n\nRisk: item 2 (auth)")
	short := shortHead(t, repo)
	sub := filepath.Join(repo, "internal")
	for _, cmd := range []string{
		"git push",
		"git -C " + repo + " push origin HEAD",
		"cd " + sub + " && git push",
		"gh pr create --title x --body y",
		"git status && gh pr create --fill",
		"gh -R o/r pr create --fill",
		"gh --repo=o/r pr create",
		"env git push",
		"env -u HOME GH_TOKEN=x gh pr create --fill",
		"env -C " + sub + " git push",
		"command git push",
		"bash -c 'git push origin HEAD'",
		"/bin/sh -lc \"cd " + sub + " && git push\"",
		"zsh -ec 'gh pr create --fill'",
	} {
		got := runPreToolUseBash(t, repo, cmd, "")
		for _, want := range []string{"1 high-risk work-unit commit", short + " feat(auth): add tokens (item 2)", "bushi-verifier", "rebase"} {
			if !strings.Contains(got, want) {
				t.Errorf("%s: reason lacks %q: %q", cmd, want, got)
			}
		}
	}
	for _, cmd := range []string{"git status", "gh pr view", "git log --grep push", "echo git push", "command -v git", "bash script.sh push", "env"} {
		if got := runPreToolUseBash(t, repo, cmd, ""); got != "" {
			t.Errorf("%s denied: %q", cmd, got)
		}
	}
	verifierRan(t, repo, "toolu_1")
	if got := runPreToolUseBash(t, repo, "git push", ""); got != "" {
		t.Errorf("push after a verifier ran: %q", got)
	}
}
