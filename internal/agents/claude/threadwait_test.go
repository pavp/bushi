package claude

import (
	"strings"
	"testing"
	"time"

	"github.com/pavp/bushi/internal/threads"
	"github.com/pavp/bushi/internal/threads/adapter"
)

// twoThreads starts both substacks of startRepo's plan, thread k on terminal "t<k>".
func twoThreads(t *testing.T) (string, *fakeAdapter) {
	t.Helper()
	repo, f := startRepo(t, true)
	for _, k := range []int{1, 2} {
		f.started.Handle = "t" + string(rune('0'+k))
		if _, err := StartThread(repo, k, f); err != nil {
			t.Fatal(err)
		}
	}
	return repo, f
}

func setState(t *testing.T, repo string, k int, state, reason string) {
	t.Helper()
	common, _ := threads.CommonDir(repo)
	if err := threads.Set(common, "x", k, state, reason); err != nil {
		t.Fatal(err)
	}
}

func TestThreadWaitRecordsEachThreadsNewsAndShowsABlockedTab(t *testing.T) {
	repo, f := twoThreads(t)
	f.events = []adapter.Event{{Handle: "t1", Kind: "blocked"}, {Handle: "t2", Kind: "gone"}, {Handle: "t7", Kind: "stopped"}}
	got, err := WaitThreads(repo, time.Second, f)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(f.waited, " ") != "t1 t2" || strings.Join(f.focused, " ") != "t1" || got.Kind != "" || len(got.News) != 2 {
		t.Fatalf("waited %v, focused %v, got %+v", f.waited, f.focused, got)
	}
	if n := got.News[0]; n.Thread != 1 || n.Kind != "blocked" || n.State != threads.Blocked || n.Reason != "prompt" {
		t.Fatalf("thread 1 news = %+v", n)
	}
	if n := got.News[1]; n.Thread != 2 || n.Kind != "gone" || n.State != threads.Failed || n.Reason != "its terminal exited" {
		t.Fatalf("thread 2 news = %+v", n)
	}
	if s, _ := recorded(t, repo, 2); s.State != threads.Failed {
		t.Fatalf("thread 2 state = %+v", s)
	}
	// A failed thread is not waited on again.
	f.events = nil
	if _, err := WaitThreads(repo, time.Second, f); err != nil || strings.Join(f.waited, " ") != "t1" {
		t.Fatalf("second wait on %v: %v", f.waited, err)
	}
}

func TestThreadWaitKeepsAHookReasonAReadyThreadAndReportsAMessage(t *testing.T) {
	repo, f := twoThreads(t)
	setState(t, repo, 1, threads.Blocked, "permission_prompt")
	setState(t, repo, 2, threads.Ready, "")
	f.events = []adapter.Event{{Handle: "t1", Kind: "blocked"}, {Handle: "t2", Kind: "gone"}}
	got, err := WaitThreads(repo, time.Second, f)
	if err != nil || got.News[0].Reason != "permission_prompt" || got.News[1].State != threads.Ready {
		t.Fatalf("got %+v, %v", got, err)
	}
	f.events = []adapter.Event{{Kind: "message"}}
	if got, err := WaitThreads(repo, time.Second, f); err != nil || got.Kind != "message" || len(got.News) != 0 {
		t.Fatalf("message wait = %+v, %v", got, err)
	}
}

func TestThreadWaitRefusesOutsideHerdrAndWithoutThreads(t *testing.T) {
	repo, f := startRepo(t, true)
	if _, err := WaitThreads(repo, time.Second, f); err == nil || !strings.Contains(err.Error(), "no running thread of x") {
		t.Fatalf("no threads: %v", err)
	}
	f.off = true
	if _, err := WaitThreads(repo, time.Second, f); err == nil || !strings.Contains(err.Error(), "only inside a Herdr terminal") {
		t.Fatalf("no Herdr: %v", err)
	}
	if f.waited != nil {
		t.Fatalf("waited on %v", f.waited)
	}
}
