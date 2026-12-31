// Package reviewed keeps, per repository, which code a review has covered, uncommitted work included, and tells
// where the next review starts.
package reviewed

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/pavp/bushi/internal/atomicfile"
	"github.com/pavp/bushi/internal/taskdoc"
)

// maxReviews is how many reviews the store keeps: recording one past it drops the oldest.
const maxReviews = 50

// review is one reviewed state of the code. Tree recognises it in any later commit that holds the same files.
// Commit may be a snapshot of uncommitted work, which no branch's history holds.
type review struct {
	Tree   string `json:"tree"`
	Commit string `json:"commit"`
	// replayed marks the code of another review moved onto a later base, which is never stored.
	replayed bool
}

type store struct {
	Reviews []review `json:"reviews"`
}

// Range is what the next review covers. Head is the current code: the current commit or, with uncommitted
// work, a snapshot of it. Known says a recorded review already covers Head.
type Range struct {
	Base, Head string
	Known      bool
}

// Next returns what no recorded review covers of the repository at root.
func Next(root string) (Range, error) {
	file, err := storePath(root)
	if err != nil {
		return Range{}, err
	}
	s, err := load(file)
	if err != nil {
		return Range{}, err
	}
	head, tree, err := snapshot(root)
	if err != nil {
		return Range{}, err
	}
	fork, sure, err := forkPoint(root, s, head)
	if err != nil {
		return Range{}, err
	}
	s = withReplays(root, s, fork)
	known := slices.ContainsFunc(s.Reviews, func(r review) bool { return r.Tree == tree })
	if !known && !sure && fork == head {
		return Range{}, errors.New("cannot tell which commits of the default branch are new, with no copy of origin's and no recorded review")
	}
	base, _, err := start(root, s, fork, head)
	return Range{base, head, known}, err
}

// Mark records that a review covered base to head, any commit or a snapshot Next returned, or to the current code
// when head is empty. It refuses a range that starts after code no review has covered, since the next review would
// skip that code.
func Mark(root, base, head string) error {
	file, err := storePath(root)
	if err != nil {
		return err
	}
	if base, err = commitOf(root, base); err != nil {
		return err
	}
	var r review
	if head == "" {
		r.Commit, r.Tree, err = snapshot(root)
	} else if r.Commit, err = commitOf(root, head); err == nil {
		r.Tree, err = git(root, nil, "rev-parse", r.Commit+"^{tree}")
	}
	if err != nil {
		return err
	}
	unlock, err := atomicfile.Lock(file)
	if err != nil {
		return err
	}
	defer unlock()
	s, err := load(file)
	if err != nil {
		return err
	}
	fork, _, err := forkPoint(root, s, r.Commit)
	if err != nil {
		return err
	}
	from, inHistory, err := start(root, withReplays(root, s, fork), fork, r.Commit)
	if err != nil {
		return err
	}
	if !isAncestor(root, base, from) && !isAncestor(root, base, inHistory) {
		return fmt.Errorf("no review has covered the code between %s and %s: nothing recorded", from, base)
	}
	s.Reviews = append(slices.DeleteFunc(s.Reviews, func(o review) bool { return o == r }), r)
	s.Reviews = s.Reviews[max(0, len(s.Reviews)-maxReviews):]
	b, err := json.MarshalIndent(s, "", "  ")
	if err != nil {
		return err
	}
	_, err = atomicfile.Write(file, append(b, '\n'), 0o644)
	return err
}

// withReplays adds to s, for each review of code that leaves the default branch before fork, that code moved onto fork,
// as a rebase or a merge of the default branch moves it. One that conflicts there is left out: solving the conflict
// writes code no review has seen. So is one that fork already holds, which would call a branch without changes reviewed.
func withReplays(root string, s store, fork string) store {
	held, err := git(root, nil, "rev-parse", fork+"^{tree}")
	if err != nil {
		return s
	}
	all := slices.Clone(s.Reviews)
	for _, r := range s.Reviews {
		if isAncestor(root, fork, r.Commit) {
			continue
		}
		// It fails on a conflict, on a snapshot git pruned and before git 2.38, which has no --write-tree.
		tree, err := git(root, nil, "merge-tree", "--write-tree", fork, r.Commit)
		if err != nil || tree == held {
			continue
		}
		if commit, err := unnamedCommit(root, tree, fork, "Reviewed code on a later base"); err == nil {
			all = append(all, review{Tree: tree, Commit: commit, replayed: true})
		}
	}
	return store{all}
}

// start is where the review of tip, a commit or a snapshot, begins: the reviewed code that tip differs least from,
// else fork. inHistory is the last commit of tip's history whose code is reviewed, else fork: all before it is covered
// too, and a replayed start does not descend from it.
func start(root string, s store, fork, tip string) (best, inHistory string, err error) {
	log, err := git(root, nil, "log", "--format=%H %T", fork+".."+tip)
	if err != nil {
		return "", "", err
	}
	from := fork
	for _, line := range strings.Split(log, "\n") {
		commit, tree, _ := strings.Cut(line, " ")
		if slices.ContainsFunc(s.Reviews, func(r review) bool { return tree != "" && r.Tree == tree }) {
			from = commit
			break
		}
	}
	least, err := changedLines(root, from, tip)
	if err != nil {
		return "", "", err
	}
	// Reviewed code outside tip's history was uncommitted, or was amended, and tip may build on it or be a sibling:
	// it does when the change since then is smaller. Any choice is safe, since the review shows all that differs.
	best = from
	for _, r := range slices.Backward(s.Reviews) {
		parent := r.Commit + "^"
		// git prunes an old snapshot, and then these fail. Replayed code starts at fork, also when from is later.
		if !r.replayed && !isAncestor(root, from, parent) || !isAncestor(root, parent, tip) {
			continue
		}
		if n, err := changedLines(root, r.Commit, tip); err == nil && n < least {
			best, least = r.Commit, n
		}
	}
	return best, from, nil
}

// changedLines counts the lines two commits differ in; a binary file counts as two.
func changedLines(root, a, b string) (int, error) {
	out, err := git(root, nil, "diff", "--numstat", "--no-renames", a, b)
	if err != nil || out == "" {
		return 0, err
	}
	total := 0
	for _, line := range strings.Split(out, "\n") {
		for _, count := range strings.SplitN(line, "\t", 3)[:2] {
			n, err := strconv.Atoi(count)
			if err != nil {
				n = 1
			}
			total += n
		}
	}
	return total, nil
}

// forkPoint is where tip leaves the default branch, taking the later of its local and origin's copy. On that branch
// only origin's tells what is new; without one, the last review recorded there does, and with neither sure is false.
func forkPoint(root string, s store, tip string) (fork string, sure bool, err error) {
	name := taskdoc.DefaultBranch(root)
	if name == "" {
		return "", false, errors.New("the default branch is unknown: run " + taskdoc.DefaultBranchCure(root))
	}
	local, _ := git(root, nil, "merge-base", tip, "refs/heads/"+name)
	origin, _ := git(root, nil, "merge-base", tip, "refs/remotes/origin/"+name)
	onDefault := name == branch(root) && isAncestor(root, "HEAD", tip)
	switch {
	case local == "" && origin == "":
		return "", false, fmt.Errorf("the code shares no history with %s", name)
	case local == "" || origin != "" && (onDefault || isAncestor(root, local, origin)):
		return origin, true, nil
	case !onDefault:
		return local, true, nil
	}
	for _, r := range slices.Backward(s.Reviews) {
		for _, c := range []string{r.Commit, r.Commit + "^"} {
			if isAncestor(root, c, local) {
				fork, err := commitOf(root, c)
				return fork, true, err
			}
		}
	}
	return local, false, nil
}

func branch(root string) string {
	name, _ := git(root, nil, "symbolic-ref", "--quiet", "--short", "HEAD")
	return name
}

// snapshot returns a commit that holds the current code and its tree: the current commit, or one made from
// the uncommitted and new files, which no ref names. The index and the working tree stay as they are.
func snapshot(root string) (commit, tree string, err error) {
	head, err := commitOf(root, "HEAD")
	if err != nil {
		return "", "", err
	}
	index, err := git(root, nil, "rev-parse", "--path-format=absolute", "--git-path", "index")
	if err != nil {
		return "", "", err
	}
	scratch, err := os.MkdirTemp("", "bushi-reviewed-")
	if err != nil {
		return "", "", err
	}
	defer os.RemoveAll(scratch)
	copied := filepath.Join(scratch, "index")
	if b, err := os.ReadFile(index); err == nil {
		if err := os.WriteFile(copied, b, 0o600); err != nil {
			return "", "", err
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", "", err
	}
	env := []string{"GIT_INDEX_FILE=" + copied}
	if _, err := git(root, env, "add", "-A"); err != nil {
		return "", "", err
	}
	if tree, err = git(root, env, "write-tree"); err != nil {
		return "", "", err
	}
	if committed, err := git(root, nil, "rev-parse", "HEAD^{tree}"); err != nil || committed == tree {
		return head, tree, err
	}
	commit, err = unnamedCommit(root, tree, head, "Snapshot of uncommitted work")
	return commit, tree, err
}

// unnamedCommit makes a commit no ref names. A fixed author and date give the same code the same one every time.
func unnamedCommit(root, tree, parent, message string) (string, error) {
	who := []string{
		"GIT_AUTHOR_NAME=bushi", "GIT_AUTHOR_EMAIL=bushi@localhost", "GIT_AUTHOR_DATE=2000-01-01T00:00:00Z",
		"GIT_COMMITTER_NAME=bushi", "GIT_COMMITTER_EMAIL=bushi@localhost", "GIT_COMMITTER_DATE=2000-01-01T00:00:00Z",
	}
	return git(root, who, "commit-tree", tree, "-p", parent, "-m", message)
}

func storePath(root string) (string, error) {
	common, err := git(root, nil, "rev-parse", "--path-format=absolute", "--git-common-dir")
	return filepath.Join(common, "bushi", "reviewed.json"), err
}

func load(file string) (store, error) {
	var s store
	b, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	if err := json.Unmarshal(b, &s); err != nil {
		return s, fmt.Errorf("%s: %w", file, err)
	}
	return s, nil
}

func commitOf(root, ref string) (string, error) {
	sha, err := git(root, nil, "rev-parse", "--verify", "--quiet", "--end-of-options", ref+"^{commit}")
	if err != nil {
		return "", fmt.Errorf("%s names no commit", ref)
	}
	return sha, nil
}

func isAncestor(root, older, newer string) bool {
	_, err := git(root, nil, "merge-base", "--is-ancestor", older, newer)
	return err == nil
}

func git(root string, env []string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
	cmd.Env = append(os.Environ(), env...)
	out, err := cmd.Output()
	if exit := (*exec.ExitError)(nil); errors.As(err, &exit) && len(exit.Stderr) > 0 {
		err = fmt.Errorf("git %s: %s", args[0], strings.TrimSpace(string(exit.Stderr)))
	}
	return strings.TrimSpace(string(out)), err
}
