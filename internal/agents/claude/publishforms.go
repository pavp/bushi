package claude

import (
	"regexp"
	"slices"
	"strings"

	"github.com/pavp/bushi/internal/taskdoc"
)

// callBranch follows, in one worktree, the branch the git commands of one Bash call leave checked out and the
// revisions they put on each branch, since the hook reads the repository before any of them runs.
type callBranch struct {
	root, start, branch, previous string
	brought                       map[string][]string
}

// callBranches holds the worktrees a call's git commands ran in, by root.
type callBranches map[string]*callBranch

func (c callBranches) in(dir string) *callBranch {
	root, err := gitOutput(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil
	}
	if c[root] == nil {
		head, _ := gitOutput(root, "rev-parse", "--abbrev-ref", "HEAD")
		c[root] = &callBranch{root: root, start: head, branch: head, previous: "@{-1}", brought: map[string][]string{}}
	}
	return c[root]
}

var createsBranch = regexp.MustCompile(`^(-[a-zA-Z]*[bBcC]|--create|--force-create|--orphan)$`)

func (b *callBranch) checkout(name string) { b.previous, b.branch = b.branch, name }

func (b *callBranch) resolves(rev string) bool {
	_, err := gitOutput(b.root, "rev-parse", "--verify", "--quiet", "--end-of-options", rev+"^{commit}")
	return err == nil
}

// revisions are the arguments that name one, each with what the call already put on it.
func (b *callBranch) revisions(args []string) (revs []string) {
	for _, a := range args {
		if a == "-" || a == "@{-1}" {
			a = b.previous
		}
		if !strings.HasPrefix(a, "-") && (b.brought[a] != nil || b.resolves(a)) {
			revs = append(append(revs, a), b.brought[a]...)
		}
	}
	return revs
}

func (b *callBranch) run(sub string, args []string) {
	names := slices.DeleteFunc(slices.Clone(args), func(a string) bool { return strings.HasPrefix(a, "-") && a != "-" })
	switch sub {
	case "switch", "checkout":
		if i := slices.IndexFunc(args, createsBranch.MatchString); i >= 0 && i+1 < len(args) {
			name := args[i+1]
			from := slices.DeleteFunc(names, func(a string) bool { return a == name })
			if len(from) == 0 {
				from = []string{b.branch}
			}
			b.brought[name] = b.revisions(from)
			b.checkout(name)
			return
		}
		// With more names, or after --, checkout takes files from the revision and stays on the branch.
		if len(names) != 1 || slices.Contains(args, "--") {
			return
		}
		name := names[0]
		if name == "-" {
			name = b.previous
		}
		if b.brought[name] == nil && !b.resolves("refs/heads/"+name) && !b.resolves("refs/remotes/origin/"+name) || slices.Contains(args, "--detach") {
			if !b.resolves(name) {
				return
			}
			b.brought["HEAD"] = b.revisions([]string{name})
			name = "HEAD"
		}
		b.checkout(name)
	case "rebase":
		if len(names) == 2 && !slices.Contains(args, "--onto") {
			b.checkout(names[1])
			names = names[:1]
		}
		b.brought[b.branch] = append(b.brought[b.branch], b.revisions(names)...)
	case "merge":
		b.brought[b.branch] = append(b.brought[b.branch], b.revisions(names)...)
	case "reset":
		revs := b.revisions(names)
		if len(revs) == 0 || !slices.Contains(args, "--hard") {
			revs = append(revs, b.brought[b.branch]...)
		}
		b.brought[b.branch] = revs
	}
}

// landed returns the revisions a push of the call sends to the default branch that the repository, read before the
// call, does not show on what the push names.
func (b *callBranch) landed(args []string) (revs []string) {
	def := taskdoc.DefaultBranch(b.root)
	var names []string
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case slices.Contains([]string{"-o", "--push-option", "--repo", "--receive-pack", "--exec"}, a):
			i++
		case !strings.HasPrefix(a, "-"):
			names = append(names, a)
		}
	}
	specs := []string{"HEAD"}
	if len(names) > 1 {
		specs = names[1:]
	}
	for _, spec := range specs {
		src, dst, mapped := strings.Cut(strings.TrimPrefix(spec, "+"), ":")
		current := slices.Contains([]string{"HEAD", "@", "$(git branch --show-current)"}, src)
		if current {
			src = b.branch
		}
		if !mapped {
			dst = src
		}
		if !strings.EqualFold(strings.TrimPrefix(dst, "refs/heads/"), def) {
			continue
		}
		src = strings.TrimPrefix(src, "refs/heads/")
		if current && src != b.start && src != "HEAD" && b.resolves(src) {
			revs = append(revs, src)
		}
		revs = append(revs, b.brought[src]...)
	}
	slices.Sort(revs)
	return slices.Compact(revs)
}
