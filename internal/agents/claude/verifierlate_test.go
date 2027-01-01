package claude

import (
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/agents"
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
	if strings.Contains(got, "resume it naming") {
		t.Errorf("the notice tells to resume the verifier for new code: %q", got)
	}
	commitFile(t, repo, "c.go", "package x\n", "fix: c")
	if later := shortHead(t, repo); !strings.Contains(commitHook(t, repo), "Commit "+later+" landed after a bushi-verifier started on "+started) {
		t.Errorf("a second commit while the verifier runs gets no notice")
	}
}

func TestAnAmendOfTheStartHeadWhileAVerifierRunsSaysItsPassWillNotCreditIt(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	commitFile(t, repo, "internal/auth/a.go", "package x\n", "feat(auth): a")
	started := shortHead(t, repo)
	recordVerifierStart(repo, "v1")
	gitIn(t, repo, "commit", "-q", "--amend", "-m", "feat(auth): a, reworded")
	if got := commitHook(t, repo); !strings.Contains(got, "landed after a bushi-verifier started on "+started) {
		t.Errorf("an amend of the start head gets no notice: %q", got)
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
	ownWork(t, repo, "s1")
	dir, _ := configDir()
	stop, _ := verifierReason(repo, agents.Event{Cwd: repo, StateDir: dir, SessionID: "s1"}, false)
	for name, got := range map[string]string{"due notice": due, "Stop": stop} {
		for _, want := range []string{"commit before starting or resuming a bushi-verifier and name that commit in its prompt", "resume the same verifier to recheck its own blockers after a fix, to give it the output of a command it reported unverified, or after its pass to check only what changed since", "a fresh one for a different base branch or a new scope", "never a commit a rewrite left behind"} {
			if !strings.Contains(got, want) {
				t.Errorf("%s leaves out %q: %q", name, want, got)
			}
		}
	}
}
