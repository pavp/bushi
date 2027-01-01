package claude

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func stopWith(repo, task string) map[string]any {
	in := map[string]any{"session_id": "s1", "cwd": repo, "last_assistant_message": "Risk: security [R2] (auth)"}
	if task != "" {
		in["background_tasks"] = []any{map[string]any{"id": "b1", "type": task, "status": "running"}}
	}
	return in
}

func TestTheVerifierReminderWaitsForTheSessionsOwnBackgroundWork(t *testing.T) {
	for name, c := range map[string]struct {
		task  string
		edits bool
		waits bool
	}{
		"a subagent":                                {"subagent", false, true},
		"a workflow":                                {"workflow", false, true},
		"a command, with uncommitted changes":       {"shell", true, true},
		"a command, with everything committed":      {"shell", false, false},
		"another task, with uncommitted changes":    {"monitor", true, false},
		"nothing running, with uncommitted changes": {"", true, false},
	} {
		t.Run(name, func(t *testing.T) {
			withBushiConfig(t)
			repo := repoOnBranch(t, "feat/x")
			commitFile(t, repo, "internal/auth/a.go", "x\n", "feat: auth")
			if c.edits {
				if err := os.WriteFile(filepath.Join(repo, "b.txt"), []byte("y\n"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			got := runStop(t, stopWith(repo, c.task))
			if asked := strings.Contains(got.Reason, "1 high-risk work-unit commit"); asked == c.waits {
				t.Fatalf("waits = %v, got %+v", c.waits, got)
			}
			if got := runStop(t, stopWith(repo, "")); strings.Contains(got.Reason, "1 high-risk work-unit commit") != c.waits {
				t.Errorf("once nothing runs, want the reminder only if it waited: %+v", got)
			}
		})
	}
}

func TestTheVerifierReminderDoesNotWaitForChangesThatAreNotTheSessions(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	commitFile(t, repo, "internal/auth/a.go", "x\n", "feat: auth")
	// Credits the commit to the session, and the reminder waits.
	if got := runStop(t, stopWith(repo, "subagent")); got.Decision != "" {
		t.Fatalf("while a subagent runs: %+v", got)
	}
	if err := os.WriteFile(filepath.Join(repo, "notes.txt"), []byte("y\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := runStopAlone(t, stopWith(repo, "shell")); !strings.Contains(got.Reason, "1 high-risk work-unit commit") {
		t.Errorf("another's file held the reminder: %+v", got)
	}
}

func TestTheDeliveryQuestionWaitsForTheSessionsOwnBackgroundWork(t *testing.T) {
	repo, doc := gateRepo(t, "")
	finishSubstack(t, repo, doc)
	if got := runStop(t, stopWith(repo, "subagent")); got.Decision != "" {
		t.Errorf("while a subagent runs: %+v", got)
	}
	if got := runStop(t, stopWith(repo, "")); got.Decision != "block" || !strings.HasSuffix(got.Reason, wantSubstackAsk) {
		t.Errorf("once it ended: %+v", got)
	}
}

func TestTheRiskLineIsCheckedWhileASubagentRuns(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	runSessionStart(t, map[string]any{"session_id": "s1", "cwd": repo, "source": "startup"})
	commitFile(t, repo, "internal/auth/a.go", "x\n", "feat: auth")
	in := stopWith(repo, "subagent")
	in["last_assistant_message"] = "Risk: none"
	if got := runStop(t, in); got.Decision != "block" || !strings.Contains(got.Reason, "[R2]") || strings.Contains(got.Reason, "bushi-verifier") {
		t.Errorf("want only the Risk line asked for: %+v", got)
	}
}

func TestStopInAFolderRemindsAfterASubagentHoweverManyWereWorkedInSince(t *testing.T) {
	parent, app, _ := folderSession(t)
	commitOutside(t, parent, app, "internal/auth/a.go")
	stop := func(task string) hookOutput {
		in := stopWith(parent, task)
		in["last_assistant_message"] = riskLineOf
		return runStopAlone(t, in)
	}
	stop("subagent")
	for _, repo := range moreRepos(t, parent, folderReposChecked) {
		editOutside(t, parent, repo, "docs/a.txt")
		if got := stop("subagent"); got.Decision != "" {
			t.Errorf("while it runs: %+v", got)
		}
	}
	if got := stop(""); !strings.Contains(got.Reason, "in "+app+", 1 high-risk") {
		t.Errorf("once it ended: %+v", got)
	}
}
