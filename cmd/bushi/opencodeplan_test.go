package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/config"
)

const planWaits = "waits for the user's approval"

// writePlanOnOpenCode writes a two-slice plan as an OpenCode session does and returns the commit and edits it holds.
func writePlanOnOpenCode(t *testing.T, dir, repo string) (commit string, edits []map[string]any) {
	t.Helper()
	writeFile(t, filepath.Join(repo, ".git", "info", "exclude"), ".bushi/\n")
	writeFile(t, filepath.Join(repo, ".bushi", "tasks", "x.md"), strings.Replace(twoSlices, "BASE", gitIn(t, repo, "rev-parse", "--short", "main"), 1))
	afterOpenCodeEdit(t, dir, repo, map[string]any{"path": ".bushi/tasks/x.md"})
	writeFile(t, filepath.Join(repo, "a.txt"), "changed\n")
	gitIn(t, repo, "add", "a.txt")
	return `git commit -m "feat: x"`, []map[string]any{{"path": "a.txt"}, {"patchText": "*** Begin Patch\n*** Update File: .bushi/tasks/x.md\n@@\n-a\n+b\n*** Add File: b.txt\n+b\n*** End Patch"}}
}

func TestAWaitingPlanHoldsOpenCodeUntilTheUserReplies(t *testing.T) {
	for _, reply := range []string{"ok, stacked", "bushi skip plan"} {
		t.Run(reply, func(t *testing.T) {
			repo, dir := hookRepo(t, nil)
			commit, edits := writePlanOnOpenCode(t, dir, repo)
			want := claudeCodeEdit(t, repo, filepath.Join(repo, "a.txt"))
			if !strings.Contains(want, planWaits) || !strings.Contains(want, "bushi skip plan") {
				t.Fatalf("Claude Code's reason = %q", want)
			}
			for _, child := range []bool{false, true} {
				for _, edit := range edits {
					if got := openCodeEdit(t, dir, repo, edit, child); !got.Deny || got.Reason != want {
						t.Errorf("child %v, %v: got %+v, want the reason %q", child, edit, got, want)
					}
				}
				if got := onOpenCode(t, dir, repo, commit, child); !got.Deny || !strings.Contains(got.Reason, planWaits) {
					t.Errorf("child %v, commit: got %+v", child, got)
				}
			}
			if got := openCodeEdit(t, dir, repo, map[string]any{"path": ".bushi/tasks/x.md"}, false); got.Deny {
				t.Errorf("the plan itself cannot be edited: %+v", got)
			}
			hookOut(t, jsonOf(t, map[string]any{"sessionID": "s1", "cwd": repo, "configDir": dir, "prompt": reply}), "--runtime", "opencode", "user-prompt-submit")
			for _, child := range []bool{false, true} {
				for _, edit := range edits {
					if got := openCodeEdit(t, dir, repo, edit, child); got.Deny {
						t.Errorf("child %v, %v after the reply: %+v", child, edit, got)
					}
				}
				if got := onOpenCode(t, dir, repo, commit, child); got.Deny {
					t.Errorf("child %v, commit after the reply: %+v", child, got)
				}
			}
		})
	}
}

func TestAnOpenCodeInstallWithoutThePlanGateHoldsNothing(t *testing.T) {
	repo, dir := hookRepo(t, nil)
	cfg := config.Config{Schema: config.SchemaVersion}
	if err := cfg.SetOptOut(config.OptOutPlanGate, true); err != nil {
		t.Fatal(err)
	}
	writeFile(t, config.Path(dir), jsonOf(t, cfg))
	commit, edits := writePlanOnOpenCode(t, dir, repo)
	for _, edit := range edits {
		if got := openCodeEdit(t, dir, repo, edit, false); got != (openCodeAnswer{}) {
			t.Errorf("%v: got %+v, want silence", edit, got)
		}
	}
	if got := onOpenCode(t, dir, repo, commit, false); got.Deny {
		t.Errorf("commit: %+v", got)
	}
	if got := openCodeEdit(t, dir, repo, map[string]any{"path": ".git/bushi/plan-gate.json"}, false); !got.Deny {
		t.Error("an edit of Bushi's state runs without the plan gate")
	}
}

// The change is told once, to the main session, as on Claude Code.
func TestOpenCodeHoldsAPlanTheUserApprovedAndThatChanged(t *testing.T) {
	repo, dir := hookRepo(t, map[string]string{"plan-changed": "block"})
	commit, _ := writePlanOnOpenCode(t, dir, repo)
	hookOut(t, jsonOf(t, map[string]any{"sessionID": "s1", "cwd": repo, "configDir": dir, "prompt": "ok"}), "--runtime", "opencode", "user-prompt-submit")
	doc := strings.NewReplacer("BASE", gitIn(t, repo, "rev-parse", "--short", "main"), "  - 2 two T2\n", "  - 2 two T2\n  - 3 three T3\n", "\n## Log", "- [ ] T3 S1 three: c. Route: inline.\n\n## Log").Replace(twoSlices)
	writeFile(t, filepath.Join(repo, ".bushi", "tasks", "x.md"), doc)
	afterOpenCodeEdit(t, dir, repo, map[string]any{"path": ".bushi/tasks/x.md"})
	if got := onOpenCode(t, dir, repo, commit, true); got.Deny {
		t.Errorf("a subagent's commit: %+v", got)
	}
	if got := onOpenCode(t, dir, repo, commit, false); !strings.Contains(got.Reason, "the plan the user approved") {
		t.Errorf("the main session's commit: %+v", got)
	}
}
