package claude

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pavp/bushi/internal/taskdoc"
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
	if taskdoc.FrontmatterValue(c.src, "thread") != "" {
		return res, fmt.Errorf("%s is a thread's document; bushi thread clean runs in the coordinator's worktree", c.parent)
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
	feature := taskdoc.FrontmatterValue(c.src, "branch")
	for _, b := range s.Branches {
		if !threadBranch(feature, s.Slices, b) {
			return res, fmt.Errorf("thread %d of %s records branch %q, not one of its slice branches; left as it is", k, c.task, b)
		}
	}
	_, statErr := os.Stat(s.Worktree)
	if err := removableWorktree(c.root, s, statErr == nil); err != nil {
		return res, fmt.Errorf("thread %d of %s: %w; left as it is", k, c.task, err)
	}
	if statErr == nil {
		out, err := exec.Command("git", "-C", s.Worktree, "status", "--porcelain").Output()
		if err != nil {
			return res, fmt.Errorf("git status in %s: %w", s.Worktree, err)
		}
		if len(strings.TrimSpace(string(out))) > 0 {
			return res, fmt.Errorf("thread %d of %s has uncommitted changes in %s; commit or drop them there first", k, c.task, s.Worktree)
		}
	}
	// Resolved now: once the worktree is gone, a path through a link no longer resolves to the stored key.
	docKey := realPath(s.Document)
	if statErr != nil {
		if rel, err := filepath.Rel(s.Worktree, s.Document); err == nil {
			docKey = filepath.Join(realPath(filepath.Dir(s.Worktree)), filepath.Base(s.Worktree), rel)
		}
	}
	src, srcErr := os.ReadFile(s.Document)
	if s.Handle != "" {
		if err := a.Clean(s.Handle); err != nil {
			return res, err
		}
	}
	remove := []string{"-C", c.root, "worktree", "prune"}
	if statErr == nil {
		remove = []string{"-C", c.root, "worktree", "remove", s.Worktree}
	}
	if out, err := exec.Command("git", remove...).CombinedOutput(); err != nil {
		return res, fmt.Errorf("git worktree: %v: %s", err, strings.TrimSpace(string(out)))
	}
	if srcErr == nil {
		if res.Archived, err = archiveThreadDocument(filepath.Dir(c.parent), c.task, k, src); err != nil {
			return res, err
		}
	}
	// A thread's entry only: through a linked .bushi its path can name the coordinator's own.
	if docKey != realPath(c.parent) {
		dropPlanEntry(c.root, docKey)
	}
	for _, b := range s.Branches {
		if exec.Command("git", "-C", c.root, "rev-parse", "--verify", "--quiet", "refs/heads/"+b).Run() != nil {
			continue
		}
		// git branch -d also accepts a branch merged only into its upstream; merged here means into HEAD.
		if exec.Command("git", "-C", c.root, "merge-base", "--is-ancestor", b, "HEAD").Run() == nil &&
			exec.Command("git", "-C", c.root, "branch", "-D", b).Run() == nil {
			res.Deleted = append(res.Deleted, b)
		} else {
			res.Kept = append(res.Kept, b)
		}
	}
	return res, threads.Remove(c.common, c.task, k)
}

// threadBranch reports whether b is the branch of one of the thread's slices, <feature>-<n>-<name>.
func threadBranch(feature string, slices []int, b string) bool {
	for _, n := range slices {
		if strings.HasPrefix(b, fmt.Sprintf("%s-%d-", feature, n)) {
			return true
		}
	}
	return false
}

// removableWorktree refuses a recorded worktree git would not remove, or that is not a linked worktree on one of
// the thread's branches, before anything is closed or dropped. A worktree already gone needs no check.
func removableWorktree(root string, s threads.State, exists bool) error {
	out, err := exec.Command("git", "-C", root, "worktree", "list", "--porcelain").Output()
	if err != nil {
		return err
	}
	for i, block := range strings.Split(strings.TrimSpace(string(out)), "\n\n") {
		var path, branch string
		locked := false
		for _, line := range strings.Split(block, "\n") {
			switch {
			case strings.HasPrefix(line, "worktree "):
				path = strings.TrimPrefix(line, "worktree ")
			case strings.HasPrefix(line, "branch refs/heads/"):
				branch = strings.TrimPrefix(line, "branch refs/heads/")
			case line == "locked" || strings.HasPrefix(line, "locked "):
				locked = true
			}
		}
		if path != s.Worktree && realPath(path) != realPath(s.Worktree) {
			// git lists a worktree by its resolved path, which a deleted one, or one behind a dangling link, no
			// longer resolves to: a locked entry on a thread branch whose folder is gone too is taken for it. A
			// worktree that still exists is the user's, never the thread's.
			if _, err := os.Lstat(path); !exists && i > 0 && locked && slices.Contains(s.Branches, branch) && errors.Is(err, os.ErrNotExist) {
				return fmt.Errorf("worktree %s is locked; git worktree unlock it first", path)
			}
			continue
		}
		switch {
		case i == 0:
			return fmt.Errorf("%s is the main working tree", s.Worktree)
		case !slices.Contains(s.Branches, branch):
			return fmt.Errorf("worktree %s is on %q, not on one of the thread's branches", s.Worktree, branch)
		case locked:
			return fmt.Errorf("worktree %s is locked; git worktree unlock it first", s.Worktree)
		case exists && hasSubmodules(s.Worktree):
			return fmt.Errorf("worktree %s holds checked-out submodules, which git worktree remove refuses", s.Worktree)
		}
		return nil
	}
	if exists {
		return fmt.Errorf("%s is not a worktree of this repository", s.Worktree)
	}
	return nil
}

// hasSubmodules reports a checked-out submodule in the worktree, which makes git worktree remove fail.
func hasSubmodules(worktree string) bool {
	if modules, err := exec.Command("git", "-C", worktree, "rev-parse", "--path-format=absolute", "--git-path", "modules").Output(); err == nil {
		if _, err := os.Stat(strings.TrimSpace(string(modules))); err == nil {
			return true
		}
	}
	out, _ := exec.Command("git", "-C", worktree, "ls-files", "--stage", "-z").Output()
	for _, entry := range strings.Split(string(out), "\x00") {
		if mode, rest, ok := strings.Cut(entry, " "); ok && mode == "160000" {
			if _, path, ok := strings.Cut(rest, "\t"); ok {
				if _, err := os.Stat(filepath.Join(worktree, path, ".git")); err == nil {
					return true
				}
			}
		}
	}
	return false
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
