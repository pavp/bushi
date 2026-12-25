package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// openCodeEdit asks OpenCode's hook about an edit with input, from a child session when child is set.
func openCodeEdit(t *testing.T, dir, repo string, input map[string]any, child bool) openCodeAnswer {
	t.Helper()
	in := map[string]any{"sessionID": "s1", "agent": "build", "callID": "c1", "cwd": repo, "configDir": dir, "input": input}
	if child {
		in["sessionID"], in["parentID"], in["agent"] = "s2", "s1", "bushi-writer"
	}
	var got openCodeAnswer
	if out := hookOut(t, jsonOf(t, in), "--runtime", "opencode", "pre-tool-use-edit"); json.Unmarshal([]byte(out), &got) != nil {
		t.Fatalf("the hook gave no answer: %q", out)
	}
	return got
}

func claudeCodeEdit(t *testing.T, repo, path string) string {
	t.Helper()
	var got struct {
		HookSpecificOutput struct{ PermissionDecisionReason string }
	}
	if out := hookOut(t, jsonOf(t, map[string]any{"session_id": "s1", "cwd": repo, "tool_input": map[string]any{"file_path": path}}), "pre-tool-use-edit"); out != "" {
		if err := json.Unmarshal([]byte(out), &got); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	return got.HookSpecificOutput.PermissionDecisionReason
}

func TestOpenCodeRefusesAnEditOfBushisState(t *testing.T) {
	repo, dir := hookRepo(t, nil)
	state := filepath.Join(repo, ".git", "bushi", "plan-gate.json")
	want := claudeCodeEdit(t, repo, state)
	if !strings.Contains(want, "Bushi's state") {
		t.Fatalf("Claude Code's reason = %q", want)
	}
	patch := func(paths ...string) map[string]any {
		return map[string]any{"patchText": "*** Begin Patch\n*** Update File: " + strings.Join(paths, "\n@@\n-a\n+b\n*** Update File: ") + "\n@@\n-a\n+b\n*** End Patch"}
	}
	for _, child := range []bool{false, true} {
		for _, input := range []map[string]any{{"path": state}, patch("a.txt", state), patch("a.txt\n*** Move to: " + state), patch("\uFEFF" + state), {"patchText": "*** Begin Patch\n\uFEFF*** Delete File: " + state + "\n*** End Patch"}, patch("a.txt\n*** Move to: \uFEFF" + state)} {
			if got := openCodeEdit(t, dir, repo, input, child); !got.Deny || got.Reason != want {
				t.Errorf("child %v, %v: got %+v, want the reason %q", child, input, got, want)
			}
		}
		if got := openCodeEdit(t, dir, repo, map[string]any{"path": filepath.Join(dir, "bushi", "manifest.json")}, child); !got.Deny {
			t.Errorf("child %v: an edit of OpenCode's own Bushi state runs", child)
		}
		for _, input := range []map[string]any{{"path": "a.txt"}, patch("a.txt", "b.txt"), {}} {
			if got := openCodeEdit(t, dir, repo, input, child); got != (openCodeAnswer{}) {
				t.Errorf("child %v, %v: got %+v, want silence", child, input, got)
			}
		}
	}
}

// The plugin stops waiting for an answer after a few seconds and lets the call run, so its size must not add git calls.
func TestOpenCodeJudgesALargePatchWithAsManyGitCallsAsASmallOne(t *testing.T) {
	repo, dir := hookRepo(t, nil)
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin, calls := t.TempDir(), filepath.Join(t.TempDir(), "calls")
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte("#!/bin/sh\necho >> '"+calls+"'\nexec '"+git+"' \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	count := func(cwd string, files int, name, last string, deny bool) int {
		t.Helper()
		_ = os.Remove(calls)
		var b strings.Builder
		b.WriteString("*** Begin Patch\n")
		for i := range files {
			fmt.Fprintf(&b, "*** Add File: "+name+"\n+a\n", i)
		}
		b.WriteString("*** Add File: " + last + "\n+a\n*** End Patch")
		if got := openCodeEdit(t, dir, cwd, map[string]any{"patchText": b.String()}, false); got.Deny != deny {
			t.Errorf("%d files and %s: got %+v, want deny %v", files, last, got, deny)
		}
		out, err := os.ReadFile(calls)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Count(string(out), "\n")
	}
	for i := range 60 {
		for _, parent := range []string{"bushi", "own"} {
			if err := os.MkdirAll(filepath.Join(repo, parent, fmt.Sprint(i)), 0o755); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, c := range []struct {
		cwd, name, last string
		deny            bool
	}{
		{repo, "new/%d.go", "b.txt", false},
		{repo, "new/%d.go", ".git/bushi/x.json", true},
		{repo, "bushi/%d/a.go", ".git/bushi/x.json", true},
		{t.TempDir(), repo + "/own/%d/a.go", repo + "/own/0/b.go", false},
	} {
		if small, large := count(c.cwd, 1, c.name, c.last, c.deny), count(c.cwd, 60, c.name, c.last, c.deny); large != small {
			t.Errorf("a patch of %s ending in %s takes %d git calls with 60 files and %d with one", c.name, c.last, large, small)
		}
	}
}
