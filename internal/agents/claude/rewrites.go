package claude

import (
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/pavp/bushi/internal/taskdoc"
)

// rewrites finds the commit of ref's own history since from that holds a commit a rebase or amend left behind (see
// isRewrite); ref's patch-ids are computed once, on the first lookup.
type rewrites struct {
	root, ref, from string
	own             map[string][]string
}

// find returns ref's own commit holding the change of the first of shas that one holds, or "" when none does.
func (w *rewrites) find(shas ...string) string {
	w.load()
	ids := patchIDs(w.root, shas)
	for _, sha := range shas {
		if id, ok := ids[sha]; ok {
			for _, own := range w.own[id] {
				if isRewrite(w.root, sha, own) {
					return own
				}
			}
		}
	}
	return ""
}

// holdsAll reports whether ref's own commits hold every one of shas, at least one; a commit without a patch-id
// is not held.
func (w *rewrites) holdsAll(shas []string) bool {
	return len(shas) > 0 && !slices.ContainsFunc(shas, func(sha string) bool { return w.find(sha) == "" })
}

func (w *rewrites) load() {
	if w.own == nil {
		w.own = map[string][]string{}
		out, _ := gitOutput(w.root, append([]string{"rev-list"}, ownCommits(w.root, w.from, w.ref)...)...)
		commits := strings.Fields(out)
		ids := patchIDs(w.root, commits)
		for _, sha := range commits {
			if id, ok := ids[sha]; ok {
				w.own[id] = append(w.own[id], sha)
			}
		}
	}
}

// isRewrite reports whether two commits with one patch-id are the same change and not the same lines changed in two
// places, which a patch-id without context cannot tell: they share author and time, or one replays as the other.
func isRewrite(root, a, b string) bool {
	key := func(sha string) string {
		k, _ := gitOutput(root, "log", "-1", "--format=%ae %at", sha)
		return k
	}
	return a == b || key(a) != "" && key(a) == key(b) || replays(root, a+"^", a, b+"^", b)
}

// replays reports whether what changed from base to head, put on top of onto, gives the very files of result. git
// before 2.40 cannot tell, and neither can a change that conflicts there: both count as another change.
func replays(root, base, head, onto, result string) bool {
	tree, err := gitOutput(root, "merge-tree", "--write-tree", "--merge-base="+base, onto, head)
	want, err2 := gitOutput(root, "rev-parse", "--verify", "--quiet", result+"^{tree}")
	return err == nil && err2 == nil && tree == want
}

// carry marks as covered each of ref's own commits (own: their git log arguments) not covered yet that is a rewrite
// of one of moved, the commits of passing verdicts whose head ref's history no longer holds, after a rebase or
// amend; it returns the commits it marks and ref's own commits among moved, newest first. A rewrite has the patch-id
// of a moved commit, and one moved commit covers one of them, the oldest with its author and time first, then one it
// replays as (see isRewrite). A commit without a patch-id never matches.
func carry(root string, own, moved []string, covered map[string]bool) []string {
	if len(moved) == 0 {
		return nil
	}
	out, err := gitOutput(root, append([]string{"rev-list", "--topo-order"}, own...)...)
	if err != nil {
		return nil
	}
	commits := strings.Fields(out)
	moving, marked := map[string]bool{}, map[string]bool{}
	for _, sha := range moved {
		moving[sha] = true
	}
	if slices.ContainsFunc(commits, func(sha string) bool { return !covered[sha] }) {
		both := slices.Concat(moved, commits)
		ids, keys := patchIDs(root, both), commitKeys(root, both)
		free := map[string]map[string]bool{}
		for _, sha := range moved {
			if id := ids[sha]; id != "" {
				if free[id] == nil {
					free[id] = map[string]bool{}
				}
				free[id][keys[sha]] = true
			}
		}
		for _, sha := range slices.Backward(commits) {
			if passed := free[ids[sha]]; passed[keys[sha]] {
				delete(passed, keys[sha])
				marked[sha] = !covered[sha]
			}
		}
		for _, sha := range slices.Backward(commits) {
			passed := free[ids[sha]]
			if covered[sha] || marked[sha] || len(passed) == 0 {
				continue
			}
			for _, p := range moved {
				if ids[p] == ids[sha] && passed[keys[p]] && replays(root, p+"^", p, sha+"^", sha) {
					delete(passed, keys[p])
					marked[sha] = true
					break
				}
			}
		}
	}
	var carried []string
	for _, sha := range commits {
		// A cherry-pick onto the original's parent within the same second is the original commit, so ref holds a
		// moved commit itself, already covered, while the head of its verdict stays off ref.
		if moving[sha] || marked[sha] {
			covered[sha] = true
			carried = append(carried, sha)
		}
	}
	return carried
}

// namePassed sets, on each of commits, the commit of passed it rewrites: one with its author and time that ref left
// behind and whose change ref no longer holds, each naming one, first those that share a subject, since two commits
// can be made in the same second.
func namePassed(root string, commits []riskCommit, passed []passedCommit, inRef *history, w *rewrites) {
	var left []string
	for _, p := range passed {
		if !p.blocked && !inRef.holds(p.sha) {
			left = append(left, p.sha)
		}
	}
	if len(commits) == 0 || len(left) == 0 {
		return
	}
	out, _ := gitInput(root, strings.Join(left, "\n")+"\n", "log", "--stdin", "--no-walk=unsorted", "--format=%H%x09%h%x09%ae%x09%at%x09%s")
	named := map[string]bool{}
	for _, sameSubject := range []bool{true, false} {
		for i := range commits {
			c := &commits[i]
			for _, line := range slices.Backward(strings.Split(out, "\n")) {
				f := strings.SplitN(line, "\t", 5)
				if c.was != "" || len(f) != 5 || named[f[0]] || sameSubject != (f[4] == c.subject) {
					continue
				}
				if at, _ := strconv.ParseInt(f[3], 10, 64); commitKey(f[2], at) == c.key && w.find(f[0]) == "" {
					c.was, named[f[0]] = f[1], true
				}
			}
		}
	}
}

// commitKeys returns the commitKey of each of shas, which a rebase or amend keeps.
func commitKeys(root string, shas []string) map[string]string {
	keys := map[string]string{}
	out, _ := gitInput(root, strings.Join(shas, "\n")+"\n", "log", "--stdin", "--no-walk=unsorted", "--format=%H%x09%ae%x09%at")
	for _, line := range strings.Split(out, "\n") {
		if f := strings.Split(line, "\t"); len(f) == 3 {
			at, _ := strconv.ParseInt(f[2], 10, 64)
			keys[f[0]] = commitKey(f[1], at)
		}
	}
	return keys
}

// maxContentDepth bounds how many passed contents one after another sameContent follows: a squash of a branch that
// already held a squash. contentsKept bounds the commits it compares on each side, since each is a diff to read.
const (
	maxContentDepth = 3
	contentsKept    = 100
)

// passedCommit is a commit of a passing verdict's range, whose head is head, or the head of a blocked one.
type passedCommit struct {
	sha, head string
	blocked   bool
}

// sameContent returns the newest commit of ref from oldest on whose whole change since start is the whole change
// since the default branch of one of passed, or "" when none is: a squash, a split or a reorder of passed commits. The
// one it equals must give the same files on start, must not be on the default branch already, where its change since
// that branch would read backwards, and must have had nothing pending itself, a teammate's commit included. The
// newest verdict on a content decides, so a later block on it wins.
func sameContent(root string, st verifierState, ref, start, oldest string, passed []passedCommit, depth int) string {
	out, err := gitOutput(root, "rev-list", "--topo-order", "--ancestry-path", fmt.Sprintf("--max-count=%d", contentsKept), oldest+".."+ref)
	if start == "" || err != nil || len(passed) == 0 {
		return ""
	}
	mine := append(strings.Fields(out), oldest)
	names := map[string]string{}
	for _, sha := range mine {
		names[sha] = start + ".." + sha
	}
	def := taskdoc.BranchRef(root, taskdoc.DefaultBranch(root))
	bases := map[string]string{}
	for _, p := range passed {
		if names[p.sha] != "" {
			continue
		}
		if _, known := bases[p.head]; !known {
			bases[p.head], _ = gitOutput(root, "merge-base", p.head, def)
		}
		if bases[p.head] != "" {
			names[p.sha] = bases[p.head] + ".." + p.sha
		}
	}
	ids := patchIDs(root, slices.Collect(maps.Values(names)))
	for _, sha := range mine {
		for _, p := range slices.Backward(passed) {
			base := bases[p.head]
			if id := ids[names[sha]]; p.sha == sha || id == "" || ids[names[p.sha]] != id || base == p.sha ||
				!isAncestor(root, base, p.sha) || !isAncestor(root, start, sha) || !replays(root, base, p.sha, start, sha) {
				continue
			}
			if p.blocked {
				break
			}
			if _, pending, blocker := unverifiedAt(root, st, p.sha, false, depth+1); len(pending) == 0 && blocker == "" {
				return sha
			}
		}
	}
	return ""
}

// sameChange returns the one of shas that rewrites sha, or "" when none does.
func sameChange(root string, shas []string, sha string) string {
	ids := patchIDs(root, append(slices.Clone(shas), sha))
	for _, s := range shas {
		if id := ids[s]; id != "" && id == ids[sha] && isRewrite(root, sha, s) {
			return s
		}
	}
	return ""
}

// verdictCommits lists the non-merge commits of v's range, newest first; a verdict without a base names only its head.
func verdictCommits(root string, v verdict) []string {
	if v.Base == "" {
		return []string{v.Head}
	}
	out, _ := gitOutput(root, "rev-list", "--no-merges", v.Base+".."+v.Head)
	return strings.Fields(out)
}

// commitsAbove lists the commits from start, left out, up to head, or start alone when head is start: a pass on the
// blocked commit itself needs that one.
func commitsAbove(root, start, head string) []string {
	if above := verdictCommits(root, verdict{Base: start, Head: head}); len(above) > 0 {
		return above
	}
	return []string{start}
}
