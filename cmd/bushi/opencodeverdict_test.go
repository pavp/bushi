package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestAVerdictOnOpenCodeDecidesWhatIsPublished(t *testing.T) {
	repo, dir := hookRepo(t, map[string]string{"publish-unverified": "block"})
	base := gitIn(t, repo, "rev-parse", "HEAD")
	if got := commitOnOpenCode(t, dir, repo, filepath.Join("internal", "auth", "a.go"), false); !strings.Contains(got.Context, "bushi-verifier is due") {
		t.Errorf("after a high-risk commit: %+v", got)
	}
	head := gitIn(t, repo, "rev-parse", "HEAD")
	held := func(when string, want bool) {
		t.Helper()
		for _, command := range []string{"git push origin feat/x:main", "gh pr merge"} {
			got := onOpenCode(t, dir, repo, command, false)
			if got.Deny != want || want && !strings.Contains(got.Reason, "launch a bushi-verifier") {
				t.Errorf("%s, %s: %+v, want refused %v", when, command, got, want)
			}
		}
		for _, command := range []string{"git push -u origin feat/x", "gh pr create --fill"} {
			if got := onOpenCode(t, dir, repo, command, false); got != (openCodeAnswer{}) {
				t.Errorf("%s, %s: %+v, want silence", when, command, got)
			}
		}
	}
	ends := func(child, agent, verdict string) {
		t.Helper()
		in := map[string]any{"sessionID": child, "parentID": "s1", "agent": agent, "cwd": repo, "configDir": dir, "prompt": "Check it"}
		sessionAnswer(t, "subagent-start", in)
		in["lastMessage"] = "- S1: unmet\n\nVerified: " + base + ".." + head + "\nVerdict: " + verdict
		if got := sessionAnswer(t, "subagent-stop", in); got != (openCodeAnswer{}) {
			t.Errorf("the end of %s is answered with %+v", agent, got)
		}
	}
	held("unverified", true)
	ends("s2", "general", "pass")
	held("another agent's pass", true)
	ends("s3", "bushi-verifier", "blocked")
	held("blocked", true)
	ends("s3", "bushi-verifier", "pass")
	held("the same verifier's pass", false)
}
