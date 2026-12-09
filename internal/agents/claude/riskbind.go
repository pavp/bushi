package claude

import (
	"fmt"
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
// store under the git common dir, and drops each pending entry once all its commits are bound. An entry whose
// commits have not landed stays. Nothing is bound for a commit no pending entry names, so a scratch commit
// records nothing.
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
	entries := headReflog(dir)

	type claim struct {
		items []int
		n     int
	}
	claims := map[int]*claim{}
	var done []risk.Pending
	for _, p := range pending {
		landed := landedCommits(entries, p)
		for _, i := range landed {
			c := claims[i]
			if c == nil {
				c = &claim{}
				claims[i] = c
			}
			c.items = unionItems(c.items, p.Items)
			c.n++
		}
		if len(landed) >= p.Commits {
			done = append(done, p)
		}
	}
	if len(claims) == 0 && len(done) == 0 {
		return nil
	}

	storePath := risk.StorePath(common)
	stored, err := risk.Load(storePath)
	if err != nil {
		return err
	}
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
		d.Items = claims[i].items
		// Several pending declarations claim this commit: none can be told from the others, so it keeps
		// theirs and what its key already holds.
		if claims[i].n > 1 {
			prior, _ := risk.Lookup(stored, d.Email, d.Time)
			d.Items = unionItems(d.Items, prior)
		}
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

// landedCommits returns the indexes of the commit entries p's command made: the first whose previous HEAD is
// p's parent, then the one after it, up to p.Commits.
func landedCommits(entries []headMove, p risk.Pending) []int {
	var landed []int
	cur := p.Parent
	for i, e := range entries {
		if len(landed) == p.Commits {
			break
		}
		if e.prev == cur && strings.HasPrefix(e.subject, "commit") {
			landed = append(landed, i)
			cur = e.sha
		}
	}
	return landed
}

// headReflog reads HEAD's reflog oldest first. A repository without one, an unborn HEAD, has no entries.
func headReflog(dir string) []headMove {
	out, err := gitOutput(dir, "reflog", "show", "--format=%H%x09%gs", "HEAD")
	if err != nil || out == "" {
		return nil
	}
	lines := strings.Split(out, "\n")
	slices.Reverse(lines)
	entries := make([]headMove, 0, len(lines))
	prev := ""
	for _, line := range lines {
		sha, subject, _ := strings.Cut(line, "\t")
		e := headMove{prev: prev, sha: sha, subject: subject}
		if strings.HasPrefix(subject, "commit (initial)") {
			e.prev = unbornHead
		}
		entries = append(entries, e)
		prev = sha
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

func unionItems(a, b []int) []int {
	for _, i := range b {
		if !slices.Contains(a, i) {
			a = append(a, i)
		}
	}
	slices.Sort(a)
	return a
}
