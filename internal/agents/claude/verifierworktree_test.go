package claude

import (
	"path/filepath"
	"strings"
	"testing"
)

// mainAndWorktree leaves the main checkout on feat/a and a worktree on feat/b with three high-risk commits.
func mainAndWorktree(t *testing.T) (repo, wt string) {
	t.Helper()
	repo = repoOnBranch(t, "feat/a")
	wt = filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/b", wt, "main")
	threeHighRiskCommits(t, wt)
	return repo, wt
}

func verifierStartedIn(t *testing.T, cwd, id string) {
	t.Helper()
	subagentCall(t, SubagentStart, map[string]any{"cwd": cwd, "agent_id": id, "agent_type": "bushi-verifier"})
}

func verifierStoppedIn(t *testing.T, cwd, id, report string) {
	t.Helper()
	subagentCall(t, SubagentStop, map[string]any{"cwd": cwd, "session_id": "s1", "agent_id": id, "agent_type": "bushi-verifier", "last_assistant_message": report})
}

func TestAPassNamingTheWorktreeHeadVerifiesTheWorktree(t *testing.T) {
	withBushiConfig(t)
	repo, wt := mainAndWorktree(t)
	verifierStartedIn(t, repo, "agent_1")
	verifierStoppedIn(t, repo, "agent_1", "S1: met\n\nVerified: "+shortHead(t, wt)+"\nVerdict: pass")
	if got := runPreToolUseBash(t, wt, "git push origin HEAD:main", ""); got != "" {
		t.Errorf("push from the verified worktree: %q", got)
	}
}

func TestAVerifiedCommitMadeWhileTheVerifierRanDoesNotCount(t *testing.T) {
	withBushiConfig(t)
	repo, wt := mainAndWorktree(t)
	verifierStartedIn(t, repo, "agent_1")
	commitFile(t, wt, "internal/auth/b.go", "x\n", "fix(auth): b\n\nRisk: item 2 (auth)")
	verifierStoppedIn(t, repo, "agent_1", "Verified: "+shortHead(t, wt)+"\nVerdict: pass")
	if got := runPreToolUseBash(t, wt, "git push origin HEAD:main", ""); !strings.Contains(got, "4 high-risk work-unit commits") || !strings.Contains(got, "made while it ran") || strings.Contains(got, "different commits") {
		t.Errorf("a Verified line naming a commit made during the run: %q", got)
	}
}

func TestAPassWithoutAVerifiedLineAcrossWorktreesCreditsNothing(t *testing.T) {
	withBushiConfig(t)
	repo, wt := mainAndWorktree(t)
	verifierStartedIn(t, repo, "agent_1")
	verifierStoppedIn(t, repo, "agent_1", "S1: met\n\nVerdict: pass")
	got := runPreToolUseBash(t, wt, "git push origin HEAD:main", "")
	if !strings.Contains(got, "3 high-risk work-unit commits") || !strings.Contains(got, "credited no commit") || !strings.Contains(got, "Verified: <sha>") {
		t.Errorf("a pass naming no commit with worktrees at different commits: %q", got)
	}
	if got := runPreToolUseBash(t, repo, "git push origin HEAD:main", ""); got != "" {
		t.Errorf("the main checkout has no high-risk commits: %q", got)
	}
}

func TestStopInAWorktreeWaitsForAVerifierStartedOnItsHead(t *testing.T) {
	withBushiConfig(t)
	repo, wt := mainAndWorktree(t)
	verifierStartedIn(t, repo, "agent_1")
	background := map[string]any{"session_id": "s1", "cwd": wt, "last_assistant_message": "Risk: security [R2] (auth), delivery [R5] (go.mod)", "background_tasks": []any{map[string]any{"id": "agent_1"}}}
	if got := runStop(t, background); got.Decision != "" {
		t.Errorf("asked for a verifier while one runs on the worktree's HEAD: %+v", got)
	}
}
