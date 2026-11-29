package claude

import (
	"strings"
	"testing"
)

func TestPostCheckReportsACommitThatSkippedThePreCheckOnce(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	stage(t, repo, "a.txt", "<<<<<<< HEAD\n")
	gitIn(t, repo, "commit", "-q", "-m", "wip")
	for _, agent := range []string{"bushi-writer", ""} {
		got := runSizeHook(t, map[string]any{"cwd": repo, "agent_type": agent, "tool_input": map[string]any{"command": "git ci -m wip"}})
		if agent == "" {
			if got != "" {
				t.Errorf("reported twice: %q", got)
			}
			continue
		}
		for _, want := range []string{"landed without the commit checks", "a.txt:1", "not a Conventional Commit", "bushi "} {
			if !strings.Contains(got, want) {
				t.Errorf("report lacks %q: %q", want, got)
			}
		}
	}
}

func TestPostCheckStaysQuietAfterAPreCheckedCommitOrABranchSwitch(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	stage(t, repo, "a.txt", "a\n")
	cmd := `git commit -m "feat: a" -m "Risk: none"`
	if got := runPreToolUseBash(t, repo, cmd, ""); got != "" {
		t.Fatalf("pre-check denied: %q", got)
	}
	gitIn(t, repo, "commit", "-q", "-m", "feat: a")
	if got := runSizeHook(t, map[string]any{"cwd": repo, "tool_input": map[string]any{"command": cmd}}); got != "" {
		t.Errorf("a pre-checked commit: %q", got)
	}
	gitIn(t, repo, "switch", "-q", "main")
	if got := runSizeHook(t, map[string]any{"cwd": repo, "tool_input": map[string]any{"command": "git switch main"}}); got != "" {
		t.Errorf("a branch switch: %q", got)
	}
}

func TestPostCheckSaysWhenTheLandedCommitIsClean(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	stage(t, repo, "a.txt", "a\n")
	gitIn(t, repo, "commit", "-q", "-m", "feat: a", "-m", "Risk: none")
	got := runSizeHook(t, map[string]any{"cwd": repo, "tool_input": map[string]any{"command": "git ci -m x"}})
	if !strings.Contains(got, "landed without the commit checks") || !strings.Contains(got, "found nothing") {
		t.Errorf("report: %q", got)
	}
}
