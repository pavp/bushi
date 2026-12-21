package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/hooklog"
)

type piReply struct {
	Block                   bool
	Reason, Context, Notice string
}

// piSession is a repository on a feature branch and a way to relay events from a Pi session in it.
func piSession(t *testing.T) (repo, agentDir string, relay func(event string, payload map[string]any) piReply) {
	t.Helper()
	home := t.TempDir()
	repo, _ = filepath.EvalSymlinks(t.TempDir())
	agentDir, _ = filepath.EvalSymlinks(t.TempDir())
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, "claude"))
	t.Setenv("PI_CODING_AGENT_DIR", agentDir)
	t.Setenv("PI_CODING_AGENT", "true")
	t.Setenv("ENGRAM_PORT", "1")
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"config", "user.email", "t@example.com"}, {"config", "user.name", "t"},
		{"commit", "-q", "--allow-empty", "-m", "chore: start"}, {"switch", "-q", "-c", "feat/x"}} {
		if out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	return repo, agentDir, func(event string, payload map[string]any) piReply {
		t.Helper()
		payload["cwd"], payload["sessionId"] = repo, "s1"
		in, _ := json.Marshal(payload)
		old := stdin
		stdin = bytes.NewReader(in)
		defer func() { stdin = old }()
		var stdout, stderr bytes.Buffer
		if code := run([]string{"hook", "--runtime", "pi", event}, &stdout, &stderr); code != 0 || stderr.Len() != 0 {
			t.Fatalf("%s: exit %d, stderr %q", event, code, stderr.String())
		}
		var r piReply
		if stdout.Len() > 0 {
			if err := json.Unmarshal(stdout.Bytes(), &r); err != nil {
				t.Fatalf("%s: %v: %s", event, err, stdout.String())
			}
		}
		return r
	}
}

func bashCall(command string) map[string]any {
	return map[string]any{"toolName": "bash", "toolCallId": "c1", "input": map[string]any{"command": command}}
}

func fileCall(tool, path string) map[string]any {
	return map[string]any{"toolName": tool, "toolCallId": "c2", "input": map[string]any{"path": path}}
}

func TestPiToolCallsMeetBushisGuards(t *testing.T) {
	repo, agentDir, relay := piSession(t)
	if r := relay("tool-call", bashCall("git push --force origin main")); !r.Block || !strings.Contains(r.Reason, "force-pushes the default branch") {
		t.Errorf("force push: %+v", r)
	}
	if r := relay("tool-call", bashCall("git status")); r != (piReply{}) {
		t.Errorf("git status: %+v", r)
	}
	if r := relay("tool-call", fileCall("write", filepath.Join(agentDir, "bushi", "package", "index.ts"))); !r.Block {
		t.Errorf("a write to Bushi's own package passed: %+v", r)
	}
	if r := relay("tool-call", fileCall("edit", "@"+filepath.Join(repo, ".git", "bushi", "plan-gate.json"))); !r.Block {
		t.Errorf("an edit of the plan approvals passed through Pi's @ spelling: %+v", r)
	}
	if got, err := os.ReadFile(hooklog.DenialsPath(agentDir)); err != nil || !strings.Contains(string(got), "push-scope") {
		t.Errorf("denials in the agent directory: %q, %v", got, err)
	}
	if _, err := os.Stat(os.Getenv("CLAUDE_CONFIG_DIR")); !os.IsNotExist(err) {
		t.Errorf("a Pi event wrote to Claude Code's directory: %v", err)
	}
}

func TestAPiEditNamedByAFileURLIsRefused(t *testing.T) {
	repo, agentDir, relay := piSession(t)
	for _, tool := range []string{"edit", "write"} {
		for _, path := range []string{"file://" + repo + "/a.go", "@file://" + repo + "/a.go", "FILE://" + repo + "/a.go", "\u00a0file://" + repo + "/a.go",
			"file://" + repo + "/.git//%2e%2e/bushi/plan-gate.json"} {
			if r := relay("tool-call", fileCall(tool, path)); !r.Block || !strings.Contains(r.Reason, "plain path") {
				t.Errorf("%s %q: %+v", tool, path, r)
			}
		}
	}
	if r := relay("tool-call", fileCall("write", filepath.Join(repo, "docs", "file:notes.md"))); r.Block {
		t.Errorf("a plain path was refused: %+v", r)
	}
	if got, err := os.ReadFile(hooklog.DenialsPath(agentDir)); err != nil || !strings.Contains(string(got), "file-url-path") {
		t.Errorf("denials in the agent directory: %q, %v", got, err)
	}
}

func TestATypedReplyInPiApprovesAWaitingPlan(t *testing.T) {
	repo, _, relay := piSession(t)
	doc := filepath.Join(repo, ".bushi", "tasks", "x.md")
	base, err := exec.Command("git", "-C", repo, "rev-parse", "--short", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	write := func(log string) piReply {
		t.Helper()
		body := "---\ntask: x\nbranch: feat/x\nbase: main\nbase-commit: " + strings.TrimSpace(string(base)) + "\ntest: true\ncreated: 2026-12-22\nbudget: 400\nbudget-source: default\nforecast: 20-40\ndelivery: chain\npublish:\nsubstacks:\nslices:\n  - 1 one T1 10-20\n  - 2 two T2 10-20\n---\n\nThe user gets x.\nWhy: it is missing.\nDone when: it works.\n\n## Specs\n\n- S1 [test]: it works.\n  User: \"x\"\n\n## Scope\n\n- In: x.\n\n## Tasks\n\n- [ ] T1 S1 One: do it. Route: inline.\n- [ ] T2 S1 Two: do it. Route: inline.\n\n## Notes\n\n## Log\n\n- L1 2026-12-22 user: \"x\"\n" + log
		if err := os.MkdirAll(filepath.Dir(doc), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(doc, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return relay("tool-result", fileCall("write", doc))
	}
	edit := func() piReply { return relay("tool-call", fileCall("edit", filepath.Join(repo, "a.go"))) }
	if r := write(""); strings.Contains(r.Context, "invalid") {
		t.Fatalf("the plan is invalid: %s", r.Context)
	}
	if r := edit(); !r.Block {
		t.Fatalf("an edit passed while the plan waits: %+v", r)
	}
	approval := "- L2 2026-12-22 approval: \"yes, chain\"\n"
	relay("input", map[string]any{"text": "yes, chain", "source": "extension"})
	write(approval)
	if r := edit(); !r.Block {
		t.Error("a message an extension sent approved the plan")
	}
	relay("input", map[string]any{"text": "yes, chain", "source": "interactive"})
	write(approval)
	if r := edit(); r.Block {
		t.Errorf("the user's reply did not approve the plan: %s", r.Reason)
	}
	if r := relay("session-start", map[string]any{"reason": "startup"}); !strings.Contains(r.Context, doc) || strings.Contains(r.Context, "Claude Code") {
		t.Errorf("session start: %+v", r)
	}
	if r := relay("session-start", map[string]any{"reason": "reload"}); r != (piReply{}) {
		t.Errorf("reload: %+v", r)
	}
	if err := os.WriteFile(doc, []byte("broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	if r := relay("tool-result", fileCall("write", doc)); r.Block || !strings.Contains(r.Context, "is invalid; fix it now") {
		t.Errorf("an invalid document: %+v", r)
	}
}

func TestAPiHookThatFailsAnswersNothingAndLogsInTheAgentDirectory(t *testing.T) {
	_, agentDir, _ := piSession(t)
	old := stdin
	defer func() { stdin = old }()
	for _, args := range [][]string{{"tool-call"}, {"retired"}, {}} {
		stdin = strings.NewReader("{")
		var stdout, stderr bytes.Buffer
		if code := run(append([]string{"hook", "--runtime", "pi"}, args...), &stdout, &stderr); code != 0 || stdout.Len()+stderr.Len() != 0 {
			t.Errorf("%v: exit %d, %q, %q", args, code, stdout.String(), stderr.String())
		}
	}
	if got, err := os.ReadFile(hooklog.Path(agentDir)); err != nil || !strings.Contains(string(got), "tool-call") {
		t.Errorf("hook log in the agent directory: %q, %v", got, err)
	}
	if _, err := os.Stat(os.Getenv("CLAUDE_CONFIG_DIR")); !os.IsNotExist(err) {
		t.Errorf("the failure was logged in Claude Code's directory: %v", err)
	}
}
