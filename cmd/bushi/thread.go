package main

import (
	"fmt"
	"io"
	"os/exec"
	"strconv"
	"strings"
	"time"

	"github.com/pavp/bushi/internal/agents/claude"
	"github.com/pavp/bushi/internal/threads"
	"github.com/pavp/bushi/internal/threads/adapter"
)

var threadAdapter = func() adapter.Adapter { return adapter.NewHC() }

func runThread(args []string, stdout, stderr io.Writer) int {
	switch {
	case len(args) == 2 && args[0] == "start":
		k, err := strconv.Atoi(args[1])
		if err != nil || k < 1 {
			fmt.Fprintf(stderr, "bushi thread start: %q is not a thread set number\n", args[1])
			return 2
		}
		return runThreadStart(k, stdout, stderr)
	case len(args) == 1 && args[0] == "status":
		return runThreadStatus(stdout, stderr)
	case len(args) >= 1 && args[0] == "wait":
		secs := 100
		if len(args) == 3 && args[1] == "--timeout" {
			n, err := strconv.Atoi(args[2])
			if err != nil || n < 1 {
				fmt.Fprintf(stderr, "bushi thread wait: --timeout takes a number of seconds, not %q\n", args[2])
				return 2
			}
			secs = n
		} else if len(args) != 1 {
			fmt.Fprintf(stderr, "bushi thread wait: usage: bushi thread wait [--timeout <seconds>]\n")
			return 2
		}
		return runThreadWait(time.Duration(secs)*time.Second, stdout, stderr)
	case len(args) == 2 && args[0] == "clean":
		k, err := strconv.Atoi(args[1])
		if err != nil || k < 1 {
			fmt.Fprintf(stderr, "bushi thread clean: %q is not a thread number\n", args[1])
			return 2
		}
		return runThreadClean(k, stdout, stderr)
	}
	fmt.Fprintf(stderr, "bushi thread: unknown subcommand; use thread start <k>, status, wait [--timeout <s>] or clean <k>\n")
	return 2
}

func runThreadStart(k int, stdout, stderr io.Writer) int {
	res, err := claude.StartThread(repoRoot(), k, threadAdapter())
	for _, n := range res.Notes {
		fmt.Fprintf(stderr, "bushi thread start: %s\n", n)
	}
	if err != nil {
		fmt.Fprintf(stderr, "bushi thread start: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "thread %d: branch %s in %s, terminal %s\n", k, res.Branch, res.Worktree, res.Handle)
	if len(res.Copied) > 0 {
		fmt.Fprintf(stdout, "copied: %s\n", strings.Join(res.Copied, ", "))
	}
	if res.Blocked != "" {
		fmt.Fprintf(stdout, "thread %d waits on a dialog in its tab, now shown: answer it there, then run bushi thread start %d again to send its brief\n", k, k)
	}
	return 0
}

func runThreadStatus(stdout, stderr io.Writer) int {
	common, err := threads.CommonDir(repoRoot())
	if err != nil {
		fmt.Fprintf(stderr, "bushi thread status: %v\n", err)
		return 1
	}
	all, err := threads.List(common)
	if err != nil {
		fmt.Fprintf(stderr, "bushi thread status: %v\n", err)
		return 1
	}
	if len(all) == 0 {
		fmt.Fprintln(stdout, "no threads recorded")
		return 0
	}
	for _, s := range all {
		state := s.State
		if s.Reason != "" {
			state += " (" + s.Reason + ")"
		}
		// ready holds only for the commit the Stop hook checked.
		if s.State == threads.Ready {
			if head, err := exec.Command("git", "-C", s.Worktree, "rev-parse", "HEAD").Output(); err != nil || strings.TrimSpace(string(head)) != s.Head {
				state = "ready no longer: the worktree moved since"
			}
		}
		fmt.Fprintf(stdout, "%s thread %d: %s; branch %s, terminal %s, worktree %s\n", s.Task, s.Thread, state, strings.Join(s.Branches, " "), s.Handle, s.Worktree)
	}
	return 0
}

func runThreadWait(timeout time.Duration, stdout, stderr io.Writer) int {
	res, err := claude.WaitThreads(repoRoot(), timeout, threadAdapter())
	if err != nil {
		fmt.Fprintf(stderr, "bushi thread wait: %v\n", err)
		return 1
	}
	for _, n := range res.News {
		state := n.State
		if n.Reason != "" {
			state += " (" + n.Reason + ")"
		}
		fmt.Fprintf(stdout, "thread %d: %s; now %s\n", n.Thread, n.Kind, state)
		if n.Kind == "blocked" {
			fmt.Fprintf(stdout, "thread %d waits on a prompt in its tab, now shown: the user answers it there\n", n.Thread)
		}
		for _, note := range n.Notes {
			fmt.Fprintf(stderr, "bushi thread wait: thread %d: %s\n", n.Thread, note)
		}
	}
	switch {
	case res.Kind == "message":
		fmt.Fprintln(stdout, "a message reached this terminal; read it, then run bushi thread wait again")
	case res.Kind == "timeout":
		fmt.Fprintf(stdout, "no news in %d seconds; run bushi thread wait again\n", int(timeout.Seconds()))
	case len(res.News) == 0:
		fmt.Fprintln(stdout, "no news from the recorded threads; run bushi thread wait again")
	}
	return 0
}

func runThreadClean(k int, stdout, stderr io.Writer) int {
	res, err := claude.CleanThread(repoRoot(), k, threadAdapter())
	if err != nil {
		fmt.Fprintf(stderr, "bushi thread clean: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "thread %d cleaned: worktree %s removed\n", k, res.Worktree)
	if res.Archived != "" {
		fmt.Fprintf(stdout, "document archived to %s\n", res.Archived)
	}
	if len(res.Deleted) > 0 {
		fmt.Fprintf(stdout, "branches deleted: %s\n", strings.Join(res.Deleted, ", "))
	}
	if len(res.Kept) > 0 {
		fmt.Fprintf(stdout, "branches kept, not merged into the current branch: %s\n", strings.Join(res.Kept, ", "))
	}
	return 0
}
