package claude

import (
	"os"
	"os/exec"
	"path/filepath"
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

// commitFromFile commits what is staged with git commit -F as the commit hook lets it run, then returns
// the post-check.
func commitFromFile(t *testing.T, repo, message string) string {
	t.Helper()
	msg := filepath.Join(t.TempDir(), "msg.txt")
	if err := os.WriteFile(msg, []byte(message), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := "git commit -F " + msg
	if got := runPreToolUseBash(t, repo, cmd, ""); got != "" {
		t.Fatalf("pre-check denied: %q", got)
	}
	gitIn(t, repo, "commit", "-q", "-F", msg)
	return runSizeHook(t, map[string]any{"cwd": repo, "agent_type": "bushi-writer", "tool_input": map[string]any{"command": cmd}})
}

func TestPostCheckStaysQuietOnAMovedTestUnderAMessageItCouldNotRead(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	stage(t, repo, "plangate.go", "package p\n")
	stage(t, repo, "plangate_test.go", "package p\n")
	gitIn(t, repo, "commit", "-q", "-m", "feat: p")
	gitIn(t, repo, "mv", "plangate_test.go", "plangate_more_test.go")
	if got := commitFromFile(t, repo, "test: move p\n\nRisk: none\n"); got != "" {
		t.Errorf("a moved test was reported: %q", got)
	}
}

func TestPostCheckReportsATestWeakenedUnderAnEditorMessage(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	stage(t, repo, "a_test.go", "func TestA(t *testing.T) { "+skipCall+" }\n")
	msg := filepath.Join(t.TempDir(), "msg.txt")
	if err := os.WriteFile(msg, []byte("test: a\n\nRisk: none\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := runPreToolUseBash(t, repo, "git commit", ""); got != "" {
		t.Fatalf("pre-check denied: %q", got)
	}
	cmd := exec.Command("git", "-c", "user.email=t@e", "-c", "user.name=t", "commit", "-q")
	cmd.Dir = repo
	cmd.Env = append(os.Environ(), "GIT_EDITOR=cp "+msg)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git commit: %v %s", err, out)
	}
	got := runSizeHook(t, map[string]any{"cwd": repo, "agent_type": "bushi-writer", "tool_input": map[string]any{"command": "git commit"}})
	for _, want := range []string{"a_test.go:1", "Risk: item 6"} {
		if !strings.Contains(got, want) {
			t.Errorf("report lacks %q: %q", want, got)
		}
	}
}

func TestPostCheckReportsATestWeakenedUnderAMessageItCouldNotRead(t *testing.T) {
	weaken := map[string]struct {
		setup func(t *testing.T, repo string)
		want  string
	}{
		"skip": {func(t *testing.T, repo string) {
			stage(t, repo, "a_test.go", "func TestA(t *testing.T) { "+skipCall+" }\n")
		}, "a_test.go:1"},
		"delete": {func(t *testing.T, repo string) {
			stage(t, repo, "plangate.go", "package p\n")
			stage(t, repo, "plangate_test.go", "package p\n")
			gitIn(t, repo, "commit", "-q", "-m", "feat: p")
			gitIn(t, repo, "rm", "-q", "plangate_test.go")
		}, "deletes plangate_test.go while its source plangate.go stays"},
	}
	for name, w := range weaken {
		t.Run(name, func(t *testing.T) {
			repo := repoOnBranch(t, "feat/demo")
			w.setup(t, repo)
			got := commitFromFile(t, repo, "test: a\n\nRisk: none\n")
			for _, want := range []string{w.want, "Risk: item 6"} {
				if !strings.Contains(got, want) {
					t.Errorf("report lacks %q: %q", want, got)
				}
			}
			repo = repoOnBranch(t, "feat/demo")
			w.setup(t, repo)
			if got := commitFromFile(t, repo, "test: a\n\nRisk: item 6 (x)\n"); got != "" {
				t.Errorf("under item 6: %q", got)
			}
		})
	}
}
