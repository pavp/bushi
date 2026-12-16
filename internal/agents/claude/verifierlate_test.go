package claude

import (
	"strings"
	"testing"
)

func TestACommitLandingWhileAVerifierRunsSaysItsPassWillNotCreditIt(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	commitFile(t, repo, "internal/auth/a.go", "package x\n", "feat(auth): a")
	started := shortHead(t, repo)
	recordVerifierStart(repo, "v1")
	commitFile(t, repo, "b.go", "package x\n", "fix: b")
	late := shortHead(t, repo)
	got := commitHook(t, repo)
	for _, want := range []string{"Commit " + late + " landed after a bushi-verifier started on " + started, "its pass will not credit " + late, "commit before starting or resuming a bushi-verifier"} {
		if !strings.Contains(got, want) {
			t.Errorf("the commit hook leaves out %q: %q", want, got)
		}
	}
}

func TestACommitWithNoVerifierRunningSaysNothingAboutALateCommit(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	commitFile(t, repo, "internal/auth/a.go", "package x\n", "feat(auth): a")
	verifierRan(t, repo, "v1")
	commitFile(t, repo, "b.go", "package x\n", "fix: b")
	if got := commitHook(t, repo); strings.Contains(got, "landed after") {
		t.Errorf("a commit after the verifier stopped is called late: %q", got)
	}
}

func TestTheVerifierMessagesSayWhenToResumeAndWhenToStartFresh(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	commitFile(t, repo, "internal/auth/a.go", "package x\n", "feat(auth): a")
	due := verifierDueNow(repo)
	stop := verifierReason(repo, false)
	for name, got := range map[string]string{"due notice": due, "Stop": stop} {
		for _, want := range []string{"commit before starting or resuming a bushi-verifier and name that commit in its prompt", "resume the same verifier only to recheck its own blockers after a fix", "a fresh one for new commits after a pass, a new base or a new scope"} {
			if !strings.Contains(got, want) {
				t.Errorf("%s leaves out %q: %q", name, want, got)
			}
		}
	}
}
