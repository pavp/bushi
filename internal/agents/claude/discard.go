package claude

import (
	"fmt"
	"slices"
	"strings"
)

// discardProblem refuses a git command that overwrites tracked files holding uncommitted changes: reset
// --hard, a forced checkout or switch, a checkout of paths and a restore of the worktree. Untracked files
// are left alone by all of them, so only tracked changes count, and a clean tree passes.
func discardProblem(dir, sub string, args []string) string {
	paths, fromIndex, ok := discardedPaths(dir, sub, args)
	if !ok {
		return ""
	}
	// A checkout of paths or a restore without a source copies the index over the worktree, so what is
	// staged survives it; the other forms go back to a commit and lose staged changes too.
	diff, stash := []string{"diff", "--name-only"}, "git stash push --keep-index"
	if !fromIndex {
		diff, stash = append(diff, "HEAD"), "git stash push"
	}
	out, err := gitOutput(dir, append(append(diff, "--"), paths...)...)
	if err != nil || out == "" {
		return ""
	}
	files := slices.Compact(strings.Split(out, "\n"))
	if slices.ContainsFunc(args, resolvesConflict) {
		// Picking a side settles a conflicted file; the same option still overwrites every other path it names.
		conflicted, _ := gitOutput(dir, "diff", "--name-only", "--diff-filter=U")
		files = slices.DeleteFunc(files, func(f string) bool { return slices.Contains(strings.Split(conflicted, "\n"), f) })
		if len(files) == 0 {
			return ""
		}
	}
	list := strings.Join(files, ", ")
	if len(files) > 5 {
		list = strings.Join(files[:5], ", ") + fmt.Sprintf(" and %d more", len(files)-5)
	}
	return fmt.Sprintf("git %s would discard uncommitted changes in %s, which nothing brings back: save them first with git stash push -u (or a WIP commit), then run it again; only when the user asked to discard them, %s -- <only those files, named from the repository root>, then git stash drop once git stash list shows that stash first", sub, list, stash)
}

// discardedPaths returns the pathspecs a git subcommand overwrites in the worktree (none means the whole
// tree), whether it copies them from the index, and whether it overwrites anything at all.
func discardedPaths(dir, sub string, args []string) (paths []string, fromIndex, ok bool) {
	switch sub {
	case "reset":
		return nil, false, slices.ContainsFunc(args, func(a string) bool { return longFlag(a, "--hard", 2) })
	case "switch":
		return nil, false, slices.ContainsFunc(args, func(a string) bool {
			return shortFlag(a, 'f') || longFlag(a, "--force", 2) || longFlag(a, "--discard-changes", 2)
		})
	case "checkout":
		return checkoutPaths(dir, args)
	case "restore":
		return restorePaths(args)
	}
	return nil, false, false
}

func checkoutPaths(dir string, args []string) ([]string, bool, bool) {
	before, after, dashed := args, []string(nil), false
	if i := slices.Index(args, "--"); i >= 0 {
		before, after, dashed = args[:i], args[i+1:], true
	}
	force := false
	var words []string
	for _, a := range before {
		switch {
		case shortFlag(a, 'f') || longFlag(a, "--force", 2):
			force = true
		case a == "-b" || a == "-B" || longFlag(a, "--orphan", 2):
			return nil, false, force
		case strings.HasPrefix(a, "-"):
		default:
			words = append(words, a)
		}
	}
	if dashed {
		if len(after) == 0 {
			return nil, false, false
		}
		return after, len(words) == 0, true
	}
	if len(words) > 0 && !isCommit(dir, words[0]) {
		return words, true, true
	}
	if len(words) > 1 {
		return words[1:], false, true
	}
	return nil, false, force
}

func restorePaths(args []string) ([]string, bool, bool) {
	staged, worktree, source, all := false, false, false, false
	var paths []string
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--":
			paths = append(paths, args[i+1:]...)
			i = len(args)
		case a == "-s" || longFlag(a, "--source", 2) && !strings.Contains(a, "="):
			source = true
			i++
		case strings.HasPrefix(a, "-s") && !strings.HasPrefix(a, "--") || longFlag(a, "--source", 2):
			source = true
		case longFlag(a, "--pathspec-from-file", 2):
			all = true
		case strings.HasPrefix(a, "-"):
			staged = staged || shortFlag(a, 'S') || longFlag(a, "--staged", 3)
			worktree = worktree || shortFlag(a, 'W') || longFlag(a, "--worktree", 1)
		default:
			paths = append(paths, a)
		}
	}
	if staged && !worktree {
		return nil, false, false
	}
	if all {
		return nil, false, true
	}
	return paths, !staged && !source, len(paths) > 0
}

// resolvesConflict reports whether a picks one side of a merge conflict or recreates it.
func resolvesConflict(a string) bool {
	return longFlag(a, "--ours", 1) || longFlag(a, "--theirs", 1) || longFlag(a, "--merge", 1) || longFlag(a, "--conflict", 1) || a == "-m"
}

// shortFlag reports whether a is a cluster of one-letter options, such as -qf, holding letter.
func shortFlag(a string, letter byte) bool {
	return len(a) > 1 && a[0] == '-' && a[1] != '-' && strings.IndexByte(a[1:], letter) >= 0
}

// longFlag reports whether a names the long option full, whole or cut to at least min letters after the
// dashes, since git accepts any unambiguous prefix.
func longFlag(a, full string, min int) bool {
	name, _, _ := strings.Cut(a, "=")
	return len(name) >= 2+min && strings.HasPrefix(full, name) && strings.HasPrefix(name, "--")
}

func isCommit(dir, word string) bool {
	_, err := gitOutput(dir, "rev-parse", "--verify", "--quiet", word+"^{commit}")
	return err == nil
}
