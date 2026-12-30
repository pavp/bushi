package claude

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestGhPrMergeIsCheckedLikePublishing(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat(auth): add tokens\n\nRisk: item 2 (auth)")
	short := shortHead(t, repo)
	for _, cmd := range []string{"gh pr merge --merge", "gh pr merge feat/x --squash --delete-branch", "gh -R o/r pr merge -m", "cd internal && gh pr merge --rebase"} {
		if got := runPreToolUseBash(t, repo, cmd, ""); !strings.Contains(got, "1 high-risk work-unit commit") || !strings.Contains(got, short) {
			t.Errorf("%s with an unverified high-risk commit: %q", cmd, got)
		}
	}
	for _, cmd := range []string{"gh pr merge 206 --merge", "gh pr merge https://github.com/o/r/pull/206", "gh pr merge feat/missing"} {
		if got := runPreToolUseBash(t, repo, cmd, ""); !strings.Contains(got, "check out the pull request's branch") {
			t.Errorf("%s names a pull request the hook cannot resolve: %q", cmd, got)
		}
	}
	gitIn(t, repo, "switch", "-q", "main")
	if got := runPreToolUseBash(t, repo, "gh pr merge feat/x --merge", ""); !strings.Contains(got, short) {
		t.Errorf("merging another local branch is not checked on that branch: %q", got)
	}
	if got := runPreToolUseBash(t, repo, "gh pr merge --merge", ""); got != "" {
		t.Errorf("merging from main with nothing unverified: %q", got)
	}
	gitIn(t, repo, "switch", "-q", "feat/x")
	verifierReported(t, repo, "agent_1", "S1: met\n\nVerdict: pass")
	for _, cmd := range []string{"gh pr merge --merge", "gh pr view", "gh pr merge --help"} {
		if got := runPreToolUseBash(t, repo, cmd, ""); got != "" {
			t.Errorf("%s after a passing verdict: %q", cmd, got)
		}
	}
}

func TestForcePushingTheDefaultBranchIsDenied(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	for _, cmd := range []string{"git push -f origin feat/x:main", "git push --force origin refs/heads/main", "git push origin +feat/x:main", "git push --force-with-lease origin HEAD:main"} {
		if got := runPreToolUseBash(t, repo, cmd, ""); !strings.Contains(got, "force-pushes the default branch main") {
			t.Errorf("%s: %q", cmd, got)
		}
	}
	for _, cmd := range []string{"git push -f origin feat/x", "git push --force-with-lease", "git push origin feat/x:main"} {
		if got := runPreToolUseBash(t, repo, cmd, ""); got != "" {
			t.Errorf("%s: %q", cmd, got)
		}
	}
	gitIn(t, repo, "switch", "-q", "main")
	for _, cmd := range []string{"git push -f", "git push --force origin", "git push origin +main", "git push -f origin HEAD"} {
		if got := runPreToolUseBash(t, repo, cmd, ""); !strings.Contains(got, "force-pushes the default branch main") {
			t.Errorf("on main, %s: %q", cmd, got)
		}
	}
}

func TestDeletingTheDefaultBranchIsDenied(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	for _, cmd := range []string{"git push origin --delete main", "git push origin :main", "git push -d origin refs/heads/main"} {
		if got := runPreToolUseBash(t, repo, cmd, ""); !strings.Contains(got, "deletes the default branch main") {
			t.Errorf("%s deletes the default branch: %q", cmd, got)
		}
	}
	for _, cmd := range []string{"git push --mirror origin", "git push --prune origin"} {
		if got := runPreToolUseBash(t, repo, cmd, ""); !strings.Contains(got, "can delete or overwrite any remote branch") {
			t.Errorf("%s: %q", cmd, got)
		}
	}
}

func TestPublishGuardsSeeWrappedForms(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	for _, cmd := range []string{"git push origin main --force", "git push -fu origin main", "git push --force-with-lease=main:abc origin main", "command git push -f origin main", "bash -c 'git push -f origin main'", `env A=1 git push --force origin "HEAD:refs/heads/main"`} {
		if got := runPreToolUseBash(t, repo, cmd, ""); !strings.Contains(got, "force-pushes the default branch main") {
			t.Errorf("%s: %q", cmd, got)
		}
	}
	gitIn(t, repo, "switch", "-q", "main")
	if got := runPreToolUseBash(t, repo, "git push -f origin @", ""); !strings.Contains(got, "force-pushes the default branch main") {
		t.Errorf("on main, git push -f origin @: %q", got)
	}
	if err := os.MkdirAll(filepath.Join(repo, ".bushi", "tasks"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{"bash -c 'git clean -xfd'", "git clean -f -x", "git clean -fdx -e node_modules", "git clean -fdx -enode_modules"} {
		if got := runPreToolUseBash(t, repo, cmd, ""); !strings.Contains(got, "would delete .bushi/") {
			t.Errorf("%s: %q", cmd, got)
		}
	}
	for _, cmd := range []string{"git clean -fdx -e.bushi", "git clean -fdxe .bushi"} {
		if got := runPreToolUseBash(t, repo, cmd, ""); got != "" {
			t.Errorf("%s keeps .bushi/: %q", cmd, got)
		}
	}
}

func TestOrdinaryPublishCommandsStayAllowed(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	for _, cmd := range []string{"git push", "git push -u origin feat/x", "git push -f origin feat/x", "git clean -fd", "gh pr merge --squash -d", "gh pr merge --auto --merge", `gh pr merge -b "body text" -t subj`, "gh pr merge --help"} {
		if got := runPreToolUseBash(t, repo, cmd, ""); got != "" {
			t.Errorf("%s: %q", cmd, got)
		}
	}
}

func TestGitCleanOfIgnoredFilesIsDeniedWhileBushiHoldsTaskDocuments(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	for _, cmd := range []string{"git clean -fdx", "git clean -xf", "git clean -f -X", "git -C . clean -fdX"} {
		if got := runPreToolUseBash(t, repo, cmd, ""); got != "" {
			t.Errorf("%s without .bushi/: %q", cmd, got)
		}
	}
	if err := os.MkdirAll(filepath.Join(repo, ".bushi", "tasks"), 0o755); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{"git clean -fdx", "git clean -xf", "git clean -f -X", "git -C . clean -fdX"} {
		if got := runPreToolUseBash(t, repo, cmd, ""); !strings.Contains(got, "would delete .bushi/") {
			t.Errorf("%s with .bushi/: %q", cmd, got)
		}
	}
	for _, cmd := range []string{"git clean -fd", "git clean -ndx", "git clean --dry-run -x", "git clean -fdx -e .bushi", "git clean -fdx --exclude=.bushi/"} {
		if got := runPreToolUseBash(t, repo, cmd, ""); got != "" {
			t.Errorf("%s with .bushi/: %q", cmd, got)
		}
	}
}

func TestGhPrMergeWithANumberIsCheckedOnThePullRequestHead(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat(auth): add tokens\n\nRisk: item 2 (auth)")
	short := shortHead(t, repo)
	full, err := exec.Command("git", "-C", repo, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	saved := prHead
	t.Cleanup(func() { prHead = saved })
	var asked []string
	prHead = func(dir, target, repoFlag string) (string, error) {
		asked = append(asked, target+" "+repoFlag)
		return strings.TrimSpace(string(full)), nil
	}
	if got := runPreToolUseBash(t, repo, "gh pr merge 206 --merge -R o/r", ""); !strings.Contains(got, "1 high-risk work-unit commit") || !strings.Contains(got, short) {
		t.Errorf("a number resolving to an unverified head: %q", got)
	}
	if len(asked) != 1 || asked[0] != "206 o/r" {
		t.Errorf("asked gh for %q, want the number with its -R repository", asked)
	}
	verifierReported(t, repo, "agent_1", "S1: met\n\nVerdict: pass")
	if got := runPreToolUseBash(t, repo, "gh pr merge https://github.com/o/r/pull/206 --merge", ""); got != "" {
		t.Errorf("a pull request whose head was verified: %q", got)
	}
	for name, fake := range map[string]func(string, string, string) (string, error){
		"gh fails":         func(string, string, string) (string, error) { return "", errors.New("offline") },
		"head not fetched": func(string, string, string) (string, error) { return strings.Repeat("a", 40), nil },
	} {
		prHead = fake
		if got := runPreToolUseBash(t, repo, "gh pr merge 206 --merge", ""); !strings.Contains(got, "check out the pull request's branch") {
			t.Errorf("%s: %q", name, got)
		}
	}
}

func TestGhPrMergeLooksUpThePullRequestInTheRepositoryItNames(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat(auth): add tokens\n\nRisk: item 2 (auth)")
	head := headOf(t, repo)
	saved := prHead
	t.Cleanup(func() { prHead = saved })
	var asked []string
	prHead = func(dir, target, repoFlag string) (string, error) {
		asked = append(asked, target+" "+repoFlag)
		return head, nil
	}
	for cmd, want := range map[string]string{
		"gh pr merge 206 --merge":                                 "206 ",
		"gh pr merge 206 --repo o/r":                              "206 o/r",
		"gh pr merge 206 --repo=o/r":                              "206 o/r",
		"gh pr merge 206 -Ro/r":                                   "206 o/r",
		"gh pr merge 206 -R=o/r":                                  "206 o/r",
		"gh pr merge -sdR o/r 206":                                "206 o/r",
		"gh -R o/r pr merge 206 -m":                               "206 o/r",
		"gh --repo=o/r pr merge 206 -m":                           "206 o/r",
		"gh pr -R o/r merge 206 -m":                               "206 o/r",
		"gh pr --repo=o/r merge 206 -m":                           "206 o/r",
		"GH_REPO=o/r gh pr merge 206 -m":                          "206 o/r",
		"export GH_REPO=a/b; gh pr merge 206 -R o/r":              "206 o/r",
		"export GH_REPO=a/b; GH_REPO=o/r gh pr merge 206":         "206 o/r",
		"gh pr merge feat/x -R o/r":                               "feat/x o/r",
		"gh pr merge main -R o/r":                                 "main o/r",
		"GH_REPO=a/b gh pr merge 206 --repo=o/r":                  "206 o/r",
		`gh pr merge -sb "-R a/b" 206`:                            "206 ",
		`gh pr merge --body=text -t "-h" --help=false -R o/r 206`: "206 o/r",
	} {
		asked = nil
		if got := runPreToolUseBash(t, repo, cmd, ""); !strings.Contains(got, "1 high-risk work-unit commit") {
			t.Errorf("%s: %q does not refuse the unverified head", cmd, got)
		}
		if len(asked) != 1 || asked[0] != want {
			t.Errorf("%s asked gh for %q, want %q", cmd, asked, want)
		}
	}
	for _, cmd := range []string{"GH_REPO=o/r; gh pr merge 206", "export GH_REPO=o/r; gh pr merge 206", "export GH_REPO=o/r; unset GH_REPO; gh pr merge main", "GH_REPO=o/r bash -c 'gh pr merge 206'"} {
		asked = nil
		if got := runPreToolUseBash(t, repo, cmd, ""); !strings.Contains(got, "add -R o/r") || len(asked) != 0 {
			t.Errorf("%s may reach either repository: %q, asked %q", cmd, got, asked)
		}
	}
	for _, cmd := range []string{"gh pr -R o/r view 206", "gh pr merge 206 -R o/r --help", "gh pr merge -h"} {
		asked = nil
		if got := runPreToolUseBash(t, repo, cmd, ""); got != "" || len(asked) != 0 {
			t.Errorf("%s merges nothing: %q, asked %q", cmd, got, asked)
		}
	}
	prHead = func(string, string, string) (string, error) { return strings.Repeat("a", 40), nil }
	if got := runPreToolUseBash(t, repo, "gh pr merge 206 --repo=o/r", ""); !strings.Contains(got, "from a clone of o/r") {
		t.Errorf("a pull request of another repository: %q", got)
	}
	if got := runPreToolUseBash(t, repo, "gh pr merge 206", ""); strings.Contains(got, "from a clone of") {
		t.Errorf("a pull request of this repository: %q", got)
	}
}

// askPRHead is the lookup TestMain replaces, for the tests that put a gh of their own on PATH.
var askPRHead func(dir, target, repoFlag string) (string, error)

func TestAMergeWhoseLookupHangsIsRefusedInTime(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	saved, budget := prHead, hookBudget
	t.Cleanup(func() { prHead, hookBudget = saved, budget })
	prHead, hookBudget = askPRHead, 2*time.Second
	for name, script := range map[string]string{
		"gh hangs":                      "exec sleep 15",
		"a child holds gh's output":     "sleep 15",
		"gh ends and its child goes on": "sleep 15 & exit 0",
	} {
		bin := t.TempDir()
		if err := os.WriteFile(filepath.Join(bin, "gh"), []byte("#!/bin/sh\n"+script+"\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
		start := time.Now()
		got := runPreToolUseBash(t, repo, "gh pr merge 5 --merge && gh pr merge 6 --merge", "")
		if took := time.Since(start); took > 5*time.Second {
			t.Errorf("%s: a budget of %v took %v", name, hookBudget, took)
		}
		for _, n := range []string{"5", "6"} {
			if !strings.Contains(got, "gh pr merge "+n+" names a pull request this check could not look up in the time left: run it as its own command") {
				t.Errorf("%s: %q does not refuse %s", name, got, n)
			}
		}
	}
}

func TestAMergeLookupThatAnswersIsUsed(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat(auth): a\n\nRisk: item 2 (auth)")
	saved := prHead
	t.Cleanup(func() { prHead = saved })
	prHead = askPRHead
	bin := t.TempDir()
	script := "#!/bin/sh\n[ \"$*\" = 'pr view 5 --json headRefOid -q .headRefOid -R o/r' ] && echo " + headOf(t, repo) + "\n"
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	if got := runPreToolUseBash(t, repo, "gh pr merge 5 --merge -R o/r", ""); !strings.Contains(got, "1 high-risk work-unit commit") {
		t.Errorf("answer = %q", got)
	}
}

func TestADocumentCountsOnlyForWhatItsCommitDeclares(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	commitFile(t, repo, "docs/permissions.md", "a\n", "docs: permissions")
	if got := runPreToolUseBash(t, repo, "git push origin HEAD:main", ""); got != "" {
		t.Errorf("a guide named permissions.md: %q", got)
	}
	commitFile(t, repo, "docs/permissions.md", "b\n", "docs: permissions again\n\nRisk: item 2 (steps)")
	if got := runPreToolUseBash(t, repo, "git push origin HEAD:main", ""); !strings.Contains(got, "1 high-risk work-unit commit") || !strings.Contains(got, "permissions again (item 2)") {
		t.Errorf("a guide declared item 2: %q", got)
	}
}
