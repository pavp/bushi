package claude

import (
	"os"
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
		"git push origin HEAD:main",
		"git -C " + repo + " push origin HEAD:main",
		"cd " + sub + " && git push origin HEAD:main",
		"gh pr merge --subject x --body y",
		"git status && gh pr merge",
		"gh -R o/r pr merge",
		"gh --repo=o/r pr merge",
		"env git push origin HEAD:main",
		"env -u HOME GH_TOKEN=x gh pr merge",
		"env -C " + sub + " git push origin HEAD:main",
		"command git push origin HEAD:main",
		"bash -c 'git push origin HEAD:main'",
		"/bin/sh -lc \"cd " + sub + " && git push origin HEAD:main\"",
		"zsh -ec 'gh pr merge'",
		"gh pr merge --subject x --body --help",
		"gh pr merge --subject -h --body y",
		"gh pr merge -b -h",
		"gh pr merge --body \"--help\"",
	} {
		got := runPreToolUseBash(t, repo, cmd, "")
		for _, want := range []string{"1 high-risk work-unit commit", short + " feat(auth): add tokens (item 2)", "bushi-verifier", "rebase"} {
			if !strings.Contains(got, want) {
				t.Errorf("%s: reason lacks %q: %q", cmd, want, got)
			}
		}
	}
	for _, cmd := range []string{"git push", "git push -u origin feat/x", "gh pr create --fill", "git status", "gh pr view", "git log --grep push", "echo git push", "command -v git", "bash script.sh push", "env", "gh pr create --help", "gh pr create -h", "gh -R o/r pr create --help", "bash -c 'gh pr create --help'"} {
		if got := runPreToolUseBash(t, repo, cmd, ""); got != "" {
			t.Errorf("%s denied: %q", cmd, got)
		}
	}
	verifierRan(t, repo, "toolu_1")
	if got := runPreToolUseBash(t, repo, "git push origin HEAD:main", ""); got != "" {
		t.Errorf("push after a verifier ran: %q", got)
	}
}

// gitCalls counts the git processes one pre-tool-use-bash call on command starts.
func gitCalls(t *testing.T, repo, command string) (int, string) {
	t.Helper()
	trace := filepath.Join(t.TempDir(), "trace")
	t.Setenv("GIT_TRACE", trace)
	reason := runPreToolUseBash(t, repo, command, "")
	os.Unsetenv("GIT_TRACE")
	data, err := os.ReadFile(trace)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Count(string(data), "trace: built-in: git"), reason
}

// Verdicts whose heads sit off the branch (rebased, other branches) still cost one rev-list each.
func TestThePublishCheckDoesNotGrowWithStoredVerdictsBelowTheBranch(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	for i := range 10 {
		commitFile(t, repo, "docs.md", strings.Repeat("x\n", i+1), "docs: line")
	}
	if _, err := gitOutput(repo, "branch", "-f", "main", "HEAD"); err != nil {
		t.Fatal(err)
	}
	list, err := gitOutput(repo, "rev-list", "main")
	if err != nil {
		t.Fatal(err)
	}
	onMain := strings.Fields(list)
	commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat(auth): add tokens\n\nRisk: item 2 (auth)")
	file, _ := verifierFile(repo)
	stored := func(n int) {
		st := verifierState{Verdicts: []verdict{{Base: onMain[1], Head: onMain[0], Pass: true, Branch: "feat/old"}}}
		for i := range n - 1 {
			st.Verdicts = append(st.Verdicts, verdict{Head: onMain[i%len(onMain)], Pass: i%3 != 0, Branch: "feat/old"})
		}
		saveVerifier(file, st)
	}
	stored(1)
	few, _ := gitCalls(t, repo, "git push origin HEAD:main")
	stored(verdictsKept)
	many, reason := gitCalls(t, repo, "git push origin HEAD:main")
	if many > few+5 {
		t.Errorf("git processes: %d with one stored verdict, %d with %d", few, many, verdictsKept)
	}
	if !strings.Contains(reason, "1 high-risk work-unit commit") {
		t.Errorf("reason with %d stored verdicts: %q", verdictsKept, reason)
	}
}

func TestAnUppercaseBlockedHeadStillBlocksPublishing(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat(auth): add tokens\n\nRisk: item 2 (auth)")
	head, err := gitOutput(repo, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	file, _ := verifierFile(repo)
	saveVerifier(file, verifierState{Verdicts: []verdict{{Head: strings.ToUpper(head), Branch: "feat/x"}}})
	for _, cmd := range []string{"git push origin HEAD:main", "gh pr merge --merge"} {
		if got := runPreToolUseBash(t, repo, cmd, ""); !strings.Contains(got, "bushi-verifier blocker found at "+shortHead(t, repo)) {
			t.Errorf("%s with an uppercase blocked head: %q", cmd, got)
		}
	}
}
