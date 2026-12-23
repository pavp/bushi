package claude

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"

	"github.com/pavp/bushi/internal/agents"
	"github.com/pavp/bushi/internal/risk"
	"github.com/pavp/bushi/internal/taskdoc"
)

// headMove is one move of HEAD, as its reflog records it: Prev is where HEAD was before it.
type headMove struct {
	prev, sha, subject string
	// line is the whole reflog line, which pins a position in the reflog to its content.
	line string
}

// binding is one declaration to store for a commit that landed; amend says it rewrote prev.
type binding struct {
	amend bool
	prev  string
	decl  risk.Declaration
}

// riskWarned marks the warning line of a settle that failed, so a hook that settles more than once reports it once.
const riskWarned = "could not be bound"

// riskWarning words a failed settle for a hook's output: the pending entries stay as they were, so the next
// settle binds them.
func riskWarning(err error) string {
	return stamp("warning: the risk declarations of the commits %s (%v); they stay pending and the next hook that settles tries again", riskWarned, err)
}

// storedRisk is the declarations stored for a repository, as a reader of commits' risk sees them. When the
// store, or the pending declarations of the worktree not yet bound into it, cannot be read, err says why and
// path names the file, and the reader must treat every commit as one they may declare item 1 or 2 for.
type storedRisk struct {
	path  string
	decls []risk.Declaration
	err   error
}

// loadStored reads the store of dir's repository and checks the pending file of dir's worktree; a directory
// outside a repository has none.
func loadStored(dir string) storedRisk {
	common, err := commonDir(dir)
	if err != nil {
		return storedRisk{}
	}
	path := risk.StorePath(common)
	decls, err := risk.Load(path)
	if err != nil {
		return storedRisk{path, decls, err}
	}
	if gitDir, gerr := gitOutput(dir, "rev-parse", "--absolute-git-dir"); gerr == nil {
		if bad, perr := risk.CheckPending(risk.PendingPath(gitDir)); perr != nil {
			return storedRisk{bad, decls, perr}
		}
	}
	return storedRisk{path, decls, nil}
}

// of returns the items stored for the commit sha, authored by email at time, and whether it has a declaration.
func (s storedRisk) of(sha, email string, at int64) ([]int, bool) {
	return risk.LookupCommit(s.decls, sha, email, at)
}

// head returns the items stored for root's HEAD.
func (s storedRisk) head(root string) []int {
	d, err := landedDeclaration(root, "HEAD")
	if err != nil {
		return nil
	}
	items, _ := s.of(d.SHA, d.Email, d.Time)
	return items
}

// headDeclared returns the items stored for root's HEAD and whether it has a declaration, read only from
// a readable store.
func (s storedRisk) headDeclared(root string) ([]int, bool) {
	d, err := landedDeclaration(root, "HEAD")
	if s.err != nil || err != nil {
		return nil, false
	}
	return s.of(d.SHA, d.Email, d.Time)
}

// settleWarning settles dir's worktree and returns the warning line for a settle that failed, else "": a
// reader of a commit's risk goes on whatever the settle did. A store that cannot be read is the readers'
// to report, for each commit it may hide a declaration of (see unverified).
func settleWarning(dir string) string {
	if err := settleRisk(dir); err != nil {
		return riskWarning(err)
	}
	return ""
}

// onceWarned joins the hook's messages, dropping a risk warning line a later message repeats.
func onceWarned(msgs []string) string {
	var lines []string
	for _, m := range msgs {
		for _, l := range strings.Split(m, "\n") {
			if !strings.Contains(l, riskWarned) || !slices.Contains(lines, l) {
				lines = append(lines, l)
			}
		}
	}
	return strings.Join(lines, "\n")
}

// closeCommand ends the pending entries the Bash command with tool_use_id id opened and settles the
// declarations of every worktree it may have committed in: the one it ran in, those its commits name, and the
// one enclosing each of their repositories, where the pre hook keeps the entry of a commit in a repository the
// command creates, since that directory did not exist yet. It returns the warning for a close or settle that
// failed, names the secrets those commits hold and keeps the commits as the session's.
func closeCommand(input agents.Event) string {
	command, cwd, id := input.Tool.Command, input.Cwd, input.ToolUseID
	var warnings []string
	warn := func(err error) {
		if err == nil {
			return
		}
		if w := riskWarning(err); !slices.Contains(warnings, w) {
			warnings = append(warnings, w)
		}
	}
	dirs := []string{cwd}
	for _, c := range commitCalls(command, cwd) {
		dirs = append(dirs, c.dir)
	}
	for _, dir := range slices.Clone(dirs) {
		if top, err := gitOutput(dir, "rev-parse", "--show-toplevel"); err == nil {
			dirs = append(dirs, filepath.Dir(top))
		}
	}
	seen := map[string]bool{}
	for _, dir := range dirs {
		gitDir, err := gitOutput(dir, "rev-parse", "--absolute-git-dir")
		if err != nil || seen[gitDir] {
			continue
		}
		seen[gitDir] = true
		addSessionCommits(input.StateDir, input.SessionID, id, dir, gitDir)
		if id != "" {
			warn(closeRisk(dir, gitDir, id))
		}
		warn(settleRisk(dir))
		if secrets := landedSecrets(dir); secrets != "" && !scratchRepository(cwd, dir) {
			warnings = append(warnings, secrets)
		}
	}
	return strings.Join(warnings, "\n")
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
	entries := headReflog(gitDir)
	return risk.ClosePending(path, id, len(entries), anchorAt(entries, len(entries)))
}

// anchorAt is the reflog line that pins the position n, the one n entries in; there is none at 0.
func anchorAt(entries []headMove, n int) string {
	if n == 0 || n > len(entries) {
		return ""
	}
	return entries[n-1].line
}

// anchored reports whether the reflog still holds, at position n, what it held when anchor was taken. git gc
// and reflog expire drop old lines and leave the rest, so a position past the new end, or one whose line is
// another, says the reflog was rewritten and every index counted before is void.
func anchored(entries []headMove, n int, anchor string) bool {
	return n == 0 || n <= len(entries) && entries[n-1].line == anchor
}

// settleRisk binds the pending declarations of dir's worktree to the commits that landed in their windows, in
// the store under the git common dir. A pending entry covers the commit at reflog index i when Since <= i and
// it is open or i < Until; a commit takes the union of the items of every entry covering it, and each reflog
// index is bound once, up to the watermark kept beside the pending file. The positions are pinned to reflog
// lines: when the watermark's or an entry's line is gone, git gc or reflog expire rewrote the reflog, and the
// commits are bound again from the start, each such entry covering what it can have covered, which only
// widens a union. A closed entry whose window starts below the watermark adds its items to the commits bound
// there (see widened). The bindings are computed under the pending file's lock, which is released before the
// store is written, so that no store lock is taken while it is held; a crash before the watermark moves
// rebinds the same union. A closed entry is dropped once settled, and an open one whose start was lost
// starts at the watermark.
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
		binds   []binding
		mark    risk.Bound
		reset   bool
		settled []risk.Pending
	)
	err = risk.ViewPending(pendingPath, func(pending []risk.Pending, bound risk.Bound) error {
		entries := headReflog(gitDir)
		mark = risk.Bound{N: len(entries), Anchor: anchorAt(entries, len(entries))}
		from := bound.N
		if reset = !anchored(entries, bound.N, bound.Anchor); reset {
			from = 0
		}
		covering := slices.Clone(pending)
		for i, p := range pending {
			if !anchored(entries, p.Since, p.SinceAnchor) {
				covering[i].Since, from = 0, 0
				if p.Until == 0 {
					settled = append(settled, p)
				}
			}
			if p.Until > 0 {
				settled = append(settled, p)
				if !anchored(entries, p.Until, p.UntilAnchor) {
					covering[i].Until, from = mark.N, 0
				}
			}
		}
		stored, err := risk.Load(storePath)
		if err != nil {
			return err
		}
		binds, err = widened(dir, entries, covering, from, stored)
		if err != nil {
			return err
		}
		more, err := bindings(dir, entries, covering, from, stored)
		binds = append(binds, more...)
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
	if err := risk.MarkBound(pendingPath, mark, reset, settled); err != nil {
		return err
	}
	if len(binds) > 0 {
		pruneRisk(dir, storePath)
	}
	return nil
}

// pruneRisk drops the declarations no reader needs any more: every guard reads only own commits the default
// branch does not hold, so a declaration goes once its commit is on origin's default branch (the local one
// when origin has none) or its object is gone. It stays while it is a worktree's HEAD, which the post-check
// reads right after a settle, or while a live commit off the default branch shares its author email and time,
// since a rebased or cherry-picked copy finds it only by that key. The drop set is computed outside the
// store's lock, a leaf lock; with no default branch, or when any git call fails, nothing is dropped.
func pruneRisk(dir, path string) {
	decls, err := risk.Load(path)
	landed := landedRef(dir)
	if err != nil || len(decls) == 0 || landed == "" {
		return
	}
	var shas []string
	for _, d := range decls {
		shas = append(shas, d.SHA)
	}
	out, err := gitInput(dir, strings.Join(shas, "\n")+"\n", "cat-file", "--batch-check=%(objectname) %(objecttype)")
	if err != nil {
		return
	}
	var gone, commits []string
	for _, line := range strings.Split(out, "\n") {
		if sha, kind, ok := strings.Cut(line, " "); ok && kind == "missing" {
			gone = append(gone, sha)
		} else if ok && kind == "commit" {
			commits = append(commits, sha)
		}
	}
	candidates := gone
	if len(commits) > 0 {
		out, err := gitInput(dir, strings.Join(commits, "\n")+"\n", "rev-list", "--stdin", "^"+landed)
		if err != nil {
			return
		}
		off := map[string]bool{}
		for _, sha := range strings.Fields(out) {
			off[sha] = true
		}
		for _, sha := range commits {
			if !off[sha] {
				candidates = append(candidates, sha)
			}
		}
	}
	if len(candidates) == 0 {
		return
	}
	candidate := map[string]bool{}
	for _, sha := range candidates {
		candidate[sha] = true
	}
	heads, err := gitOutput(dir, "worktree", "list", "--porcelain")
	if err != nil {
		return
	}
	live, err := gitOutput(dir, "log", "--all", "--format=%ae %at", "^"+landed)
	if err != nil {
		return
	}
	keys := map[string]bool{}
	for _, key := range strings.Split(strings.ToLower(live), "\n") {
		keys[key] = true
	}
	var drop []string
	for _, d := range decls {
		key := strings.ToLower(d.Email) + " " + strconv.FormatInt(d.Time, 10)
		if candidate[d.SHA] && !strings.Contains(heads, "HEAD "+d.SHA) && !keys[key] {
			drop = append(drop, d.SHA)
		}
	}
	_ = risk.Drop(path, drop)
}

// landedRef is the ref whose commits no guard reads: origin's default branch, else the local one, else "".
func landedRef(dir string) string {
	def := taskdoc.DefaultBranch(dir)
	for _, ref := range []string{"refs/remotes/origin/" + def, "refs/heads/" + def} {
		if _, err := gitOutput(dir, "rev-parse", "--verify", "--quiet", ref); err == nil {
			return ref
		}
	}
	return ""
}

// gitInput runs git in dir with input on its standard input, for argument lists too long for a command line.
func gitInput(dir, input string, args ...string) (string, error) {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	cmd.Stdin = strings.NewReader(input)
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

// bindings computes what to store for the commit entries of the reflog from index from on. An open entry is
// stale at a commit when a closed entry covering it started later: its command's post hook never ran, so the
// commit is another command's, and the stale entry adds no items, no undeclared doubt and no cover there; it
// is kept, and once it closes its items reach its window (see widened). A commit no entry covers binds nothing; one whose covering entries are all none binds none; one whose union is empty
// while a covering entry is undeclared binds nothing, since it may be that command's. An amend replaces the
// declaration of the commit it rewrote only when exactly one entry covers it and that entry is declared and
// closed, its own post hook having run: under an open entry (a failed command, or an amend made outside the
// hook) the amend may be someone else's rewrite, so it keeps the union with that commit's items, as it does
// under several entries, and when it binds nothing it carries them to the new commit. An index bound before
// keeps what it has.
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
		covers := func(p risk.Pending) bool { return p.Since <= i && (p.Until == 0 || i < p.Until) }
		stale := func(p risk.Pending) bool {
			return p.Until == 0 && slices.ContainsFunc(pending, func(q risk.Pending) bool {
				return q.Until != 0 && q.Since > p.Since && covers(q)
			})
		}
		var union, only []int
		covering, declared, undeclared, onlyClosed := 0, 0, false, false
		for _, p := range pending {
			if !covers(p) || stale(p) {
				continue
			}
			covering++
			if p.Undeclared {
				undeclared = true
				continue
			}
			declared++
			only, onlyClosed = p.Items, p.Until != 0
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
			if amend && covering == 1 && onlyClosed {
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

// widened adds, to each commit entry of the reflog below from, the items of the closed entries covering it:
// an entry stale while it was open (see bindings) added none there, and a declaration only widens what its
// commits hold. It stores nothing for a commit that already holds them.
func widened(dir string, entries []headMove, pending []risk.Pending, from int, stored []risk.Declaration) ([]binding, error) {
	var out []binding
	for i := 0; i < min(from, len(entries)); i++ {
		e := entries[i]
		if !strings.HasPrefix(e.subject, "commit") {
			continue
		}
		var items []int
		for _, p := range pending {
			if p.Until != 0 && p.Since <= i && i < p.Until {
				items = mergeItems(items, p.Items)
			}
		}
		if len(items) == 0 {
			continue
		}
		var own []int
		found := false
		for _, d := range stored {
			if d.SHA == e.sha {
				own, found = d.Items, true
			}
		}
		merged := mergeItems(own, items)
		if found && slices.Equal(merged, own) {
			continue
		}
		d, err := landedDeclaration(dir, e.sha)
		if err != nil {
			return nil, err
		}
		d.Items = merged
		out = append(out, binding{decl: d})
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
		entries = append(entries, headMove{prev: prev, sha: fields[1], subject: subject, line: line})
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
