package taskdoc

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

var (
	ErrOnBase = errors.New("the current branch is the base branch; create the feature branch first (git switch -c <branch>), then run bushi task new")
	ErrExists = errors.New("a task document with this name already exists; reuse it for the same feature, or pick another name")
	ErrName   = errors.New("a task name is lowercase letters, digits and hyphens, as in export-csv")
	ErrUnborn = errors.New("the current branch has no commit yet (a new repository or an orphan branch): make the first commit on the base branch (for example git commit --allow-empty -m \"chore: initial commit\"), create the feature branch (git switch -c <branch>), then run bushi task new")
)

// ErrArchived is returned wrapped, with the archive folder it found.
var ErrArchived = errors.New("a task with this name was archived, and an archived name is not reused; pick another name for the new task (its branch is free)")

var taskName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

type NewOptions struct {
	Repo, Name, Test, BudgetSource, Today string
	Budget                                int
}

// New writes the unfilled task document for the current branch and excludes .bushi/ from git.
func New(o NewOptions) (string, error) {
	if !taskName.MatchString(o.Name) {
		return "", ErrName
	}
	if _, err := git(o.Repo, "rev-parse", "--verify", "--quiet", "HEAD"); err != nil {
		return "", ErrUnborn
	}
	branch, err := git(o.Repo, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return "", err
	}
	base := DefaultBranch(o.Repo)
	if branch == base {
		return "", ErrOnBase
	}
	baseCommit, err := git(o.Repo, "merge-base", "--", "HEAD", base)
	if err != nil {
		if baseCommit, err = git(o.Repo, "rev-parse", "HEAD"); err != nil {
			return "", err
		}
	}
	if fi, err := os.Stat(filepath.Join(o.Repo, Dir, "archive", o.Name)); err == nil && fi.IsDir() {
		return "", fmt.Errorf("%w: .bushi/tasks/archive/%s/ exists", ErrArchived, o.Name)
	}
	path := filepath.Join(o.Repo, Dir, o.Name+".md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return "", err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if errors.Is(err, os.ErrExist) {
		return "", ErrExists
	}
	if err != nil {
		return "", err
	}
	_, werr := f.WriteString(Scaffold{
		Name: o.Name, Branch: branch, Base: base, BaseCommit: baseCommit[:min(7, len(baseCommit))],
		Test: o.Test, Created: o.Today, Budget: strconv.Itoa(o.Budget), BudgetSource: o.BudgetSource,
	}.Render())
	if err := errors.Join(werr, f.Close()); err != nil {
		return "", err
	}
	if src, err := os.ReadFile(path); err == nil {
		_ = Backup(o.Repo, path, src)
	}
	return path, EnsureExcluded(o.Repo)
}

// DefaultBranchGit runs DefaultBranch's read-only git queries; a caller that memoizes git answers for one call
// replaces it.
var DefaultBranchGit = git

// DefaultBranch is origin's HEAD branch, else main or master, else "main".
func DefaultBranch(repo string) string {
	if ref, err := DefaultBranchGit(repo, "symbolic-ref", "--short", "refs/remotes/origin/HEAD"); err == nil {
		return strings.TrimPrefix(ref, "origin/")
	}
	for _, b := range []string{"main", "master"} {
		if _, err := DefaultBranchGit(repo, "rev-parse", "--verify", "--quiet", "refs/heads/"+b); err == nil {
			return b
		}
	}
	return "main"
}

var sliceSuffix = regexp.MustCompile(`^-\d+-`)

// Owns reports whether a document for feature branch also covers current: the branch itself or a chain slice branch, <feature>-<n>-<slug>.
func Owns(feature, current string) bool {
	rest, ok := strings.CutPrefix(current, feature)
	return feature != "" && ok && (rest == "" || sliceSuffix.MatchString(rest))
}

func git(repo string, args ...string) (string, error) {
	out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return strings.TrimSpace(string(out)), nil
}
