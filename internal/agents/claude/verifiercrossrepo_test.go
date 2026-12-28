package claude

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// verifierLaunchedIn runs the launch guard for a bushi-verifier in session s1 and fails when it denies.
func verifierLaunchedIn(t *testing.T, cwd, prompt string) {
	t.Helper()
	if got := launchDecision(t, cwd, "bushi-verifier", prompt); got != "" {
		t.Fatalf("verifier launch denied: %q", got)
	}
}

func verifierStartedInSession(t *testing.T, cwd, id string) {
	t.Helper()
	subagentCall(t, SubagentStart, map[string]any{"cwd": cwd, "session_id": "s1", "agent_id": id, "agent_type": "bushi-verifier"})
}

// twoRepos returns repository a on feat/a and repository b on feat/b with three high-risk commits.
func twoRepos(t *testing.T) (a, b string) {
	t.Helper()
	a = repoOnBranch(t, "feat/a")
	b = repoOnBranch(t, "feat/b")
	threeHighRiskCommits(t, b)
	return a, b
}

func verdictsIn(t *testing.T, repo string) []verdict {
	t.Helper()
	file, ok := verifierFile(repo)
	if !ok {
		t.Fatalf("no verifier file for %s", repo)
	}
	return loadVerifier(file).Verdicts
}

func TestAVerifierLaunchedFromAnotherRepoNamingThisOneVerifiesIt(t *testing.T) {
	withBushiConfig(t)
	a, b := twoRepos(t)
	verifierLaunchedIn(t, a, "Verify the change in "+b+" from baseline main.")
	verifierStartedInSession(t, a, "agent_1")
	verifierStoppedIn(t, a, "agent_1", "S1: met\n\nVerified: "+shortHead(t, b)+"\nVerdict: pass")
	if got := runPreToolUseBash(t, b, "git push origin HEAD:main", ""); got != "" {
		t.Errorf("push from the repository the verifier passed: %q", got)
	}
}

func TestACommitMadeInTheOtherRepoWhileTheVerifierRanDoesNotCount(t *testing.T) {
	withBushiConfig(t)
	a, b := twoRepos(t)
	verifierLaunchedIn(t, a, "Verify the change in "+b+" from baseline main.")
	verifierStartedInSession(t, a, "agent_1")
	commitFile(t, b, "internal/auth/b.go", "x\n", "fix(auth): b\n\nRisk: item 2 (auth)")
	verifierStoppedIn(t, a, "agent_1", "Verified: "+shortHead(t, b)+"\nVerdict: pass")
	if got := runPreToolUseBash(t, b, "git push origin HEAD:main", ""); !strings.Contains(got, "4 high-risk work-unit commits") || !strings.Contains(got, "made while it ran") {
		t.Errorf("a Verified line naming a commit made during the run: %q", got)
	}
}

func TestAPassOnARepoThePromptDoesNotNameCreditsNothingAndSaysWhy(t *testing.T) {
	withBushiConfig(t)
	a, b := twoRepos(t)
	// A commit of its own keeps a's commits from matching b's, made the same second from the same content.
	commitFile(t, a, "README", "a\n", "docs: a")
	threeHighRiskCommits(t, a)
	verifierLaunchedIn(t, a, "Verify the change from baseline main.")
	verifierStartedInSession(t, a, "agent_1")
	verifierStoppedIn(t, a, "agent_1", "Verified: "+shortHead(t, b)+"\nVerdict: pass")
	if got := runPreToolUseBash(t, b, "git push origin HEAD:main", ""); !strings.Contains(got, "3 high-risk work-unit commits") {
		t.Errorf("push from a repository the prompt did not name: %q", got)
	}
	got := runPreToolUseBash(t, a, "git push origin HEAD:main", "")
	if !strings.Contains(got, "3 high-risk work-unit commits") || !strings.Contains(got, "another repository") || strings.Contains(got, "made while it ran") {
		t.Errorf("push from the session's repository after a pass naming another one's commit: %q", got)
	}
}

func TestABlockedVerdictOnAnotherRepoLandsInItsFileUnderItsBranch(t *testing.T) {
	withBushiConfig(t)
	a, b := twoRepos(t)
	verifierLaunchedIn(t, a, "Verify the change in "+b+" from baseline main.")
	verifierStartedInSession(t, a, "agent_1")
	verifierStoppedIn(t, a, "agent_1", "S1: unmet: go test failed\n\nVerified: "+shortHead(t, b)+"\nVerdict: blocked")
	vs := verdictsIn(t, b)
	if len(vs) != 1 || vs[0].Pass || vs[0].Branch != "feat/b" || len(vs[0].Blockers) != 1 {
		t.Errorf("verdicts in the verified repository: %+v", vs)
	}
	if vs := verdictsIn(t, a); len(vs) != 0 {
		t.Errorf("verdicts in the session's repository: %+v", vs)
	}
}

func TestASymlinkedPathToTheOtherRepoCreditsItOnce(t *testing.T) {
	withBushiConfig(t)
	a, b := twoRepos(t)
	link := filepath.Join(t.TempDir(), "b-link")
	if err := os.Symlink(b, link); err != nil {
		t.Fatal(err)
	}
	verifierLaunchedIn(t, a, "Verify "+b+" and "+filepath.Join(link, "go.mod")+".")
	verifierStartedInSession(t, a, "agent_1")
	verifierStoppedIn(t, a, "agent_1", "Verified: "+shortHead(t, b)+"\nVerdict: pass")
	if vs := verdictsIn(t, b); len(vs) != 1 || !vs[0].Pass {
		t.Errorf("verdicts in the verified repository: %+v", vs)
	}
	if got := runPreToolUseBash(t, b, "git push origin HEAD:main", ""); got != "" {
		t.Errorf("push from the repository the verifier passed: %q", got)
	}
}

func TestAVerifierNamingItsOwnRepoStillVerifiesItOnce(t *testing.T) {
	withBushiConfig(t)
	a := repoOnBranch(t, "feat/a")
	threeHighRiskCommits(t, a)
	verifierLaunchedIn(t, a, "Verify the change in "+a+" from baseline main.")
	verifierStartedInSession(t, a, "agent_1")
	verifierStoppedIn(t, a, "agent_1", "Verified: "+shortHead(t, a)+"\nVerdict: pass")
	if vs := verdictsIn(t, a); len(vs) != 1 || !vs[0].Pass || vs[0].Branch != "feat/a" {
		t.Errorf("verdicts in the session's repository: %+v", vs)
	}
	if got := runPreToolUseBash(t, a, "git push origin HEAD:main", ""); got != "" {
		t.Errorf("push from the verified repository: %q", got)
	}
}
