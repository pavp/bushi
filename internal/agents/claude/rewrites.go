package claude

import "strings"

// rewrites finds, by patch-id, the commit of ref's own history since from that holds a commit a rebase or amend
// left behind; ref's patch-ids are computed once, on the first lookup.
type rewrites struct {
	root, ref, from string
	own             map[string]string
}

// find returns ref's own commit holding the change of the first of shas that one holds, or "" when none does.
func (w *rewrites) find(shas ...string) string {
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
	ids := patchIDs(w.root, shas)
	for _, sha := range shas {
		if id, ok := ids[sha]; ok && w.own[id] != "" {
			return w.own[id]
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
