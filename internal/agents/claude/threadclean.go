package claude

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/pavp/bushi/internal/threads"
	"github.com/pavp/bushi/internal/threads/adapter"
)

// ThreadClean is what CleanThread removed and kept.
type ThreadClean struct {
	Thread             int
	Worktree, Archived string
	Deleted, Kept      []string
}

// CleanThread removes thread k of the task cwd's branch owns, only when bushi thread start recorded it: its
// terminal, its worktree (refused while it has uncommitted changes or a turn runs), its branches already merged
// into the current branch, its plan-gate entry and its state file. Its task document is archived next to the
// coordinator's first.
func CleanThread(cwd string, k int, a adapter.Adapter) (ThreadClean, error) {
	res := ThreadClean{Thread: k}
	if !a.Detect() {
		return res, errors.New("bushi thread clean runs only inside a Herdr terminal with hc on PATH")
	}
	c, err := findCoordinator(cwd)
	if err != nil {
		return res, err
	}
	s, err := threads.Read(c.common, c.task, k)
	if errors.Is(err, os.ErrNotExist) {
		return res, fmt.Errorf("thread %d of %s is not recorded; bushi thread clean removes only threads bushi thread start recorded", k, c.task)
	} else if err != nil {
		return res, err
	}
	res.Worktree = s.Worktree
	if s.State == threads.Working || s.State == threads.Starting {
		return res, fmt.Errorf("thread %d of %s is %s; let its turn end, or stop it in its tab, then clean it", k, c.task, s.State)
	}
	_, statErr := os.Stat(s.Worktree)
	if statErr == nil {
		out, err := exec.Command("git", "-C", s.Worktree, "status", "--porcelain").Output()
		if err != nil {
			return res, fmt.Errorf("git status in %s: %w", s.Worktree, err)
		}
		if len(strings.TrimSpace(string(out))) > 0 {
			return res, fmt.Errorf("thread %d of %s has uncommitted changes in %s; commit or drop them there first", k, c.task, s.Worktree)
		}
	}
	if s.Handle != "" {
		if err := a.Clean(s.Handle); err != nil {
			return res, err
		}
	}
	if src, err := os.ReadFile(s.Document); err == nil {
		if res.Archived, err = archiveThreadDocument(filepath.Dir(c.parent), c.task, k, src); err != nil {
			return res, err
		}
	}
	// A thread's entry only: through a linked .bushi its path can name the coordinator's own.
	if realPath(s.Document) != realPath(c.parent) {
		dropPlanEntry(c.root, s.Document)
	}
	remove := []string{"-C", c.root, "worktree", "prune"}
	if statErr == nil {
		remove = []string{"-C", c.root, "worktree", "remove", s.Worktree}
	}
	if out, err := exec.Command("git", remove...).CombinedOutput(); err != nil {
		return res, fmt.Errorf("git worktree: %v: %s", err, strings.TrimSpace(string(out)))
	}
	for _, b := range s.Branches {
		if exec.Command("git", "-C", c.root, "rev-parse", "--verify", "--quiet", "refs/heads/"+b).Run() != nil {
			continue
		}
		if exec.Command("git", "-C", c.root, "branch", "-d", b).Run() == nil {
			res.Deleted = append(res.Deleted, b)
		} else {
			res.Kept = append(res.Kept, b)
		}
	}
	return res, threads.Remove(c.common, c.task, k)
}

// archiveThreadDocument keeps a cleaned thread's document as archive/<task>-thread-<k>.md under dir, never
// overwriting an earlier one.
func archiveThreadDocument(dir, task string, k int, src []byte) (string, error) {
	dir = filepath.Join(dir, "archive")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	for n := 1; ; n++ {
		name := fmt.Sprintf("%s-thread-%d.md", task, k)
		if n > 1 {
			name = fmt.Sprintf("%s-thread-%d-%d.md", task, k, n)
		}
		file := filepath.Join(dir, name)
		f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, os.ErrExist) {
			continue
		} else if err != nil {
			return "", err
		}
		_, err = f.Write(src)
		if cerr := f.Close(); err == nil {
			err = cerr
		}
		return file, err
	}
}
