package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pavp/bushi/internal/threads"
	"github.com/pavp/bushi/internal/threads/adapter"
)

func TestThreadStatusListsRecordedThreadsAndVoidsAStaleReady(t *testing.T) {
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "-q"}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "init"}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	t.Chdir(dir)
	var out, errOut bytes.Buffer
	if code := run([]string{"thread", "status"}, &out, &errOut); code != 0 || out.String() != "no threads recorded\n" {
		t.Fatalf("empty status: %d %q %q", code, out.String(), errOut.String())
	}
	common, err := threads.CommonDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	head, _ := exec.Command("git", "-C", dir, "rev-parse", "HEAD").Output()
	for k, st := range map[int]string{1: threads.Waiting, 2: threads.Ready, 3: threads.Ready} {
		if err := threads.Create(common, threads.State{Task: "x", Thread: k, Branches: []string{"feat/x-" + string(rune('0'+k)) + "-a"}, Worktree: dir, Handle: "t" + string(rune('0'+k))}); err != nil {
			t.Fatal(err)
		}
		h := strings.TrimSpace(string(head))
		if k == 3 {
			h = "0000000"
		}
		if err := threads.Update(common, "x", k, func(s *threads.State) {
			s.State, s.Head = st, h
			if st == threads.Waiting {
				s.Reason = "tasks left: T2"
			}
		}); err != nil {
			t.Fatal(err)
		}
	}
	out.Reset()
	if code := run([]string{"thread", "status"}, &out, &errOut); code != 0 {
		t.Fatalf("status exit %d: %s", code, errOut.String())
	}
	want := "x thread 1: waiting (tasks left: T2); branch feat/x-1-a, terminal t1, worktree " + dir + "\n" +
		"x thread 2: ready; branch feat/x-2-a, terminal t2, worktree " + dir + "\n" +
		"x thread 3: ready no longer: the worktree moved since; branch feat/x-3-a, terminal t3, worktree " + dir + "\n"
	if out.String() != want {
		t.Fatalf("status:\n%s\nwant:\n%s", out.String(), want)
	}
}

func TestThreadCommandsRefuseBadArguments(t *testing.T) {
	for _, args := range [][]string{{"thread"}, {"thread", "start"}, {"thread", "start", "two"}, {"thread", "start", "0"}, {"thread", "stop"},
		{"thread", "wait", "--timeout"}, {"thread", "wait", "--timeout", "0"}, {"thread", "wait", "now"}, {"thread", "clean"}, {"thread", "clean", "x"}} {
		var out, errOut bytes.Buffer
		if code := run(args, &out, &errOut); code != 2 || !strings.Contains(errOut.String(), "bushi thread") {
			t.Errorf("%v: exit %d, %q", args, code, errOut.String())
		}
	}
}

type cliAdapter struct {
	events  []adapter.Event
	cleaned []string
}

func (c *cliAdapter) Name() string                               { return "fake" }
func (c *cliAdapter) Detect() bool                               { return true }
func (c *cliAdapter) WorktreeDir(string, string) (string, error) { return "", nil }
func (c *cliAdapter) Launch(adapter.Spec) (adapter.Started, error) {
	return adapter.Started{}, nil
}
func (c *cliAdapter) Wake([]string, time.Duration) ([]adapter.Event, error) { return c.events, nil }
func (c *cliAdapter) Send(string, string) error                             { return nil }
func (c *cliAdapter) Focus(string) error                                    { return nil }
func (c *cliAdapter) Clean(h string) error                                  { c.cleaned = append(c.cleaned, h); return nil }

func TestThreadWaitAndCleanReportWhatTheyDid(t *testing.T) {
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "-q", "-b", "feat/x"}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "init"}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	if err := os.MkdirAll(filepath.Join(dir, ".bushi", "tasks"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".bushi", "tasks", "x.md"), []byte("---\ntask: x\nbranch: feat/x\n---\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	common, err := threads.CommonDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	gone := filepath.Join(t.TempDir(), "gone")
	if err := threads.Create(common, threads.State{Task: "x", Thread: 1, Worktree: gone, Handle: "t1"}); err != nil {
		t.Fatal(err)
	}
	fake := &cliAdapter{}
	old := threadAdapter
	threadAdapter = func() adapter.Adapter { return fake }
	t.Cleanup(func() { threadAdapter = old })
	cases := []struct {
		events []adapter.Event
		want   string
	}{
		{[]adapter.Event{{Handle: "t1", Kind: "blocked"}}, "thread 1: blocked; now blocked (prompt)\nthread 1 waits on a prompt in its tab, now shown: the user answers it there\n"},
		{[]adapter.Event{{Kind: "timeout"}}, "no news in 3 seconds; run bushi thread wait again\n"},
		{[]adapter.Event{{Kind: "message"}}, "a message reached this terminal; read it, then run bushi thread wait again\n"},
	}
	for _, c := range cases {
		fake.events = c.events
		var out, errOut bytes.Buffer
		if code := run([]string{"thread", "wait", "--timeout", "3"}, &out, &errOut); code != 0 || out.String() != c.want {
			t.Fatalf("wait = %d %q %q, want %q", code, out.String(), errOut.String(), c.want)
		}
	}
	var out, errOut bytes.Buffer
	if code := run([]string{"thread", "clean", "2"}, &out, &errOut); code != 1 || !strings.Contains(errOut.String(), "bushi thread clean: thread 2 of x is not recorded") {
		t.Fatalf("clean 2 = %d %q", code, errOut.String())
	}
	out.Reset()
	if code := run([]string{"thread", "clean", "1"}, &out, &errOut); code != 0 || out.String() != "thread 1 cleaned: worktree "+gone+" removed\n" || strings.Join(fake.cleaned, " ") != "t1" {
		t.Fatalf("clean 1 = %d %q %q, cleaned %v", code, out.String(), errOut.String(), fake.cleaned)
	}
	if all, _ := threads.List(common); len(all) != 0 {
		t.Fatalf("threads left: %+v", all)
	}
}
