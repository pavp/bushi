package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/agents/opencode"
	"github.com/pavp/bushi/internal/risk"
)

func afterOpenCodeShell(t *testing.T, dir, repo, command string, child bool) openCodeAnswer {
	t.Helper()
	in := map[string]any{"sessionID": "s1", "agent": "build", "callID": "c1", "cwd": repo, "configDir": dir, "input": map[string]any{"command": command}}
	if child {
		in["sessionID"], in["parentID"], in["agent"] = "s2", "s1", "bushi-writer"
	}
	var got openCodeAnswer
	if out := hookOut(t, jsonOf(t, in), "--runtime", "opencode", "post-tool-use-bash"); json.Unmarshal([]byte(out), &got) != nil {
		t.Fatalf("the hook gave no answer: %q", out)
	}
	return got
}

// commitOnOpenCode runs a commit of path between the two hooks and returns what the second one says.
func commitOnOpenCode(t *testing.T, dir, repo, path string, child bool) openCodeAnswer {
	t.Helper()
	writeFile(t, filepath.Join(repo, path), "package x\n")
	gitIn(t, repo, "add", path)
	const command = `git commit -m "feat: x"`
	if got := onOpenCode(t, dir, repo, command, child); got.Deny {
		t.Fatalf("the commit was refused: %+v", got)
	}
	gitIn(t, repo, "commit", "-q", "-m", "feat: x")
	return afterOpenCodeShell(t, dir, repo, command, child)
}

func TestOpenCodeReportsTheSliceAfterACommit(t *testing.T) {
	repo, dir := hookRepo(t, nil)
	base := gitIn(t, repo, "rev-parse", "--short", "main")
	writeFile(t, filepath.Join(repo, ".git", "info", "exclude"), ".bushi/\n")
	writeFile(t, filepath.Join(repo, ".bushi", "tasks", "x.md"), strings.NewReplacer("BASE", base, "1 one T1", "1 one T1 "+base).Replace(twoSlices))
	afterOpenCodeShell(t, dir, repo, "git status", false)
	hookOut(t, jsonOf(t, map[string]any{"sessionID": "s1", "cwd": repo, "configDir": dir, "prompt": "ok"}), "--runtime", "opencode", "user-prompt-submit")
	const want = "Slice 1 (one)"
	// The first git command only sets the HEAD that later commits are measured from.
	if got := afterOpenCodeShell(t, dir, repo, "git add b.go", false); got != (openCodeAnswer{}) {
		t.Errorf("before any commit: %+v, want silence", got)
	}
	if got := commitOnOpenCode(t, dir, repo, "b.go", false); got.Deny || !strings.Contains(got.Context, want) || !strings.Contains(got.Context, "measures 1 changed lines") || !strings.Contains(got.Context, "budget 400, 399 lines left") {
		t.Errorf("after a commit: %+v", got)
	}
	if got := afterOpenCodeShell(t, dir, repo, "git status", false); got != (openCodeAnswer{}) {
		t.Errorf("after another command: %+v, want silence", got)
	}
	if got := commitOnOpenCode(t, dir, repo, "c.go", true); strings.Contains(got.Context, want) {
		t.Errorf("a subagent gets the slice's size: %+v", got)
	}
}

func TestOpenCodeReportsACommitThatSkippedItsChecks(t *testing.T) {
	repo, dir := hookRepo(t, nil)
	writeFile(t, filepath.Join(repo, "b.go"), "package x\n")
	gitIn(t, repo, "add", "b.go")
	gitIn(t, repo, "commit", "-q", "-m", "feat: x")
	if got := afterOpenCodeShell(t, dir, repo, "git ci", true); !strings.Contains(got.Context, "landed without the commit checks") {
		t.Errorf("got %+v", got)
	}
}

func TestOpenCodeRecordsTheRiskOfACommit(t *testing.T) {
	repo, dir := hookRepo(t, nil)
	writeFile(t, filepath.Join(repo, "a.txt"), "changed\n")
	gitIn(t, repo, "add", "a.txt")
	const command = `echo "Risk: security [R2]" && git commit -m "feat: x"`
	if got := onOpenCode(t, dir, repo, command, false); got.Deny {
		t.Fatalf("the commit was refused: %+v", got)
	}
	gitIn(t, repo, "commit", "-q", "-m", "feat: x")
	got := afterOpenCodeShell(t, dir, repo, command, false)
	if !strings.Contains(got.Context, "names item 2") || !strings.Contains(got.Context, opencode.Host.NoVerifier) {
		t.Errorf("after a commit declaring item 2: %+v", got)
	}
	if left, err := risk.LoadPending(risk.PendingPath(filepath.Join(repo, ".git"))); err != nil || len(left) != 0 {
		t.Errorf("the declaration is still pending: %+v, %v", left, err)
	}
}

func TestAnOpenCodeSessionIsSentTheTaskDocumentRulesOnce(t *testing.T) {
	const rules = "Rules for keeping the task document"
	repo, dir := hookRepo(t, nil)
	doc := filepath.Join(repo, ".bushi", "tasks", "x.md")
	writeFile(t, doc, strings.NewReplacer("BASE", gitIn(t, repo, "rev-parse", "--short", "main")).Replace(twoSlices))
	for _, c := range []struct {
		command string
		child   bool
		want    int
	}{{"ls", true, 0}, {"ls", false, 1}, {"git status", false, 0}} {
		if got := strings.Count(afterOpenCodeShell(t, dir, repo, c.command, c.child).Context, rules); got != c.want {
			t.Errorf("%s, child %v: the rules came %d times, want %d", c.command, c.child, got, c.want)
		}
	}
	if got := afterOpenCodeEdit(t, dir, repo, map[string]any{"path": doc}); strings.Contains(got.Context, rules) {
		t.Errorf("an edit got the rules again: %q", got.Context)
	}
	if out := hookOut(t, jsonOf(t, map[string]any{"session_id": "s2", "cwd": repo, "tool_input": map[string]any{"command": "ls"}}), "post-tool-use-bash"); !strings.Contains(out, rules) {
		t.Errorf("Claude Code did not get the rules: %q", out)
	}
}
