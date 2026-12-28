package claude

import (
	"path/filepath"
	"strings"
	"testing"
)

func commitHook(t *testing.T, cwd string) string {
	t.Helper()
	return runSizeHook(t, map[string]any{"session_id": "s1", "cwd": cwd, "tool_name": "Bash", "tool_input": map[string]any{"command": "git commit -m x"}})
}

func verifierNote(context string) string {
	for _, line := range strings.Split(context, "\n") {
		if strings.Contains(line, "bushi-verifier") {
			return line
		}
	}
	return ""
}

func TestACommitNamingItemOneOrTwoSaysTheVerifierIsDueAtTheSliceClose(t *testing.T) {
	for _, c := range []struct{ name, subject, item string }{
		{"internal/auth/token.go", "feat(auth): add tokens", "item 2"},
		{"a.go", "feat: drop the column\n\nRisk: item 1 (drops stored data)", "item 1"},
	} {
		withBushiConfig(t)
		repo := repoOnBranch(t, "feat/x")
		base := shortHead(t, repo)
		commitFile(t, repo, c.name, "package x\n", c.subject)
		head := shortHead(t, repo)
		got := verifierNote(commitHook(t, repo))
		if !strings.Contains(got, head+" names "+c.item) || !strings.Contains(got, "a bushi-verifier is due at this slice's close") ||
			!strings.Contains(got, "baseline "+base) || !strings.Contains(got, "HEAD "+head) {
			t.Errorf("%s: note = %q", c.name, got)
		}
		if !strings.Contains(got, "its launch prompt names no git command and no cleanup") {
			t.Errorf("%s: the note leaves out what the launch prompt must not name: %q", c.name, got)
		}
	}
}

func TestACommitNamingNoItemOneOrTwoSaysNothingAboutTheVerifier(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	commitFile(t, repo, "go.mod", "module x\n", "feat: add the module")
	if got := verifierNote(commitHook(t, repo)); got != "" {
		t.Errorf("an item 5 commit: note = %q", got)
	}
}

func TestAVerifierPromptMayListWorktrees(t *testing.T) {
	repo, _, _ := launchRepo(t, "")
	if got := launchDecision(t, repo, "bushi-verifier", "Verify T4 against 7fa1b32; find the worktree path with git worktree list."); got != "" {
		t.Errorf("git worktree list denied: %s", got)
	}
	if got := launchDecision(t, repo, "bushi-verifier", "Verify T4: run git worktree list, then git worktree add ../wt main."); !strings.Contains(got, "\"git worktree\"") {
		t.Errorf("git worktree add after a list allowed: %q", got)
	}
}

func TestAVerifiedCommitBelowAStartHeadIsCredited(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	commitFile(t, repo, "go.mod", "module x\n", "feat: add the module")
	commitFile(t, repo, "go.sum", "x\n", "feat: add the sums")
	verified := shortHead(t, repo)
	commitFile(t, repo, "package.json", "{}\n", "feat: add the package")
	verifierStartedIn(t, repo, "agent_1")
	verifierStoppedIn(t, repo, "agent_1", "Verified: "+verified+"\nVerdict: pass")
	got := runPreToolUseBash(t, repo, "git push origin HEAD:main", "")
	if !strings.Contains(got, "1 high-risk work-unit commit since") || !strings.Contains(got, "feat: add the package") || strings.Contains(got, "add the sums") || strings.Contains(got, "credited no commit") {
		t.Errorf("a Verified line naming an ancestor of the start HEAD: %q", got)
	}
}

func TestABranchMadeFromAnotherWorktreesBranchOwesNotItsCommits(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/a")
	commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat(auth): a")
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/b", wt, "feat/a")
	commitFile(t, wt, "b.go", "package x\n", "feat: b")
	if got := stopReason(t, wt); got != "" {
		t.Errorf("feat/b asked to verify feat/a's commit: %q", got)
	}
	if got := stopReason(t, repo); !strings.Contains(got, "feat(auth): a (item 2)") {
		t.Errorf("feat/a lost its own commit: %q", got)
	}
}

func TestABranchKeepsTheCommitsItInheritedOnceNoWorktreeHoldsThem(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/a")
	commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat(auth): a")
	gitIn(t, repo, "switch", "-q", "-c", "feat/b")
	gitIn(t, repo, "branch", "-q", "-D", "feat/a")
	commitFile(t, repo, "b.go", "package x\n", "feat: b")
	if got := stopReason(t, repo); !strings.Contains(got, "feat(auth): a (item 2)") {
		t.Errorf("an inherited commit no worktree holds went unowned: %q", got)
	}
}

func TestMergingAnotherWorktreesBranchStillOwesItsCommits(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/a")
	commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat(auth): a")
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/b", wt, "feat/a")
	commitFile(t, wt, "b.go", "package x\n", "feat: b")
	if got := runPreToolUseBash(t, wt, "gh pr merge feat/a", ""); !strings.Contains(got, "feat(auth): a (item 2)") {
		t.Errorf("merging feat/a from feat/b's worktree: %q", got)
	}
}

func TestABranchMadeFromAnotherWorktreesBranchAnswersOnlyForItsOwnPaths(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/a")
	commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat(auth): a\n\nRisk: item 2 (auth)")
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/b", wt, "feat/a")
	stop := func() hookOutput {
		return runStop(t, map[string]any{"session_id": "s1", "cwd": wt, "last_assistant_message": "Done.\n\nRisk: none"})
	}
	stop()
	commitFile(t, wt, "b.go", "package x\n", "feat: b\n\nRisk: none")
	if got := stop(); got.Decision != "" {
		t.Errorf("feat/b answers for feat/a's paths: %+v", got)
	}
}

func TestALowerBranchKeepsItsCommitsWithoutACreationEntry(t *testing.T) {
	t.Run("expired reflog", func(t *testing.T) {
		withBushiConfig(t)
		repo := repoOnBranch(t, "feat/a")
		commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat(auth): a1")
		gitIn(t, repo, "reflog", "expire", "--expire=now", "--all")
		commitFile(t, repo, "internal/auth/a2.go", "package auth\n", "feat(auth): a2")
		wt := filepath.Join(t.TempDir(), "wt")
		gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/b", wt, "feat/a")
		if got := unverifiedProblem(repo, "HEAD"); !strings.Contains(got, "feat(auth): a1") || !strings.Contains(got, "feat(auth): a2") {
			t.Errorf("feat/a lost its own commits: %q", got)
		}
	})
	for _, how := range [][]string{
		{"switch", "-q", "feat/a"},
		{"checkout", "-q", "-b", "feat/a", "origin/feat/a"},
		{"branch", "-q", "--track", "feat/a", "origin/feat/a"},
		{"checkout", "-q", "-b", "feat/a", "upstream/feat/a"},
	} {
		t.Run("created from a remote: git "+strings.Join(how, " "), func(t *testing.T) {
			withBushiConfig(t)
			up := repoOnBranch(t, "feat/a")
			commitFile(t, up, "internal/auth/a.go", "package auth\n", "feat(auth): a1")
			gitIn(t, up, "switch", "-q", "main")
			clone := filepath.Join(t.TempDir(), "clone")
			gitIn(t, up, "clone", "-q", up, clone)
			if strings.HasPrefix(how[len(how)-1], "upstream/") {
				gitIn(t, clone, "remote", "rename", "origin", "upstream")
			}
			gitIn(t, clone, how...)
			gitIn(t, clone, "switch", "-q", "feat/a")
			wt := filepath.Join(t.TempDir(), "wt")
			gitIn(t, clone, "worktree", "add", "-q", "-b", "feat/b", wt, "feat/a")
			if got := unverifiedProblem(clone, "HEAD"); !strings.Contains(got, "feat(auth): a1") {
				t.Errorf("feat/a lost its own commits once feat/b stacked on it: %q", got)
			}
		})
	}
}

func TestTheWorktreeListingExceptionCoversOnlyTheListCommand(t *testing.T) {
	repo, _, _ := launchRepo(t, "")
	for _, tt := range []struct {
		prompt  string
		allowed bool
	}{
		{"Verify X; run git worktree list --porcelain to find paths.", true},
		{"Verify X; run git -C /r worktree list.", true},
		{"Verify X; GIT WORKTREE LIST first.", true},
		{"Verify X; run git worktree list and then git worktree remove ../wt.", false},
		{"Verify X; git worktree list, git checkout main.", false},
		{"Verify X; use git worktree listing tools.", false},
		{"Verify X; run git worktree add ../wt main.", false},
	} {
		if got := launchDecision(t, repo, "bushi-verifier", tt.prompt); (got == "") != tt.allowed {
			t.Errorf("%q: allowed = %v, want %v: %s", tt.prompt, got == "", tt.allowed, got)
		}
	}
}

func TestACommitMadeAfterTheStartStaysUncreditedWhileOneBelowIsCredited(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat(auth): a")
	verified := shortHead(t, repo)
	commitFile(t, repo, "internal/auth/b.go", "package auth\n", "feat(auth): b")
	verifierStartedIn(t, repo, "agent_1")
	commitFile(t, repo, "internal/auth/c.go", "package auth\n", "feat(auth): c")
	verifierStoppedIn(t, repo, "agent_1", "Verified: "+shortHead(t, repo)+"\nVerdict: pass")
	if got := unverifiedProblem(repo, "HEAD"); !strings.Contains(got, "feat(auth): a (") {
		t.Errorf("a commit made after the start credited: %q", got)
	}
	verifierStartedIn(t, repo, "agent_2")
	verifierStoppedIn(t, repo, "agent_2", "Verified: "+verified+"\nVerdict: pass")
	if got := unverifiedProblem(repo, "HEAD"); strings.Contains(got, "feat(auth): a (") || !strings.Contains(got, "feat(auth): b (") {
		t.Errorf("an ancestor of the start HEAD: %q", got)
	}
}

func TestSiblingBranchesFromOneSourceStillOweItsCommits(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/a")
	commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat(auth): a")
	b := filepath.Join(t.TempDir(), "b")
	c := filepath.Join(t.TempDir(), "c")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/b", b, "feat/a")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/c", c, "feat/a")
	gitIn(t, repo, "switch", "-q", "main")
	commitFile(t, b, "b.go", "package x\n", "feat: b")
	commitFile(t, c, "c.go", "package x\n", "feat: c")
	for _, wt := range []string{b, c} {
		if got := runPreToolUseBash(t, wt, "git push origin HEAD:main", ""); !strings.Contains(got, "feat(auth): a (item 2)") {
			t.Errorf("pushing from %s published an unverified commit no worktree owns: %q", filepath.Base(wt), got)
		}
	}
}

func TestSiblingBranchesCreatedFromHeadStillOweTheSourceCommits(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/a")
	commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat(auth): a")
	b := filepath.Join(t.TempDir(), "b")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/b", b)
	gitIn(t, repo, "switch", "-q", "-c", "feat/c")
	commitFile(t, b, "b.go", "package x\n", "feat: b")
	commitFile(t, repo, "c.go", "package x\n", "feat: c")
	for _, wt := range []string{b, repo} {
		if got := stopReason(t, wt); !strings.Contains(got, "feat(auth): a (item 2)") {
			t.Errorf("Stop in %s: %q", filepath.Base(wt), got)
		}
		if got := runPreToolUseBash(t, wt, "git push origin HEAD:main", ""); !strings.Contains(got, "feat(auth): a (item 2)") {
			t.Errorf("push from %s: %q", filepath.Base(wt), got)
		}
	}
}

func TestABranchCreatedFromHeadBesideAnOpenBranchOwesNotItsCommits(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/a")
	commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat(auth): a")
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/b", wt)
	commitFile(t, wt, "b.go", "package x\n", "feat: b")
	if got := stopReason(t, wt); got != "" {
		t.Errorf("Stop in feat/b: %q", got)
	}
	if got := runPreToolUseBash(t, wt, "git push origin HEAD:main", ""); got != "" {
		t.Errorf("push from feat/b: %q", got)
	}
	if got := runPreToolUseBash(t, wt, "gh pr merge feat/a", ""); !strings.Contains(got, "feat(auth): a (item 2)") {
		t.Errorf("merging feat/a from feat/b: %q", got)
	}
	if got := stopReason(t, repo); !strings.Contains(got, "feat(auth): a (item 2)") {
		t.Errorf("Stop in feat/a: %q", got)
	}
}
