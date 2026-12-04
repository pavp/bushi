package claude

import (
	"errors"
	"fmt"
	"time"

	"github.com/pavp/bushi/internal/threads"
	"github.com/pavp/bushi/internal/threads/adapter"
)

// ThreadNews is a thread's news from a wait: Kind is what the adapter saw, State and Reason the record after it.
type ThreadNews struct {
	Thread              int
	Kind, State, Reason string
	Notes               []string
}

// ThreadWait is what WaitThreads saw: news per thread, or, in Kind, a message to the coordinator or a timeout.
type ThreadWait struct {
	Kind string
	News []ThreadNews
}

// WaitThreads waits up to timeout for news from the recorded threads of the task cwd's branch owns. A thread
// whose terminal ended or errored is recorded failed, unless it was ready; a thread on a prompt is recorded
// blocked and its tab is shown, never answered.
func WaitThreads(cwd string, timeout time.Duration, a adapter.Adapter) (ThreadWait, error) {
	var res ThreadWait
	if !a.Detect() {
		return res, errors.New("bushi thread wait runs only inside a Herdr terminal with hc on PATH")
	}
	c, err := findCoordinator(cwd)
	if err != nil {
		return res, err
	}
	all, err := threads.List(c.common)
	if err != nil {
		return res, err
	}
	byHandle := map[string]threads.State{}
	var handles []string
	for _, s := range all {
		if s.Task == c.task && s.Handle != "" && s.State != threads.Failed {
			byHandle[s.Handle] = s
			handles = append(handles, s.Handle)
		}
	}
	if len(handles) == 0 {
		return res, fmt.Errorf("no running thread of %s to wait on", c.task)
	}
	events, err := a.Wake(handles, timeout)
	if err != nil {
		return res, err
	}
	for _, e := range events {
		if e.Handle == "" {
			res.Kind = e.Kind
			continue
		}
		s, ok := byHandle[e.Handle]
		if !ok {
			continue
		}
		n := ThreadNews{Thread: s.Thread, Kind: e.Kind}
		switch {
		case (e.Kind == "gone" || e.Kind == "error") && s.State != threads.Ready:
			reason := "its terminal exited"
			if e.Kind == "error" {
				reason = "its terminal reported an error"
			}
			err = threads.Set(c.common, c.task, s.Thread, threads.Failed, reason)
		case e.Kind == "blocked":
			// The Notification hook may already have written which prompt; keep its reason.
			if s.State != threads.Blocked {
				err = threads.Set(c.common, c.task, s.Thread, threads.Blocked, "prompt")
			}
			if ferr := a.Focus(s.Handle); ferr != nil {
				n.Notes = append(n.Notes, "tab not focused: "+ferr.Error())
			}
		}
		if err != nil {
			return res, err
		}
		cur, err := threads.Read(c.common, c.task, s.Thread)
		if err != nil {
			return res, err
		}
		n.State, n.Reason = cur.State, cur.Reason
		res.News = append(res.News, n)
	}
	return res, nil
}
