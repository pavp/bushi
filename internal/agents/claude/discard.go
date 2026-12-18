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
	diff := []string{"diff", "--name-only"}
	if !fromIndex {
		diff = append(diff, "HEAD")
	}
	out, err := gitOutput(dir, append(append(diff, "--"), paths...)...)
	if err != nil || out == "" {
		return ""
	}
	files := strings.Split(out, "\n")
	list := strings.Join(files, ", ")
	if len(files) > 5 {
		list = strings.Join(files[:5], ", ") + fmt.Sprintf(" and %d more", len(files)-5)
	}
	return fmt.Sprintf("git %s would discard uncommitted changes in %s, which nothing brings back: save them first with git stash push -u (or a WIP commit), then run it again; when the user wants them gone, they run it themselves, prefixed with !", sub, list)
}

// discardedPaths returns the pathspecs a git subcommand overwrites in the worktree (none means the whole
// tree), whether it copies them from the index, and whether it overwrites anything at all.
func discardedPaths(dir, sub string, args []string) (paths []string, fromIndex, ok bool) {
	switch sub {
	case "reset":
		return nil, false, slices.Contains(args, "--hard")
	case "switch":
		return nil, false, slices.ContainsFunc(args, func(a string) bool { return a == "-f" || a == "--force" || a == "--discard-changes" })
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
		case a == "-f" || a == "--force":
			force = true
		case a == "-b" || a == "-B" || a == "--orphan":
			return nil, false, false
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
		case a == "--staged" || a == "-S":
			staged = true
		case a == "--worktree" || a == "-W":
			worktree = true
		case a == "-s" || a == "--source":
			source = true
			i++
		case strings.HasPrefix(a, "--source=") || strings.HasPrefix(a, "-s") && len(a) > 2:
			source = true
		case strings.HasPrefix(a, "--pathspec-from-file"):
			all = true
		case strings.HasPrefix(a, "-"):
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

func isCommit(dir, word string) bool {
	_, err := gitOutput(dir, "rev-parse", "--verify", "--quiet", word+"^{commit}")
	return err == nil
}
