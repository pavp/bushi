package claude

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// outsideRepo returns repository b on feat/b with three high-risk commits, and a parent directory in no repository.
func outsideRepo(t *testing.T) (parent, b string) {
	t.Helper()
	b = repoOnBranch(t, "feat/b")
	threeHighRiskCommits(t, b)
	return t.TempDir(), b
}

func TestAVerifierLaunchedOutsideARepositoryCreditsTheOneItsPromptNames(t *testing.T) {
	config := withBushiConfig(t)
	parent, b := outsideRepo(t)
	old := filepath.Join(config, "bushi", "verifier", "old.json")
	if err := os.MkdirAll(filepath.Dir(old), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(old, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if long := time.Now().Add(-8 * 24 * time.Hour); os.Chtimes(old, long, long) != nil {
		t.Fatal("chtimes")
	}
	if got := runPreToolUseBash(t, parent, "git -C "+b+" push origin HEAD:main", ""); !strings.Contains(got, "3 high-risk work-unit commits") || !strings.Contains(got, "must name the repository's absolute path") {
		t.Errorf("before the pass: %q", got)
	}
	verifierLaunchedIn(t, parent, "Verify the change in "+b+" from baseline main.")
	verifierStartedInSession(t, parent, "agent_1")
	verifierStoppedIn(t, parent, "agent_1", "S1: met\n\nVerified: "+shortHead(t, b)+"\nVerdict: pass")
	if vs := verdictsIn(t, b); len(vs) != 1 || !vs[0].Pass || vs[0].Branch != "feat/b" {
		t.Errorf("verdicts in the verified repository: %+v", vs)
	}
	if got := runPreToolUseBash(t, parent, "git -C "+b+" push origin HEAD:main", ""); got != "" {
		t.Errorf("push after the pass: %q", got)
	}
	if _, err := os.Stat(old); !os.IsNotExist(err) {
		t.Errorf("a session file untouched for a week stays: %v", err)
	}
}

func TestAVerifierOutsideARepositoryCreditsNothingItDidNotCheck(t *testing.T) {
	for _, tc := range []struct {
		name string
		run  func(t *testing.T, parent, b string)
	}{
		{"a commit made while it ran", func(t *testing.T, parent, b string) {
			verifierLaunchedIn(t, parent, "Verify "+b+".")
			verifierStartedInSession(t, parent, "agent_1")
			commitFile(t, b, "internal/auth/late.go", "x\n", "fix(auth): late\n\nRisk: item 2 (auth)")
			verifierStoppedIn(t, parent, "agent_1", "Verified: "+shortHead(t, b)+"\nVerdict: pass")
		}},
		{"a report without a Verified line", func(t *testing.T, parent, b string) {
			verifierLaunchedIn(t, parent, "Verify "+b+".")
			verifierStartedInSession(t, parent, "agent_1")
			verifierStoppedIn(t, parent, "agent_1", "Verdict: pass")
		}},
		{"a launch that names no repository", func(t *testing.T, parent, b string) {
			verifierLaunchedIn(t, parent, "Verify the change.")
			verifierStartedInSession(t, parent, "agent_1")
			verifierStoppedIn(t, parent, "agent_1", "Verified: "+shortHead(t, b)+"\nVerdict: pass")
		}},
		{"another session's verifier", func(t *testing.T, parent, b string) {
			verifierLaunchedIn(t, parent, "Verify "+b+".")
			subagentCall(t, SubagentStart, map[string]any{"cwd": parent, "session_id": "s2", "agent_id": "agent_2", "agent_type": "bushi-verifier"})
			subagentCall(t, SubagentStop, map[string]any{"cwd": parent, "session_id": "s2", "agent_id": "agent_2", "agent_type": "bushi-verifier", "last_assistant_message": "Verified: " + shortHead(t, b) + "\nVerdict: pass"})
		}},
		{"a repository the prompt names beside the one checked", func(t *testing.T, parent, b string) {
			other := repoOnBranch(t, "feat/other")
			commitFile(t, other, "README", "o\n", "docs: o")
			verifierLaunchedIn(t, parent, "Verify "+other+", not "+b+".")
			verifierStartedInSession(t, parent, "agent_1")
			verifierStoppedIn(t, parent, "agent_1", "Verified: "+shortHead(t, other)+"\nVerdict: pass")
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			withBushiConfig(t)
			parent, b := outsideRepo(t)
			tc.run(t, parent, b)
			if vs := verdictsIn(t, b); len(vs) != 0 {
				t.Errorf("verdicts: %+v", vs)
			}
			if got := runPreToolUseBash(t, parent, "git -C "+b+" push origin HEAD:main", ""); !strings.Contains(got, "high-risk work-unit commits") {
				t.Errorf("push: %q", got)
			}
		})
	}
}

func TestBushisStateIsRefusedFromOutsideItsRepository(t *testing.T) {
	repo, _, _, common, wtGit := stateRepo(t)
	other, parent := repoOnBranch(t, "feat/other"), t.TempDir()
	for _, cwd := range []string{parent, other} {
		for _, path := range []string{filepath.Join(common, "bushi", "verifier.json"), filepath.Join(common, "bushi", "missing", "new.json"), filepath.Join(wtGit, "bushi", "commit-check.json")} {
			wantStateRefusal(t, "edit "+path, editDecision(t, cwd, path))
			wantStateRefusal(t, "write "+path, bashDecision(t, cwd, "echo {} > "+path))
		}
		wantStateRefusal(t, "rm", bashDecision(t, cwd, "rm -rf "+filepath.Join(common, "bushi")))
		for _, path := range []string{filepath.Join(common, "bushi", "evidence", "x", "pr-block.md"), filepath.Join(repo, "bushi", "a.go")} {
			if out := editDecision(t, cwd, path); out != "" {
				t.Errorf("edit of %s: %s", path, out)
			}
		}
	}
}
