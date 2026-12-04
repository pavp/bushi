package main

import (
	"bytes"
	"os/exec"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/threads"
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
	for _, args := range [][]string{{"thread"}, {"thread", "start"}, {"thread", "start", "two"}, {"thread", "start", "0"}, {"thread", "stop"}} {
		var out, errOut bytes.Buffer
		if code := run(args, &out, &errOut); code != 2 || !strings.Contains(errOut.String(), "bushi thread") {
			t.Errorf("%v: exit %d, %q", args, code, errOut.String())
		}
	}
}
