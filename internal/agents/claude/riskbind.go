package claude

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/pavp/bushi/internal/risk"
)

// headMove is one move of HEAD, as its reflog records it: Prev is where HEAD was before it.
type headMove struct {
	prev, sha, subject string
}

// settleRisk binds the pending declarations of dir's worktree to the commits their commands landed, in the
// store under the git common dir, and drops each pending entry once all its commits are bound. Entries
// pre-checked at the same reflog position share a window and are settled together. A window whose commits
// have not all landed stays, unless a newer window exists: commands run one after another, so the older one
// is over, and the commits it made lie between its position in HEAD's reflog and the newer one's. Nothing is
// bound for a commit no pending entry names, so a scratch commit records nothing, nor for an undeclared one.
func settleRisk(dir string) error {
	gitDir, err := gitOutput(dir, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return nil
	}
	pendingPath := risk.PendingPath(gitDir)
	pending, err := risk.LoadPending(pendingPath)
	if err != nil || len(pending) == 0 {
		return err
	}
	common, err := commonDir(dir)
	if err != nil {
		return err
	}
	entries := headReflog(gitDir)

	claims := map[int][]int{}
	var done []risk.Pending
	for k := 0; k < len(pending); {
		n := k + 1
		for n < len(pending) && pending[n].Parent == pending[k].Parent && pending[n].Since == pending[k].Since {
			n++
		}
		group, end := pending[k:n], len(entries)
		if n < len(pending) {
			end = pending[n].Since
		}
		complete := bindWindow(claims, entries, group, end)
		if complete || n < len(pending) {
			done = append(done, group...)
		}
		k = n
	}
	if len(claims) == 0 && len(done) == 0 {
		return nil
	}

	storePath := risk.StorePath(common)
	order := make([]int, 0, len(claims))
	for i := range claims {
		order = append(order, i)
	}
	slices.Sort(order)
	decls := make([]risk.Declaration, len(order))
	for k, i := range order {
		d, err := landedDeclaration(dir, entries[i].sha)
		if err != nil {
			return err
		}
		d.Items = claims[i]
		decls[k] = d
	}
	for k, i := range order {
		if strings.HasPrefix(entries[i].subject, "commit (amend)") {
			err = risk.Amend(storePath, entries[i].prev, decls[k])
		} else {
			err = risk.Record(storePath, decls[k])
		}
		if err != nil {
			return err
		}
	}
	return risk.RemovePending(pendingPath, done...)
}

// bindWindow claims the items of the commits that landed in one window, entries pre-checked together, and
// reports whether all their commands' commits landed. The commands cannot be told apart, and an older one may
// never commit, so every landed commit takes the union of the declared items, complete or not. An undeclared
// entry adds nothing; a window whose declared entries all say none and that holds an undeclared one claims
// nothing, since its commit may be the undeclared command's.
func bindWindow(claims map[int][]int, entries []headMove, group []risk.Pending, end int) bool {
	total := 0
	var items []int
	declared, undeclared := false, false
	for _, p := range group {
		total += p.Commits
		if p.Undeclared {
			undeclared = true
			continue
		}
		declared = true
		for _, i := range p.Items {
			if !slices.Contains(items, i) {
				items = append(items, i)
			}
		}
	}
	slices.Sort(items)
	landed := landedCommits(entries, group[0].Parent, group[0].Since, total, end)
	if declared && (len(items) > 0 || !undeclared) {
		for _, i := range landed {
			claims[i] = items
		}
	}
	return len(landed) >= total
}

// landedCommits returns the indexes of the commit entries a command made, among those from since up to end:
// the first whose previous HEAD is parent, then the one after it, up to count.
func landedCommits(entries []headMove, parent string, since, count, end int) []int {
	var landed []int
	cur := parent
	for i := since; i < min(end, len(entries)) && len(landed) < count; i++ {
		if e := entries[i]; e.prev == cur && strings.HasPrefix(e.subject, "commit") {
			landed = append(landed, i)
			cur = e.sha
		}
	}
	return landed
}

// headReflog reads HEAD's reflog under gitDir, oldest first, from its file: git cannot show it while HEAD is
// unborn, as on an orphan branch, and the position Pending.Since counts must exist then too. A repository
// without a reflog has no entries.
func headReflog(gitDir string) []headMove {
	b, err := os.ReadFile(filepath.Join(gitDir, "logs", "HEAD"))
	if err != nil {
		return nil
	}
	var entries []headMove
	for _, line := range strings.Split(string(b), "\n") {
		meta, subject, _ := strings.Cut(line, "\t")
		fields := strings.Fields(meta)
		if len(fields) < 2 {
			continue
		}
		prev := fields[0]
		if strings.Trim(prev, "0") == "" {
			prev = unbornHead
		}
		entries = append(entries, headMove{prev: prev, sha: fields[1], subject: subject})
	}
	return entries
}

func landedDeclaration(dir, sha string) (risk.Declaration, error) {
	out, err := gitOutput(dir, "log", "-1", "--format=%ae %at", sha)
	if err != nil {
		return risk.Declaration{}, err
	}
	email, at, ok := strings.Cut(out, " ")
	when, perr := strconv.ParseInt(at, 10, 64)
	if !ok || perr != nil {
		return risk.Declaration{}, fmt.Errorf("commit %s: author %q is not an email and a time", sha, out)
	}
	return risk.Declaration{Email: email, Time: when, SHA: sha}, nil
}
