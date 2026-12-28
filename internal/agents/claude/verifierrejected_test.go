package claude

import (
	"strings"
	"testing"
)

// rejectHead records a blocked verdict on HEAD, over the range verified names when it is not empty.
func rejectHead(t *testing.T, repo, verified string) {
	t.Helper()
	verifierAgentCall(t, repo, "agent_1", false)
	subagentCall(t, SubagentStop, map[string]any{"cwd": repo, "session_id": "s1", "agent_id": "agent_1", "agent_type": "bushi-verifier", "last_assistant_message": "S1: unmet\n\n" + verified + "\nVerdict: blocked"})
}

func TestStopAsksForNoVerifierOnARejectedHeadUntilTheNextCommit(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	commitFile(t, repo, "internal/auth/a.go", "x\n", "feat: auth")
	rejectHead(t, repo, "")
	if got := stopReason(t, repo); got != "" {
		t.Errorf("asked again for the commit just rejected: %q", got)
	}
	if got := unverifiedProblem(repo, "HEAD"); !strings.Contains(got, "feat: auth") {
		t.Errorf("a merge of the rejected commit is not held: %q", got)
	}

	commitFile(t, repo, "a.go", "package x\n", "fix: what was rejected")
	if got := stopReason(t, repo); !strings.Contains(got, "feat: auth") {
		t.Errorf("the fix asks for no verifier: %q", got)
	}
}

func TestStopAsksForTheCommitsARejectionDidNotCover(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	commitFile(t, repo, "internal/auth/a.go", "x\n", "feat: auth")
	base := shortHead(t, repo)
	commitFile(t, repo, "db/migrations/1.sql", "x\n", "feat: table")
	rejectHead(t, repo, "Verified: "+base+".."+shortHead(t, repo))
	if got := stopReason(t, repo); !strings.Contains(got, "feat: auth") || strings.Contains(got, "feat: table") {
		t.Errorf("want only the commit below the rejected range: %q", got)
	}
}

func TestStopAsksOnceMoreAfterEachRejection(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	commitFile(t, repo, "internal/auth/a.go", "x\n", "feat: auth")
	if got := stopReason(t, repo); !strings.Contains(got, "feat: auth") {
		t.Fatalf("the first commit asks for no verifier: %q", got)
	}
	for _, fix := range []string{"fix: first try", "fix: second try"} {
		rejectHead(t, repo, "")
		if got := stopReason(t, repo); got != "" {
			t.Errorf("asked again for the commit just rejected: %q", got)
		}
		commitFile(t, repo, "a.go", "package x // "+fix+"\n", fix)
		if got := stopReason(t, repo); !strings.Contains(got, "feat: auth") {
			t.Errorf("%s asks for no verifier: %q", fix, got)
		}
		if got := stopReason(t, repo); got != "" {
			t.Errorf("%s asked twice: %q", fix, got)
		}
	}
}
