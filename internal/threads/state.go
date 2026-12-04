// Package threads keeps the state file of each thread: a Bushi session building some of a plan's slices in its
// own worktree. The files live in the git common directory, so the coordinator and every thread read the same ones.
package threads

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/pavp/bushi/internal/atomicfile"
)

// The states a thread goes through; a cleaned thread has no file.
const (
	Starting = "starting" // launched, no hook seen yet
	Working  = "working"  // a turn is running
	Waiting  = "waiting"  // the turn ended and the thread is not ready; Reason says why
	Blocked  = "blocked"  // a prompt on screen waits for the user; Reason says which
	Ready    = "ready"    // the slices are done at Head
	Failed   = "failed"   // the terminal is gone or errored
)

var known = map[string]bool{Starting: true, Working: true, Waiting: true, Blocked: true, Ready: true, Failed: true}

// State is one thread's record.
type State struct {
	Version        int       `json:"version"`
	Task           string    `json:"task"`
	Thread         int       `json:"thread"`
	Slices         []int     `json:"slices"`
	Branches       []string  `json:"branches"`
	Worktree       string    `json:"worktree"`
	Document       string    `json:"document"`
	ParentDocument string    `json:"parent_document"`
	Base           string    `json:"base"`
	Adapter        string    `json:"adapter,omitempty"`
	Handle         string    `json:"handle,omitempty"`
	Session        string    `json:"session,omitempty"`
	State          string    `json:"state"`
	Reason         string    `json:"reason,omitempty"`
	Head           string    `json:"head,omitempty"`
	Updated        time.Time `json:"updated"`
}

// CommonDir returns the absolute git common directory of the repository dir belongs to, the same for every worktree.
func CommonDir(dir string) (string, error) {
	out, err := exec.Command("git", "-C", dir, "rev-parse", "--path-format=absolute", "--git-common-dir").Output()
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(out)), nil
}

func root(common string) string { return filepath.Join(common, "bushi", "threads") }

// path refuses a task name that would leave the threads folder: it comes from a task document's front matter.
func path(common, task string, thread int) (string, error) {
	if task == "" || task == "." || task == ".." || strings.ContainsAny(task, "/\\") {
		return "", fmt.Errorf("threads: invalid task name %q", task)
	}
	if thread < 1 {
		return "", fmt.Errorf("threads: invalid thread number %d", thread)
	}
	return filepath.Join(root(common), task, strconv.Itoa(thread)+".json"), nil
}

// lock guards every thread file with one lock beside the folder, so removing a thread leaves no lock file behind.
func lock(common string) (func(), error) { return atomicfile.Lock(root(common)) }

func read(file string) (State, error) {
	var s State
	data, err := os.ReadFile(file)
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal(data, &s); err != nil {
		return s, fmt.Errorf("threads: %s: %w", file, err)
	}
	return s, nil
}

// StateVersion 2 records thread k as the k-th set of threads:; version 1 recorded it as substack k, and
// an update keeps a file's version so such a record is never read under the new meaning.
const StateVersion = 2

func save(file string, s State) error {
	if !known[s.State] {
		return fmt.Errorf("threads: unknown state %q", s.State)
	}
	s.Updated = time.Now().UTC()
	data, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	_, err = atomicfile.Write(file, append(data, '\n'), 0o644)
	return err
}

// Create records a new thread as starting; it never overwrites a thread already recorded.
func Create(common string, s State) error {
	file, err := path(common, s.Task, s.Thread)
	if err != nil {
		return err
	}
	unlock, err := lock(common)
	if err != nil {
		return err
	}
	defer unlock()
	if _, err := os.Stat(file); err == nil {
		return fmt.Errorf("threads: thread %d of %s is already recorded", s.Thread, s.Task)
	}
	s.State, s.Reason, s.Version = Starting, "", StateVersion
	return save(file, s)
}

// Read returns a recorded thread; a thread never recorded gives an error os.IsNotExist reports.
func Read(common, task string, thread int) (State, error) {
	file, err := path(common, task, thread)
	if err != nil {
		return State{}, err
	}
	return read(file)
}

// Update changes a recorded thread under the lock; it never creates one.
func Update(common, task string, thread int, change func(*State)) error {
	file, err := path(common, task, thread)
	if err != nil {
		return err
	}
	unlock, err := lock(common)
	if err != nil {
		return err
	}
	defer unlock()
	s, err := read(file)
	if err != nil {
		return err
	}
	change(&s)
	s.Task, s.Thread = task, thread
	return save(file, s)
}

// Set records a recorded thread's state and the reason for it.
func Set(common, task string, thread int, state, reason string) error {
	return Update(common, task, thread, func(s *State) { s.State, s.Reason = state, reason })
}

// List returns every recorded thread, by task and then thread number.
func List(common string) ([]State, error) {
	files, err := filepath.Glob(filepath.Join(root(common), "*", "*.json"))
	if err != nil {
		return nil, err
	}
	var out []State
	for _, f := range files {
		s, err := read(f)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return nil, err
		}
		out = append(out, s)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Task != out[j].Task {
			return out[i].Task < out[j].Task
		}
		return out[i].Thread < out[j].Thread
	})
	return out, nil
}

// Remove drops a thread's record, and its task's folder once empty.
func Remove(common, task string, thread int) error {
	file, err := path(common, task, thread)
	if err != nil {
		return err
	}
	unlock, err := lock(common)
	if err != nil {
		return err
	}
	defer unlock()
	if err := os.Remove(file); err != nil {
		return err
	}
	_ = os.Remove(filepath.Dir(file))
	return nil
}
