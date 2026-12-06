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

// commitChecked commits the staged files as the commit hook lets them run, then returns the post-check.
func commitChecked(t *testing.T, repo, subject string) string {
	t.Helper()
	cmd := `git commit -m "` + subject + `" -m "Risk: none"`
	if got := runPreToolUseBash(t, repo, cmd, ""); got != "" {
		t.Fatalf("pre-check denied: %q", got)
	}
	gitIn(t, repo, "commit", "-q", "-m", subject, "-m", "Risk: none")
	return runSizeHook(t, map[string]any{"cwd": repo, "agent_type": "bushi-writer", "tool_input": map[string]any{"command": cmd}})
}

func TestPostCheckWarnsWhenATestOnlyCommitFollowsACodeOnlyOne(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	stage(t, repo, "plangate.go", "package p\n")
	if got := commitChecked(t, repo, "feat: p"); got != "" {
		t.Fatalf("the code commit: %q", got)
	}
	stage(t, repo, "plangatebash_test.go", "package p\n")
	got := commitChecked(t, repo, "test: p")
	for _, want := range []string{"only tests", "plangatebash_test.go", "plangate.go", "one commit"} {
		if !strings.Contains(got, want) {
			t.Errorf("warning lacks %q: %q", want, got)
		}
	}
	if strings.Contains(got, "landed without the commit checks") {
		t.Errorf("a pre-checked commit reported as unchecked: %q", got)
	}
}

func TestPostCheckStaysQuietWhenTheSplitIsNotOnOneStem(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	stage(t, repo, "plangate.go", "package p\n")
	commitChecked(t, repo, "feat: p")
	stage(t, repo, "launchguard_test.go", "package p\n")
	if got := commitChecked(t, repo, "test: l"); got != "" {
		t.Errorf("a test of another stem: %q", got)
	}
	stage(t, repo, "launch.go", "package p\n")
	stage(t, repo, "launch_test.go", "package p\n")
	commitChecked(t, repo, "feat: launch")
	stage(t, repo, "launchguard_test.go", "package p\n\nvar x = 1\n")
	if got := commitChecked(t, repo, "test: l"); got != "" {
		t.Errorf("after a commit holding code and tests: %q", got)
	}
}
