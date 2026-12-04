package claude

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/pavp/bushi/internal/threads"
)

func TestANotificationOutsideARecordedThreadWritesNothing(t *testing.T) {
	repo, _ := gateRepo(t, "")
	runHook(t, Notification, map[string]any{"session_id": "s1", "cwd": repo, "notification_type": "permission_prompt", "message": "m"})
	c, _ := threads.CommonDir(repo)
	for _, name := range []string{"threads", "threads.lock"} {
		if _, err := os.Stat(filepath.Join(c, "bushi", name)); !os.IsNotExist(err) {
			t.Fatalf("%s created outside a thread: %v", name, err)
		}
	}
	runHook(t, Notification, map[string]any{"session_id": "s1", "cwd": t.TempDir(), "notification_type": "permission_prompt", "message": "m"})
	wt, _, _ := threadWorktree(t, "2 two T2", true)
	common, _ := threads.CommonDir(wt)
	if err := threads.Create(common, threads.State{Task: "x", Thread: 2}); err != nil {
		t.Fatal(err)
	}
	runHook(t, Notification, map[string]any{"session_id": "s1", "cwd": wt, "notification_type": "permission_prompt", "message": "m"})
	runPrompt(t, map[string]any{"session_id": "s1", "cwd": wt, "prompt": "go"})
	stopIn(t, wt, false)
	if s, _ := threads.Read(common, "x", 2); s.State != threads.Starting {
		t.Fatalf("thread 2 changed by thread 1's session: %+v", s)
	}
	if _, err := threads.Read(common, "x", 1); !os.IsNotExist(err) {
		t.Fatalf("thread 1 created by its hooks: %v", err)
	}
}

func TestOnlyCurrentCommittedEvidenceOfEveryRecordedBranchMakesAThreadReady(t *testing.T) {
	wt, worker, common := startedThread(t)
	head := finishThread(t, wt, worker, common)
	ev := filepath.Join(common, "bushi", "evidence", "feat-x-2-two")
	waits := func(want string) {
		t.Helper()
		stopIn(t, wt, false)
		if got := threadState(t, common); got.State != threads.Waiting || !strings.Contains(got.Reason, want) {
			t.Fatalf("want waiting with %q: %+v", want, got)
		}
	}
	if err := os.Remove(filepath.Join(ev, head, "pr-block.md")); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(ev, head+"-uncommitted"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ev, head+"-uncommitted", "pr-block.md"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	waits("no evidence for feat/x-2-two")
	if err := os.WriteFile(filepath.Join(ev, head, "pr-block.md"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	stopIn(t, wt, false)
	if got := threadState(t, common); got.State != threads.Ready {
		t.Fatalf("want ready: %+v", got)
	}
	commitFile(t, wt, "three.go", "package x\n", "feat: three\n\nRisk: none")
	waits("no evidence for feat/x-2-two")
	if err := threads.Update(common, "x", 1, func(s *threads.State) { s.Branches = append(s.Branches, "feat/x-9-gone") }); err != nil {
		t.Fatal(err)
	}
	waits("no branch feat/x-9-gone")
}

func TestABlockedVerdictKeepsAThreadWaitingUntilAPass(t *testing.T) {
	withBushiConfig(t)
	wt, worker, common := startedThread(t)
	finishThread(t, wt, worker, common)
	commitFile(t, wt, "lock.go", "package x\n", "feat: lock\n\nRisk: item 4 (a lock)")
	head := shortRef(t, wt, "HEAD")
	ev := filepath.Join(common, "bushi", "evidence", "feat-x-2-two", head)
	if err := os.MkdirAll(ev, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ev, "pr-block.md"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	verifierReported(t, wt, "agent_1", "Verified: "+head+"\nVerdict: blocked")
	stopIn(t, wt, true)
	if got := threadState(t, common); got.State != threads.Waiting || !strings.Contains(got.Reason, "unverified or blocked") {
		t.Fatalf("blocked verdict: %+v", got)
	}
	verifierReported(t, wt, "agent_2", "Verified: "+head+"\nVerdict: pass")
	stopIn(t, wt, true)
	if got := threadState(t, common); got.State != threads.Ready {
		t.Fatalf("after a passing verdict: %+v", got)
	}
}

func TestAStopThatBlocksLeavesTheThreadWorking(t *testing.T) {
	withBushiConfig(t)
	wt, _, common := startedThread(t)
	runPrompt(t, map[string]any{"session_id": "s1", "cwd": wt, "prompt": "go"})
	for _, n := range []string{"a.go", "b.go", "c.go"} {
		commitFile(t, wt, n, "package x\n", "feat: "+n+"\n\nRisk: item 4 (lock)")
	}
	if out := runStop(t, map[string]any{"session_id": "s1", "cwd": wt, "last_assistant_message": "Done.\n\nRisk: item 4 (lock)"}); out.Decision != "block" {
		t.Fatalf("want the verifier bound to block, got %+v", out)
	}
	if got := threadState(t, common); got.State != threads.Working {
		t.Fatalf("a blocking Stop changed the thread: %+v", got)
	}
	stopIn(t, wt, true)
	if got := threadState(t, common); got.State != threads.Waiting {
		t.Fatalf("after the follow-up Stop: %+v", got)
	}
}

func TestConcurrentThreadHooksKeepEveryThreadAndField(t *testing.T) {
	wt, _, common := startedThread(t)
	if err := threads.Create(common, threads.State{Task: "x", Thread: 2, Branches: []string{"b2"}}); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := range 30 {
		wg.Add(3)
		go func() {
			defer wg.Done()
			runHook(t, Notification, map[string]any{"session_id": "s1", "cwd": wt, "notification_type": "permission_prompt", "message": fmt.Sprint("m", i)})
		}()
		go func() {
			defer wg.Done()
			if err := threads.Set(common, "x", 2, threads.Working, fmt.Sprint(i)); err != nil {
				t.Error(err)
			}
		}()
		go func() {
			defer wg.Done()
			if err := threads.Create(common, threads.State{Task: "y", Thread: i + 1}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if all, err := threads.List(common); err != nil || len(all) != 32 {
		t.Fatalf("List = %d threads, %v; want 32", len(all), err)
	}
	if s := threadState(t, common); s.State != threads.Blocked || len(s.Branches) != 1 {
		t.Fatalf("thread 1: %+v", s)
	}
	if s, _ := threads.Read(common, "x", 2); s.State != threads.Working || len(s.Branches) != 1 {
		t.Fatalf("thread 2: %+v", s)
	}
}
