package claude

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/threads"
)

func TestThreadCleanRemovesARecordedThreadAndKeepsUnmergedWork(t *testing.T) {
	repo, f := twoThreads(t)
	s1, _ := recorded(t, repo, 1)
	s2, _ := recorded(t, repo, 2)
	if err := os.WriteFile(filepath.Join(s1.Worktree, "a.txt"), []byte("a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitC(t, s1.Worktree, "add", "a.txt")
	gitC(t, s1.Worktree, "commit", "-q", "-m", "a")
	setState(t, repo, 1, threads.Ready, "")
	setState(t, repo, 2, threads.Waiting, "tasks left: T2")
	keys := map[string]string{"coordinator": realPath(s1.ParentDocument), "thread 1": realPath(s1.Document), "thread 2": realPath(s2.Document)}
	for who, key := range keys {
		if _, ok := gateEntries(t, repo)[key]; !ok {
			t.Fatalf("%s has no plan-gate entry before clean", who)
		}
	}
	for _, k := range []int{1, 2} {
		got, err := CleanThread(repo, k, f)
		if err != nil {
			t.Fatal(err)
		}
		want := filepath.Join(repo, ".bushi", "tasks", "archive", "x-thread-"+string(rune('0'+k))+".md")
		if src, err := os.ReadFile(want); realPath(got.Archived) != realPath(want) || err != nil || !strings.Contains(string(src), "thread: "+string(rune('0'+k))) {
			t.Fatalf("thread %d archived to %q: %v", k, got.Archived, err)
		}
		if k == 1 && (len(got.Deleted) != 0 || strings.Join(got.Kept, " ") != "feat/x-1-one") {
			t.Fatalf("thread 1 branches: deleted %v kept %v", got.Deleted, got.Kept)
		}
		if k == 2 && (strings.Join(got.Deleted, " ") != "feat/x-2-two" || len(got.Kept) != 0) {
			t.Fatalf("thread 2 branches: deleted %v kept %v", got.Deleted, got.Kept)
		}
		if _, err := recorded(t, repo, k); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("thread %d state still there: %v", k, err)
		}
	}
	for _, wt := range []string{s1.Worktree, s2.Worktree} {
		if _, err := os.Stat(wt); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("worktree %s still there: %v", wt, err)
		}
	}
	if list, _ := gitOutput(repo, "worktree", "list"); strings.Contains(list, "feat-x-") {
		t.Fatalf("worktree list:\n%s", list)
	}
	if b, _ := gitOutput(repo, "branch", "--list", "feat/x-1-one"); b == "" {
		t.Fatal("unmerged branch feat/x-1-one deleted")
	}
	if strings.Join(f.cleaned, " ") != "t1 t2" {
		t.Fatalf("cleaned %v", f.cleaned)
	}
	st := gateEntries(t, repo)
	_, coord := st[keys["coordinator"]]
	_, one := st[keys["thread 1"]]
	_, two := st[keys["thread 2"]]
	if !coord || one || two {
		t.Fatalf("plan-gate after clean: %+v", st)
	}
}

func TestThreadCleanRefusesWithoutRemovingAnything(t *testing.T) {
	repo, f := twoThreads(t)
	s1, _ := recorded(t, repo, 1)
	setState(t, repo, 2, threads.Waiting, "")
	if err := os.WriteFile(filepath.Join(s1.Worktree, "new.go"), []byte("package x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s2, _ := recorded(t, repo, 2)
	if err := os.WriteFile(filepath.Join(s2.Worktree, "new.go"), []byte("package x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		k    int
		want string
	}{
		{1, "thread 1 of x is starting"},
		{2, "thread 2 of x has uncommitted changes"},
		{3, "thread 3 of x is not recorded"},
	}
	for _, c := range cases {
		if _, err := CleanThread(repo, c.k, f); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Fatalf("clean %d: %v, want %q", c.k, err, c.want)
		}
	}
	setState(t, repo, 1, threads.Working, "")
	if _, err := CleanThread(repo, 1, f); err == nil || !strings.Contains(err.Error(), "is working") {
		t.Fatalf("clean working: %v", err)
	}
	f.off = true
	if _, err := CleanThread(repo, 1, f); err == nil || !strings.Contains(err.Error(), "only inside a Herdr terminal") {
		t.Fatalf("no Herdr: %v", err)
	}
	for _, k := range []int{1, 2} {
		s, err := recorded(t, repo, k)
		if _, serr := os.Stat(s.Worktree); err != nil || serr != nil {
			t.Fatalf("thread %d removed: %v %v", k, err, serr)
		}
	}
	if f.cleaned != nil {
		t.Fatalf("cleaned %v", f.cleaned)
	}
	if _, err := os.Stat(filepath.Join(repo, ".bushi", "tasks", "archive")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("archive written: %v", err)
	}
}
