package claude

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/pavp/bushi/internal/taskdoc"
)

const (
	keptBranches = 32
	// releaseWords, typed by the user alone, release the current branch from the plan it was bound to.
	releaseWords = "bushi release"
	// bornWindow is how many seconds may separate a branch's creation from the checkout that created it.
	bornWindow = 2
	// chainWindow is how many seconds before a branch's creation a checkout of a skipped branch may be
	// crossed when walking back to the branch it was entered from.
	chainWindow = 600
	reflogDepth = "300"
)

var (
	reflogLine  = regexp.MustCompile(`^\S+@\{(\d+)\}\t(.*)$`)
	checkoutMsg = regexp.MustCompile(`^checkout: moving from (\S+) to (\S+)$`)
	detachedSha = regexp.MustCompile(`^[0-9a-f]{7,40}$`)
)

// planDocuments lists the task documents the gate may apply: the worktree's own first, so a linked
// worktree's copy wins over the main checkout's for the same branch, then every other document the gate
// state knows, so a linked worktree without .bushi/tasks still finds the main checkout's.
func planDocuments(cwd string, st map[string]planApproval) []string {
	var docs []string
	if root, err := gitOutput(cwd, "rev-parse", "--show-toplevel"); err == nil {
		paths, _ := filepath.Glob(filepath.Join(root, taskdoc.Dir, "*.md"))
		for _, p := range paths {
			docs = append(docs, realPath(p))
		}
	}
	known := make([]string, 0, len(st))
	for k := range st {
		if !slices.Contains(docs, k) {
			known = append(known, k)
		}
	}
	slices.Sort(known)
	return append(docs, known...)
}

// resolvePlan returns the task document whose plan applies to cwd's branch: the document that owns the
// branch by name; else, unless the user released the branch, the one it is bound to; else the one owning
// the branch it was born from, which binds it (inherited). A plan reached by binding or birth is read from
// the worktree's own copy of its document when there is one, so a change made in that copy waits for the
// user. bound is true when the branch belongs to the plan by binding rather than by name.
func resolvePlan(cwd string, st map[string]planApproval) (doc string, bound, inherited bool) {
	branch, err := gitOutput(cwd, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil || branch == "" {
		return "", false, false
	}
	docs := planDocuments(cwd, st)
	if d := ownerByName(docs, branch); d != "" {
		return d, false, false
	}
	for _, d := range docs {
		if slices.Contains(st[d].Released, branch) {
			return "", false, false
		}
	}
	if d := ownerByBinding(st, branch); d != "" {
		return ownCopy(cwd, d), true, false
	}
	if len(st) == 0 {
		return "", false, false
	}
	from := bornFrom(cwd, branch, skipBranch(cwd, docs))
	// A deleted branch's work has landed or been dropped, so a branch cut after it belongs to no plan.
	if from == "" || !branchExists(cwd, from) {
		return "", false, false
	}
	d := ownerByName(docs, from)
	if d == "" {
		d = ownerByBinding(st, from)
	}
	// The binding goes to a document the state knows, such as the main checkout's when d is an unrecorded
	// worktree copy of it.
	key := knownOf(st, d)
	if key == "" {
		return "", false, false
	}
	a := st[key]
	a.Branches = appendCapped(a.Branches, branch)
	st[key] = a
	return ownCopy(cwd, key), true, true
}

func branchExists(cwd, branch string) bool {
	_, err := gitOutput(cwd, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch)
	return err == nil
}

// knownOf is doc when the gate state knows it, else a document it knows of the same task; empty when none.
func knownOf(st map[string]planApproval, doc string) string {
	if _, ok := st[doc]; ok || doc == "" {
		return doc
	}
	src, err := os.ReadFile(doc)
	if err != nil {
		return ""
	}
	return sameTask(st, taskdoc.FrontmatterValue(src, "task"))
}

// ownCopy is the worktree's own task document of doc's task, or doc when the worktree holds none.
func ownCopy(cwd, doc string) string {
	root, err := gitOutput(cwd, "rev-parse", "--show-toplevel")
	if err != nil {
		return doc
	}
	src, err := os.ReadFile(doc)
	if err != nil {
		return doc
	}
	task := taskdoc.FrontmatterValue(src, "task")
	if task == "" {
		return doc
	}
	paths, _ := filepath.Glob(filepath.Join(root, taskdoc.Dir, "*.md"))
	for _, p := range paths {
		p = realPath(p)
		if p == doc {
			return doc
		}
		if own, err := os.ReadFile(p); err == nil && taskdoc.FrontmatterValue(own, "task") == task {
			return p
		}
	}
	return doc
}

func ownerByName(docs []string, branch string) string {
	for _, d := range docs {
		if _, ok := ownedBy(d, branch); ok {
			return d
		}
	}
	return ""
}

func ownerByBinding(st map[string]planApproval, branch string) string {
	keys := make([]string, 0, len(st))
	for k := range st {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		if slices.Contains(st[k].Branches, branch) {
			return k
		}
	}
	return ""
}

// skipBranch reports the branches a plan is never inherited from: the default branch, a document's base,
// HEAD and a detached sha.
func skipBranch(cwd string, docs []string) func(string) bool {
	skip := map[string]bool{"HEAD": true}
	if root, err := gitOutput(cwd, "rev-parse", "--show-toplevel"); err == nil {
		skip[taskdoc.DefaultBranch(root)] = true
	}
	for _, d := range docs {
		if src, err := os.ReadFile(d); err == nil {
			if b := taskdoc.FrontmatterValue(src, "base"); b != "" {
				skip[b] = true
			}
		}
	}
	return func(b string) bool { return skip[b] || detachedSha.MatchString(b) }
}

// gateDocument is the task document whose plan applies to cwd's branch, as the edit gate resolves it,
// without saving an inherited binding.
func gateDocument(cwd string) string {
	st := map[string]planApproval{}
	if file, ok := planGateFile(cwd); ok {
		if s, err := loadPlanGate(file); err == nil {
			st = s
		}
	}
	doc, _, _ := resolvePlan(cwd, st)
	return doc
}

// bornFrom names the branch the current one was created from: the start point its own reflog records,
// or, when that is HEAD or a branch to skip, the branch HEAD left in the checkout that created it,
// walking back over a chain of checkouts of skipped branches made within chainWindow of its creation.
// Empty when the reflogs do not reach its creation or the walk stops on a skipped branch.
func bornFrom(cwd, branch string, skip func(string) bool) string {
	lines, err := reflog(cwd, "refs/heads/"+branch)
	if err != nil || len(lines) == 0 {
		return ""
	}
	at, msg := lines[len(lines)-1].at, lines[len(lines)-1].msg
	start, ok := strings.CutPrefix(msg, "branch: Created from ")
	if !ok {
		return ""
	}
	if start = localName(cwd, start, skip); !skip(start) {
		return start
	}
	head, err := reflog(cwd, "HEAD")
	if err != nil {
		return ""
	}
	for i, e := range head {
		m := checkoutMsg.FindStringSubmatch(e.msg)
		if m == nil || m[2] != branch || e.at < at-bornWindow || e.at > at+bornWindow {
			continue
		}
		from := m[1]
		for j := i + 1; skip(from) && j < len(head) && head[j].at >= at-chainWindow; j++ {
			older := checkoutMsg.FindStringSubmatch(head[j].msg)
			if older == nil {
				continue
			}
			if older[2] != from {
				break
			}
			from = older[1]
		}
		if skip(from) {
			return ""
		}
		return from
	}
	return ""
}

// localName reads a start point given as refs/heads/<b>, or as refs/remotes/<remote>/<b> or <remote>/<b>
// naming a skipped branch, as <b>, so a branch cut from origin/main counts as cut from main.
func localName(cwd, start string, skip func(string) bool) string {
	if b, ok := strings.CutPrefix(start, "refs/heads/"); ok {
		return b
	}
	remote, ok := strings.CutPrefix(start, "refs/remotes/")
	if !ok {
		if _, err := gitOutput(cwd, "rev-parse", "--verify", "--quiet", "refs/remotes/"+start); err != nil {
			return start
		}
		remote = start
	}
	if _, b, ok := strings.Cut(remote, "/"); ok && skip(b) {
		return b
	}
	return start
}

type reflogEntry struct {
	at  int64
	msg string
}

// reflog reads a ref's reflog, newest first, with each entry's time.
func reflog(cwd, ref string) ([]reflogEntry, error) {
	out, err := gitOutput(cwd, "reflog", "show", "--date=unix", "--format=%gd%x09%gs", "-n", reflogDepth, ref, "--")
	if err != nil {
		return nil, err
	}
	var entries []reflogEntry
	for _, l := range strings.Split(out, "\n") {
		m := reflogLine.FindStringSubmatch(l)
		if m == nil {
			continue
		}
		at, _ := strconv.ParseInt(m[1], 10, 64)
		entries = append(entries, reflogEntry{at, m[2]})
	}
	return entries, nil
}

// bindBranch records cwd's branch as part of doc's plan after a write of the document there, unless the
// branch is detached, the default branch or the document's base, belongs to a document by name or to
// another plan, or was released.
func bindBranch(cwd, doc string, st map[string]planApproval, a planApproval) planApproval {
	branch, err := gitOutput(cwd, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil || branch == "" || slices.Contains(a.Branches, branch) || slices.Contains(a.Released, branch) {
		return a
	}
	docs := planDocuments(cwd, st)
	if skipBranch(cwd, append(docs, doc))(branch) || ownerByName(append(docs, doc), branch) != "" || ownerByBinding(st, branch) != "" {
		return a
	}
	a.Branches = appendCapped(a.Branches, branch)
	return a
}

// releaseBranch moves cwd's branch from the plan it is bound to into that plan's released list.
func releaseBranch(cwd string, st map[string]planApproval) bool {
	branch, err := gitOutput(cwd, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil {
		return false
	}
	if doc, bound, _ := resolvePlan(cwd, st); doc == "" || !bound {
		return false
	}
	// The binding may belong to the document the worktree's own copy stands in for.
	doc := ownerByBinding(st, branch)
	if doc == "" {
		return false
	}
	a := st[doc]
	a.Branches = slices.DeleteFunc(a.Branches, func(b string) bool { return b == branch })
	a.Released = appendCapped(a.Released, branch)
	st[doc] = a
	return true
}

func appendCapped(list []string, b string) []string {
	list = append(list, b)
	if len(list) > keptBranches {
		list = list[len(list)-keptBranches:]
	}
	return list
}
