package claude

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/threads"
)

// startedThread starts thread 1 of task x in its worktree, approved from its parent, with its state file recorded.
func startedThread(t *testing.T) (wt, worker, common string) {
	t.Helper()
	wt, parent, worker := threadWorktree(t, "2 two T2", true)
	if err := ApproveThread(wt, parent, worker); err != nil {
		t.Fatal(err)
	}
	common, err := threads.CommonDir(wt)
	if err != nil {
		t.Fatal(err)
	}
	if err := threads.Create(common, threads.State{Task: "x", Thread: 1, Slices: []int{2}, Branches: []string{"feat/x-2-two"}, Worktree: wt, Document: worker}); err != nil {
		t.Fatal(err)
	}
	return wt, worker, common
}

func threadState(t *testing.T, common string) threads.State {
	t.Helper()
	s, err := threads.Read(common, "x", 1)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func stopIn(t *testing.T, cwd string, active bool) hookOutput {
	t.Helper()
	return runStop(t, map[string]any{"session_id": "s1", "cwd": cwd, "last_assistant_message": "Done.\n\nRisk: none", "stop_hook_active": active})
}

// finishThread ticks T2, commits it and writes the evidence folder of the slice branch's head.
func finishThread(t *testing.T, wt, worker, common string) string {
	t.Helper()
	src, err := os.ReadFile(worker)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(worker, []byte(strings.Replace(string(src), "- [ ] T2", "- [x] T2", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(wt, "two.go"), []byte("package x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, wt, "add", "two.go")
	gitIn(t, wt, "commit", "-q", "-m", "feat: two", "-m", "Risk: none")
	head := shortRef(t, wt, "HEAD")
	ev := filepath.Join(common, "bushi", "evidence", "feat-x-2-two", head)
	if err := os.MkdirAll(ev, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ev, "pr-block.md"), []byte("Proven: two.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return head
}

func TestAThreadPromptRecordsWorking(t *testing.T) {
	wt, _, common := startedThread(t)
	runPrompt(t, map[string]any{"session_id": "s1", "cwd": wt, "prompt": "go on", "agent_id": "a1"})
	if got := threadState(t, common); got.State != threads.Starting {
		t.Fatalf("a subagent's prompt changed the thread to %q", got.State)
	}
	runPrompt(t, map[string]any{"session_id": "s1", "cwd": wt, "prompt": "go on"})
	if got := threadState(t, common); got.State != threads.Working || got.Reason != "" {
		t.Fatalf("after a prompt: %+v", got)
	}
}

func TestAThreadStopWaitsNamingEveryUnmetCondition(t *testing.T) {
	wt, _, common := startedThread(t)
	if err := os.WriteFile(filepath.Join(wt, "loose.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out := stopIn(t, wt, false); out.Decision == "block" {
		t.Fatalf("Stop blocked: %s", out.Reason)
	}
	got := threadState(t, common)
	if got.State != threads.Waiting {
		t.Fatalf("state = %q, want waiting", got.State)
	}
	for _, want := range []string{"tasks left: T2", "no evidence for feat/x-2-two", "uncommitted changes"} {
		if !strings.Contains(got.Reason, want) {
			t.Errorf("reason %q lacks %q", got.Reason, want)
		}
	}
	if head, _ := gitOutput(wt, "rev-parse", "HEAD"); got.Head != head {
		t.Errorf("head = %q, want %q", got.Head, head)
	}
}

func TestAThreadStopIsReadyWhenEveryConditionHolds(t *testing.T) {
	wt, worker, common := startedThread(t)
	finishThread(t, wt, worker, common)
	stopIn(t, wt, false)
	got := threadState(t, common)
	head, _ := gitOutput(wt, "rev-parse", "HEAD")
	if got.State != threads.Ready || got.Reason != "" || got.Head != head {
		t.Fatalf("after a finished turn: %+v, want ready at %s", got, head)
	}
}

func TestAThreadStopAfterABlockStillRecordsTheTurn(t *testing.T) {
	wt, worker, common := startedThread(t)
	finishThread(t, wt, worker, common)
	stopIn(t, wt, true)
	if got := threadState(t, common); got.State != threads.Ready {
		t.Fatalf("a Stop with stop_hook_active left %q", got.State)
	}
}

func TestAThreadWithUnverifiedHighRiskWorkIsNotReady(t *testing.T) {
	wt, worker, common := startedThread(t)
	finishThread(t, wt, worker, common)
	if err := os.WriteFile(filepath.Join(wt, "lock.go"), []byte("package x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, wt, "add", "lock.go")
	gitIn(t, wt, "commit", "-q", "-m", "feat: lock", "-m", "Risk: item 4 (a lock)")
	head := shortRef(t, wt, "HEAD")
	ev := filepath.Join(common, "bushi", "evidence", "feat-x-2-two", head)
	if err := os.MkdirAll(ev, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ev, "pr-block.md"), []byte("Proven: lock.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stopIn(t, wt, false)
	got := threadState(t, common)
	if got.State != threads.Waiting || !strings.Contains(got.Reason, "unverified") || strings.Contains(got.Reason, "evidence") {
		t.Fatalf("with an unverified item 4 commit: %+v", got)
	}
}

func TestAPromptOnScreenBlocksTheThreadWithItsMessage(t *testing.T) {
	wt, _, common := startedThread(t)
	runHook(t, Notification, map[string]any{"session_id": "s1", "cwd": wt, "notification_type": "idle_prompt", "message": "Claude is waiting for your input"})
	if got := threadState(t, common); got.State != threads.Starting {
		t.Fatalf("an idle notice changed the thread to %q", got.State)
	}
	runHook(t, Notification, map[string]any{"session_id": "s1", "cwd": wt, "notification_type": "permission_prompt", "message": "Claude needs your permission to use Bash"})
	if got := threadState(t, common); got.State != threads.Blocked || got.Reason != "Claude needs your permission to use Bash" {
		t.Fatalf("after a permission prompt: %+v", got)
	}
	runPrompt(t, map[string]any{"session_id": "s1", "cwd": wt, "prompt": "go on"})
	runHook(t, Notification, map[string]any{"session_id": "s1", "cwd": wt, "notification_type": "elicitation_dialog", "message": "Pick one"})
	if got := threadState(t, common); got.State != threads.Blocked || got.Reason != "Pick one" {
		t.Fatalf("after a question dialog: %+v", got)
	}
	runPrompt(t, map[string]any{"session_id": "s1", "cwd": wt, "prompt": "go on"})
	for _, kind := range []string{"auth_success", "", "PERMISSION_PROMPT"} {
		runHook(t, Notification, map[string]any{"session_id": "s1", "cwd": wt, "notification_type": kind, "message": "m"})
		if got := threadState(t, common); got.State != threads.Working {
			t.Fatalf("notification %q changed the thread: %+v", kind, got)
		}
	}
}

func TestAStopOutsideARecordedThreadWritesNoState(t *testing.T) {
	wt, _, _ := threadWorktree(t, "2 two T2", true)
	stopIn(t, wt, false)
	runPrompt(t, map[string]any{"session_id": "s1", "cwd": wt, "prompt": "go on"})
	c, err := threads.CommonDir(wt)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := threads.List(c); err != nil || len(got) != 0 {
		t.Fatalf("threads recorded without thread start: %v, %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(c, "bushi", "threads")); !os.IsNotExist(err) {
		out, _ := exec.Command("ls", "-R", filepath.Join(c, "bushi", "threads")).Output()
		t.Fatalf("threads folder created: %s", out)
	}
}
