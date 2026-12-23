package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/hooklog"
)

// launch is a call of the subagent tool, with the id the agent will have.
func launch(agent, id, task string) map[string]any {
	call := toolCall("subagent", map[string]any{"agent": agent, "task": task})
	call["launchId"] = id
	return call
}

func agentEvent(agent, id, lastMessage string) map[string]any {
	return map[string]any{"agentType": agent, "agentId": id, "lastMessage": lastMessage}
}

// commitIn commits one file and returns the commit's hash.
func commitIn(t *testing.T, repo, name, subject string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(filepath.Join(repo, name)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, name), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var sha []byte
	for _, args := range [][]string{{"add", name}, {"commit", "-q", "-m", subject}, {"rev-parse", "HEAD"}} {
		out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
		sha = out
	}
	return strings.TrimSpace(string(sha))
}

func TestALaunchInPiMeetsTheLaunchChecks(t *testing.T) {
	_, agentDir, relay := piSession(t)
	for _, tc := range []struct{ agent, task, reason string }{
		{"bushi-writer", "Fix the parser.", "## Edit surfaces"},
		{"bushi-writer", "Fix the parser.\n\n## Edit surfaces\n\n- .", "Edit surfaces"},
		{"bushi-verifier", "Check HEAD in a git worktree add copy.", "git archive"},
		{"bushi-writer", "Fix the parser.\n\n## Edit surfaces\n\n- parser.go", ""},
		{"bushi-verifier", "Check HEAD.", ""},
		{"bushi-explorer", "Map the parser.", ""},
	} {
		if r := relay("tool-call", launch(tc.agent, "a1", tc.task)); r.Block != (tc.reason != "") || !strings.Contains(r.Reason, tc.reason) {
			t.Errorf("%s, %q: %+v", tc.agent, tc.task, r)
		}
	}
	if got, err := os.ReadFile(hooklog.DenialsPath(agentDir)); err != nil || !strings.Contains(string(got), "launch-surfaces") {
		t.Errorf("denials in the agent directory: %q, %v", got, err)
	}
}

func TestALaunchInPiIsNotAskedAboutAndARuleCanDenyIt(t *testing.T) {
	_, agentDir, relay := piSession(t)
	for _, mode := range []string{"default", "acceptEdits", "dontAsk"} {
		putPermissions(t, agentDir, `{"permissions":{"defaultMode":"`+mode+`","deny":[]}}`)
		if r := relay("tool-call", launch("bushi-explorer", "a1", "Map the parser.")); r != (piReply{}) {
			t.Errorf("in %s mode: %+v", mode, r)
		}
	}
	// Another extension's tool of that name is not Bushi's, which tells the id of the agent it launches.
	putPermissions(t, agentDir, `{"permissions":{"defaultMode":"default","deny":[]}}`)
	for _, call := range []map[string]any{launch("bushi-explorer", "", "Map the parser."), toolCall("Agent", map[string]any{})} {
		if r := relay("tool-call", call); !r.Block || !strings.Contains(r.Reason, "needs the user's permission") {
			t.Errorf("another extension's %v: %+v", call["toolName"], r)
		}
	}
	putPermissions(t, agentDir, `{"permissions":{"deny":["Agent"]}}`)
	if r := relay("tool-call", launch("bushi-explorer", "a1", "Map the parser.")); !r.Block || !strings.Contains(r.Reason, "the rule Agent of") {
		t.Errorf("with a deny rule: %+v", r)
	}
}

func TestAVerdictInPiOpensThePush(t *testing.T) {
	repo, _, relay := piSession(t)
	head := commitIn(t, repo, "go.mod", "chore: pin go")
	push := func() piReply { return relay("tool-call", bashCall("git push -u origin feat/x")) }
	if r := push(); !r.Block || !strings.Contains(r.Reason, "1 high-risk work-unit commit") {
		t.Fatalf("before a verifier: %+v", r)
	}
	for _, tc := range []struct {
		agent, report string
		blocked       bool
	}{{"bushi-verifier", "", true}, {"bushi-verifier", "Verified: " + head + "\nVerdict: blocked", true}, {"bushi-writer", "Verified: " + head + "\nVerdict: pass", true}, {"bushi-verifier", "Verified: " + head + "\nVerdict: pass", false}} {
		for _, r := range []piReply{relay("agent-start", agentEvent(tc.agent, "a1", "")), relay("agent-stop", agentEvent(tc.agent, "a1", tc.report))} {
			if r != (piReply{}) {
				t.Errorf("%s %q answered %+v", tc.agent, tc.report, r)
			}
		}
		if r := push(); r.Block != tc.blocked {
			t.Errorf("after %s reported %q: %+v", tc.agent, tc.report, r)
		}
	}
}

func TestAVerifierThatKeepsBlockingInPiWaitsForTheUser(t *testing.T) {
	repo, _, relay := piSession(t)
	head := commitIn(t, repo, "go.mod", "chore: pin go")
	var r piReply
	for i := 0; i < 10 && !r.Block; i++ {
		if r = relay("tool-call", launch("bushi-verifier", "a1", "Check HEAD.")); !r.Block {
			relay("agent-start", agentEvent("bushi-verifier", "a1", ""))
			relay("agent-stop", agentEvent("bushi-verifier", "a1", "Verified: "+head+"\nVerdict: blocked"))
		}
	}
	if !strings.Contains(r.Reason, "times in a row") {
		t.Errorf("the last launch: %+v", r)
	}
}

func TestEachVerifierInPiCreditsTheRepositoryItsOwnLaunchNamed(t *testing.T) {
	_, _, relay := piSession(t)
	repos := map[string]string{"a1": "", "a2": ""}
	heads := map[string]string{}
	for id := range repos {
		dir, _ := filepath.EvalSymlinks(t.TempDir())
		for _, args := range [][]string{{"init", "-q", "-b", "feat/y"}, {"config", "user.email", "t@example.com"}, {"config", "user.name", "t"}} {
			if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v: %s", args, err, out)
			}
		}
		repos[id], heads[id] = dir, commitIn(t, dir, "go.mod", "chore: pin go "+id)
	}
	for _, id := range []string{"a1", "a2"} {
		if r := relay("tool-call", launch("bushi-verifier", id, "Check HEAD of "+repos[id]+" now.")); r != (piReply{}) {
			t.Fatalf("launch %s: %+v", id, r)
		}
	}
	for _, id := range []string{"a2", "a1"} {
		relay("agent-start", agentEvent("bushi-verifier", id, ""))
	}
	for _, id := range []string{"a1", "a2"} {
		relay("agent-stop", agentEvent("bushi-verifier", id, "Verified: "+heads[id]+"\nVerdict: pass"))
		got, err := os.ReadFile(filepath.Join(repos[id], ".git", "bushi", "verifier.json"))
		if err != nil || !strings.Contains(string(got), heads[id]) || !strings.Contains(string(got), `"pass":true`) {
			t.Errorf("the repository of %s: %q, %v", id, got, err)
		}
	}
}

func TestWhatAnAgentDoesInPiIsNotTheSessions(t *testing.T) {
	repo, agentDir, relay := piSession(t)
	commitIn(t, repo, "internal/auth/a.go", "feat(auth): add tokens")
	settle := func(agent string) piReply {
		event := agentEvent(agent, "", "Done.\n\nRisk: security [R2] (auth)")
		event["outcome"] = "completed"
		return relay("before-settle", event)
	}
	if r := settle("bushi-writer"); r != (piReply{}) {
		t.Errorf("the end of an agent: %+v", r)
	}
	if r := settle(""); !strings.Contains(r.Notice, "high-risk commits") {
		t.Errorf("the end of the session's run: %+v", r)
	}
	putPermissions(t, agentDir, `{"permissions":{"deny":["Bash(curl *)"]}}`)
	call := bashCall("curl x")
	call["agentType"], call["agentId"] = "bushi-writer", "a1"
	relay("tool-call", call)
	if got, err := os.ReadFile(hooklog.DenialsPath(agentDir)); err != nil || !strings.Contains(string(got), `"agent_type":"bushi-writer"`) {
		t.Errorf("denials do not name the agent: %q, %v", got, err)
	}
}
