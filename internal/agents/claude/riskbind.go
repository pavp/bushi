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
// store under the git common dir, and drops each pending entry once all its commits are bound. An entry whose
// commits have not landed stays, unless a newer entry exists: commands run one after another, so the older one
// is over, and the commits it made lie between its position in HEAD's reflog and the newer one's. Nothing is
// bound for a commit no pending entry names, so a scratch commit records nothing.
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
	for k, p := range pending {
		end := len(entries)
		if k+1 < len(pending) {
			end = pending[k+1].Since
		}
		landed := landedCommits(entries, p, end)
		for _, i := range landed {
			claims[i] = p.Items
		}
		if len(landed) >= p.Commits || k+1 < len(pending) {
			done = append(done, p)
		}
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

// landedCommits returns the indexes of the commit entries p's command made, among those from p.Since up to
// end: the first whose previous HEAD is p's parent, then the one after it, up to p.Commits.
func landedCommits(entries []headMove, p risk.Pending, end int) []int {
	var landed []int
	cur := p.Parent
	for i := p.Since; i < min(end, len(entries)) && len(landed) < p.Commits; i++ {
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
