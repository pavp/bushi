package claude

import (
	"cmp"
	"slices"
	"strings"
)

// rewrites finds, by patch-id, the commit of ref's own history since from that holds a commit a rebase or amend
// left behind; ref's patch-ids are computed once, on the first lookup.
type rewrites struct {
	root, ref, from string
	own             map[string]string
}

// find returns ref's own commit holding the change of the first of shas that one holds, or "" when none does.
func (w *rewrites) find(shas ...string) string {
	w.load()
	ids := patchIDs(w.root, shas)
	for _, sha := range shas {
		if id, ok := ids[sha]; ok && w.own[id] != "" {
			return w.own[id]
		}
	}
	return ""
}

// holdsAll reports whether ref's own commits hold every one of shas, at least one; a commit without a patch-id
// is not held.
func (w *rewrites) holdsAll(shas []string) bool {
	w.load()
	ids := patchIDs(w.root, shas)
	for _, sha := range shas {
		if id, ok := ids[sha]; !ok || w.own[id] == "" {
			return false
		}
	}
	return len(shas) > 0
}

func (w *rewrites) load() {
	if w.own == nil {
		w.own = map[string]string{}
		out, _ := gitOutput(w.root, append([]string{"rev-list"}, ownCommits(w.root, w.from, w.ref)...)...)
		commits := strings.Fields(out)
		ids := patchIDs(w.root, commits)
		for i := len(commits) - 1; i >= 0; i-- {
			if id, ok := ids[commits[i]]; ok {
				w.own[id] = commits[i]
			}
		}
	}
}

// carry marks as covered each of ref's own commits (own: their git log arguments) not covered yet whose patch-id is
// that of one of moved, the commits of passing verdicts whose head ref's history no longer holds, after a rebase or
// amend; it returns the newest commit it marks, or "" when it marks none. A commit without a patch-id never matches.
func carry(root string, own, moved []string, covered map[string]bool) string {
	if len(moved) == 0 {
		return ""
	}
	out, err := gitOutput(root, append([]string{"rev-list", "--topo-order"}, own...)...)
	if err != nil {
		return ""
	}
	commits := slices.DeleteFunc(strings.Fields(out), func(sha string) bool { return covered[sha] })
	if len(commits) == 0 {
		return ""
	}
	ids := patchIDs(root, slices.Concat(moved, commits))
	verified := map[string]bool{}
	for _, sha := range moved {
		if id, ok := ids[sha]; ok {
			verified[id] = true
		}
	}
	newest := ""
	for _, sha := range commits {
		if id, ok := ids[sha]; ok && verified[id] {
			covered[sha] = true
			newest = cmp.Or(newest, sha)
		}
	}
	return newest
}

// verdictCommits lists the non-merge commits of v's range, newest first; a verdict without a base names only its head.
func verdictCommits(root string, v verdict) []string {
	if v.Base == "" {
		return []string{v.Head}
	}
	out, _ := gitOutput(root, "rev-list", "--no-merges", v.Base+".."+v.Head)
	return strings.Fields(out)
}
