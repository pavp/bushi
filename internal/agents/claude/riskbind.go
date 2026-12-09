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

// binding is one declaration to store for a commit that landed; amend says it rewrote prev.
type binding struct {
	amend bool
	prev  string
	decl  risk.Declaration
}

// closeCommand ends the pending entries the Bash command with tool_use_id id opened and settles the
// declarations of every worktree it may have committed in: the one it ran in and those its commits name.
func closeCommand(command, cwd, id string) {
	dirs := []string{cwd}
	for _, c := range commitCalls(command, cwd) {
		dirs = append(dirs, c.dir)
	}
	seen := map[string]bool{}
	for _, dir := range dirs {
		gitDir, err := gitOutput(dir, "rev-parse", "--absolute-git-dir")
		if err != nil || seen[gitDir] {
			continue
		}
		seen[gitDir] = true
		if id != "" {
			_ = closeRisk(dir, gitDir, id)
		}
		_ = settleRisk(dir)
	}
}

// closeRisk ends the open entries of command id in one worktree at HEAD's reflog length now. An empty id
// closes nothing, and an entry whose post hook never runs, as after a failed command, stays open and
// over-declares.
func closeRisk(dir, gitDir, id string) error {
	path := risk.PendingPath(gitDir)
	ps, err := risk.LoadPending(path)
	if err != nil || !slices.ContainsFunc(ps, func(p risk.Pending) bool { return p.ID == id && p.Until == 0 }) {
		return err
	}
	return risk.ClosePending(path, id, len(headReflog(gitDir)))
}

// settleRisk binds the pending declarations of dir's worktree to the commits that landed in their windows, in
// the store under the git common dir. A pending entry covers the commit at reflog index i when Since <= i and
// it is open or i < Until; a commit takes the union of the items of every entry covering it, and each reflog
// index is bound once, up to the watermark kept beside the pending file. The bindings are computed under the
// pending file's lock, which is released before the store is written, so that no store lock is taken while
// it is held; a crash before the watermark moves rebinds the same union. A closed entry is dropped once the
// watermark reaches its end.
func settleRisk(dir string) error {
	gitDir, err := gitOutput(dir, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return nil
	}
	pendingPath := risk.PendingPath(gitDir)
	if pending, err := risk.LoadPending(pendingPath); err != nil || len(pending) == 0 {
		return err
	}
	common, err := commonDir(dir)
	if err != nil {
		return err
	}
	storePath := risk.StorePath(common)
	var (
		binds []binding
		n     int
		reset bool
	)
	err = risk.ViewPending(pendingPath, func(pending []risk.Pending, bound int) error {
		entries := headReflog(gitDir)
		n = len(entries)
		// An expired reflog is shorter than the position it was bound up to, or than an entry's Since: bind again
		// from the start.
		if bound > n || slices.ContainsFunc(pending, func(p risk.Pending) bool { return p.Since > n }) {
			bound, reset = 0, true
		}
		stored, err := risk.Load(storePath)
		if err != nil {
			return err
		}
		binds, err = bindings(dir, entries, pending, bound, stored)
		return err
	})
	if err != nil {
		return err
	}
	for _, b := range binds {
		if b.amend {
			err = risk.Amend(storePath, b.prev, b.decl)
		} else {
			err = risk.Record(storePath, b.decl)
		}
		if err != nil {
			return err
		}
	}
	return risk.MarkBound(pendingPath, n, reset)
}

// bindings computes what to store for the commit entries of the reflog from index from on. A commit no
// entry covers binds nothing; one whose covering entries are all none binds none; one whose union is empty
// while a covering entry is undeclared binds nothing, since it may be that command's. An amend replaces the
// declaration of the commit it rewrote only when exactly one declared entry covers it; otherwise it keeps the
// union with that commit's items, and when it binds nothing it carries them to the new commit. An index
// bound before keeps what it has.
func bindings(dir string, entries []headMove, pending []risk.Pending, from int, stored []risk.Declaration) ([]binding, error) {
	computed := map[string]risk.Declaration{}
	itemsOf := func(sha string) ([]int, bool) {
		if d, ok := computed[sha]; ok {
			return d.Items, true
		}
		for _, d := range stored {
			if d.SHA == sha {
				return d.Items, true
			}
		}
		return nil, false
	}
	var out []binding
	for i := from; i < len(entries); i++ {
		e := entries[i]
		if !strings.HasPrefix(e.subject, "commit") {
			continue
		}
		var union, only []int
		declared, undeclared := 0, false
		for _, p := range pending {
			since := p.Since
			// An expired reflog is shorter than the entry's position: it covers everything left.
			if since > len(entries) {
				since = 0
			}
			if since > i || p.Until != 0 && i >= p.Until {
				continue
			}
			if p.Undeclared {
				undeclared = true
				continue
			}
			declared++
			only = p.Items
			union = mergeItems(union, p.Items)
		}
		amend := strings.HasPrefix(e.subject, "commit (amend)")
		var prev []int
		var prevFound bool
		if amend {
			prev, prevFound = itemsOf(e.prev)
		}
		var items []int
		switch {
		case declared > 0 && (len(union) > 0 || !undeclared):
			items = union
			if amend && declared == 1 {
				items = only
			} else if amend {
				items = mergeItems(union, prev)
			}
		case amend && prevFound:
			items = prev
		default:
			continue
		}
		own, _ := itemsOf(e.sha)
		d, err := landedDeclaration(dir, e.sha)
		if err != nil {
			return nil, err
		}
		d.Items = mergeItems(items, own)
		computed[e.sha] = d
		out = append(out, binding{amend, e.prev, d})
	}
	return out, nil
}

// mergeItems returns the sorted union of two item lists.
func mergeItems(a, b []int) []int {
	out := slices.Concat(a, b)
	slices.Sort(out)
	return slices.Compact(out)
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
