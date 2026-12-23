package claude

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pavp/bushi/internal/taskdoc"
)

// originAnswers replaces the question to origin for the test and returns how often a hook asked it.
func originAnswers(t *testing.T, branch string, err error) *int {
	t.Helper()
	saved, calls := taskdoc.RemoteDefaultBranch, 0
	t.Cleanup(func() { taskdoc.RemoteDefaultBranch = saved })
	taskdoc.RemoteDefaultBranch = func(string, time.Duration) (string, error) { calls++; return branch, err }
	return &calls
}

// staleHeadRepo is a repository on feat/x whose item 2 commit origin's trunk holds, while origin/HEAD still names main.
func staleHeadRepo(t *testing.T) string {
	t.Helper()
	repo := repoOnBranch(t, "feat/x")
	commitFile(t, repo, "auth/a.go", "package auth\n", "feat(auth): a")
	gitIn(t, repo, "remote", "add", "origin", t.TempDir())
	gitIn(t, repo, "update-ref", "refs/remotes/origin/main", "main")
	gitIn(t, repo, "update-ref", "refs/remotes/origin/trunk", "HEAD")
	gitIn(t, repo, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	return repo
}

func TestAPushIsJudgedByTheDefaultBranchOriginNamesNow(t *testing.T) {
	withBushiConfig(t)
	withDefaultLevels(t)
	repo := staleHeadRepo(t)
	calls := originAnswers(t, "trunk", nil)
	for _, cmd := range []string{"git push origin feat/x", "gh pr create --fill", "gh pr merge", "git push origin feat/x:release && git push -f origin feat/x:main"} {
		*calls = 0
		if out := bashAs(t, repo, "s1", cmd); out != "" || *calls != 1 {
			t.Errorf("%s: %d questions, %s; want silence after one", cmd, *calls, out)
		}
	}
	commitFile(t, repo, "auth/b.go", "package auth\n", "feat(auth): b")
	for _, cmd := range []string{"git push --force origin feat/x:trunk", "git push origin --delete trunk feat/none", "git push --mirror origin"} {
		if out := bashAs(t, repo, "s1", cmd); !refusedCall(out) {
			t.Errorf("%s: %s; want a refusal under the real name", cmd, out)
		}
	}
	if out := bashAs(t, repo, "s1", "git push origin feat/x"); !strings.Contains(out, "feat(auth): b") || strings.Contains(out, "feat(auth): a") {
		t.Errorf("own commit: %s; want b alone", out)
	}
}

func TestAForcedOrDeletingPushAlwaysAsksOrigin(t *testing.T) {
	withBushiConfig(t)
	withDefaultLevels(t)
	repo := repoOnBranch(t, "trunk")
	gitIn(t, repo, "remote", "add", "origin", t.TempDir())
	gitIn(t, repo, "update-ref", "refs/remotes/origin/main", "main")
	gitIn(t, repo, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	gitIn(t, repo, "branch", "feat/y")
	pushes := []string{"git push --force origin trunk", "git push origin +trunk", "git push -f", "git push origin --delete trunk", "git push origin :trunk"}
	calls := originAnswers(t, "trunk", nil)
	for _, cmd := range pushes {
		*calls = 0
		if out := bashAs(t, repo, "s1", cmd); !refusedCall(out) || *calls != 1 {
			t.Errorf("%s: %d questions, %s; want a refusal under the real name", cmd, *calls, out)
		}
	}
	if out := bashAs(t, repo, "s1", "git push --force origin feat/y"); out != "" {
		t.Errorf("a forced push of a feature branch: %s", out)
	}
	*calls = 0
	if out := bashAs(t, repo, "s1", "git push origin feat/y"); out != "" || *calls != 0 {
		t.Errorf("a plain push: %d questions, %s", *calls, out)
	}
	originAnswers(t, "next", nil)
	for _, cmd := range []string{"git push -f origin feat/y:next", "git push origin +HEAD:refs/heads/next", "git push origin --delete next", "git push origin :next"} {
		if out := bashAs(t, repo, "s1", cmd); !refusedCall(out) || !strings.Contains(out, "git fetch origin") {
			t.Errorf("%s, a default branch not fetched yet: %s", cmd, out)
		}
	}
	gitIn(t, repo, "switch", "-q", "feat/y")
	commitFile(t, repo, "auth/y.go", "package auth\n", "feat(auth): y")
	if out := bashAs(t, repo, "s1", "git push origin feat/y:next"); !refusedCall(out) {
		t.Errorf("unverified work to a default branch not fetched yet: %s", out)
	}
	gitIn(t, repo, "reset", "-q", "--hard", "HEAD^")
	if out := bashAs(t, repo, "s1", "git push -f origin feat/y"); out != "" {
		t.Errorf("a feature branch beside a default not fetched yet: %s", out)
	}
	originAnswers(t, "", errors.New("no route"))
	if out := bashAs(t, repo, "s1", "git push --force origin trunk"); out != "" {
		t.Errorf("offline: %s", out)
	}
}

func TestAnUnansweredQuestionKeepsTheRefusalAndNamesTheCure(t *testing.T) {
	withBushiConfig(t)
	repo := staleHeadRepo(t)
	for _, c := range []struct {
		branch, cure string
		err          error
	}{{"", setHead, errors.New("no route")}, {"next", "git fetch origin && " + setHead, nil}} {
		originAnswers(t, c.branch, c.err)
		for _, cmd := range []string{"git push origin feat/x", "gh pr merge"} {
			// The hook's JSON escapes &.
			out := strings.ReplaceAll(bashAs(t, repo, "s1", cmd), "\\u0026", "&")
			if !refusedCall(out) || !strings.Contains(out, c.cure) {
				t.Errorf("%s, origin answers %q: %s", cmd, c.branch, out)
			}
		}
	}
	calls := originAnswers(t, "main", nil)
	if out := bashAs(t, repo, "s1", "git push origin feat/x"); !refusedCall(out) || strings.Contains(out, setHead) || *calls != 1 {
		t.Errorf("origin still on main: %d questions, %s", *calls, out)
	}
}

func TestACommitIsJudgedByTheDefaultBranchOriginNamesNow(t *testing.T) {
	withBushiConfig(t)
	repo := staleHeadRepo(t)
	gitIn(t, repo, "switch", "-q", "main")
	if err := os.WriteFile(filepath.Join(repo, "auth.go"), []byte("package x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "add", "auth.go")
	const cmd = "echo \"Risk: item 2 (auth)\" && git commit -m 'feat(auth): c'"
	originAnswers(t, "main", nil)
	if out := bashAs(t, repo, "s1", cmd); !strings.Contains(out, onDefaultBranch+" main") {
		t.Errorf("on the default branch: %s", out)
	}
	calls := originAnswers(t, "trunk", nil)
	if out := bashAs(t, repo, "s1", cmd); out != "" || *calls != 1 {
		t.Errorf("on a branch that is no longer the default: %d questions, %s", *calls, out)
	}
}

func TestStopIsJudgedByTheDefaultBranchOriginNamesNow(t *testing.T) {
	for _, c := range []struct {
		name, reply, branch string
		err                 error
		want                []string
	}{
		{"risk line, answered", "Done.\n\nRisk: none", "trunk", nil, nil},
		{"risk line, unanswered", "Done.\n\nRisk: none", "", errors.New("no route"), []string{"[R2]", setHead}},
		{"verifier, answered", "Done.\n\nRisk: security [R2] (auth)", "trunk", nil, nil},
		{"verifier, unanswered", "Done.\n\nRisk: security [R2] (auth)", "", errors.New("no route"), []string{"launch a bushi-verifier", setHead}},
	} {
		t.Run(c.name, func(t *testing.T) {
			withBushiConfig(t)
			repo := staleHeadRepo(t)
			gitIn(t, repo, "reset", "-q", "--hard", "main")
			runSessionStart(t, map[string]any{"session_id": "s1", "cwd": repo, "source": "startup"})
			gitIn(t, repo, "reset", "-q", "--hard", "origin/trunk")
			calls := originAnswers(t, c.branch, c.err)
			got := runStop(t, map[string]any{"session_id": "s1", "cwd": repo, "last_assistant_message": c.reply})
			if (got.Decision == "block") != (c.want != nil) || *calls != 1 {
				t.Errorf("%d questions, %+v", *calls, got)
			}
			for _, w := range c.want {
				if !strings.Contains(got.Reason, w) {
					t.Errorf("reason %q lacks %q", got.Reason, w)
				}
			}
		})
	}
}

func TestAReminderIsNotSpentOnAnAnswerUnderTheOldDefaultBranch(t *testing.T) {
	withBushiConfig(t)
	repo := staleHeadRepo(t)
	originAnswers(t, "trunk", nil)
	runSessionStart(t, map[string]any{"session_id": "s1", "cwd": repo, "source": "startup"})
	stop := func() hookOutput {
		return runStopAlone(t, map[string]any{"session_id": "s1", "cwd": repo, "last_assistant_message": "Done."})
	}
	ownWork(t, repo, "s1")
	if got := stop(); got.Decision != "" {
		t.Fatalf("work trunk already holds: %+v", got)
	}
	writeFile(t, repo, "internal/auth/b.go", "package auth\n")
	ownWork(t, repo, "s1")
	if got := stop(); got.Decision != "block" || !strings.Contains(got.Reason, "internal/auth/b.go") {
		t.Errorf("new work: %+v", got)
	}
	if got := stop(); got.Decision != "" {
		t.Errorf("a second time: %+v", got)
	}
}

func TestWaitingForOriginDoesNotSpendTheTimeToReadSecrets(t *testing.T) {
	withBushiConfig(t)
	withDefaultLevels(t)
	repo := staleHeadRepo(t)
	commitFile(t, repo, "auth/b.go", "package auth\n", "feat(auth): b")
	saved := taskdoc.RemoteDefaultBranch
	t.Cleanup(func() { taskdoc.RemoteDefaultBranch = saved })
	taskdoc.RemoteDefaultBranch = func(string, time.Duration) (string, error) {
		time.Sleep(secretBudget)
		return "", errors.New("no answer")
	}
	if out := bashAs(t, repo, "s1", "git push origin feat/x"); refusedCall(out) || !strings.Contains(out, "feat(auth): b") {
		t.Errorf("a plain push while origin is slow: %s; want a notice", out)
	}
}

func TestAPushTheHookHasNoTimeToCheckIsRefusedUnread(t *testing.T) {
	withBushiConfig(t)
	withDefaultLevels(t)
	repo := staleHeadRepo(t)
	calls := originAnswers(t, "main", nil)
	defer func(b time.Duration) { hookBudget = b }(hookBudget)
	hookBudget = recheckTime / 2
	if out := bashAs(t, repo, "s1", "git push origin feat/x"); !refusedCall(out) || !strings.Contains(out, "run each git push as its own command") || *calls != 0 {
		t.Errorf("%d questions, %s", *calls, out)
	}
}

func TestAPushIsReadForSecretsOnceWhenOriginIsAsked(t *testing.T) {
	withBushiConfig(t)
	withDefaultLevels(t)
	repo := staleHeadRepo(t)
	commitFile(t, repo, "auth/b.go", "package auth\n", "feat(auth): b")
	saved, budget := taskdoc.RemoteDefaultBranch, secretBudget
	t.Cleanup(func() { taskdoc.RemoteDefaultBranch, secretBudget = saved, budget })
	taskdoc.RemoteDefaultBranch = func(string, time.Duration) (string, error) {
		secretBudget = 0 // a second reading would find no time left
		return "main", nil
	}
	if out := bashAs(t, repo, "s1", "git push origin feat/x"); refusedCall(out) || !strings.Contains(out, "feat(auth): b") {
		t.Errorf("a plain push: %s; want a notice", out)
	}
	secretBudget = budget
	commitFile(t, repo, "creds.txt", secretValue+"\n", "feat: creds")
	if out := bashAs(t, repo, "s1", "git push origin feat/x"); !refusedCall(out) || !strings.Contains(out, "may hold secrets") {
		t.Errorf("a push with a secret: %s; want a refusal", out)
	}
}
