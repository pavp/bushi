package permission

import (
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// spellings are the places path may stand for: as written, and where its links lead. Pi drops ".." from the name before
// it follows links, and a shell does not.
func spellings(path string) []string {
	clean := filepath.Clean(path)
	return []string{clean, realPath(path), realPath(clean)}
}

func within(path, dir string) bool {
	return path == dir || strings.HasPrefix(path, strings.TrimSuffix(dir, "/")+"/")
}

// Resolve is the file Pi opens for path: it drops ".." from the name before it follows links.
func Resolve(path string, dirs Dirs) string {
	return realPath(filepath.Clean(absolute(expandHome(path, dirs.Home), dirs.Cwd)))
}

// InWorkingDir reports whether path is in the session's directory, both as written and where its links lead.
func InWorkingDir(path string, dirs Dirs) bool {
	real := realPath(dirs.Cwd)
	return dirs.Cwd != "" && !slices.ContainsFunc(spellings(absolute(expandHome(path, dirs.Home), dirs.Cwd)), func(p string) bool {
		return !within(p, filepath.Clean(dirs.Cwd)) && !within(p, real)
	})
}

var (
	// protectedName is Claude Code's list of protected directories and files, with Pi's own.
	protectedName = regexp.MustCompile(`(?i)/(?:\.(?:git|vscode|idea|husky|cargo|devcontainer|yarn|mvn|claude|pi|agents)|\.config/git|` +
		`\.gitconfig|\.gitmodules|\.bash(?:rc|_profile|_login|_aliases|_logout)|\.z(?:shrc|profile|shenv|login|logout)|\.profile|\.envrc|` +
		`\.npmrc|\.yarnrc(?:\.yml)?|\.pnp\.cjs|\.pnp\.loader\.mjs|\.pnpmfile\.cjs|\.?bunfig\.toml|\.bazel(?:rc|version|iskrc)|` +
		`\.pre-commit-config\.yaml|\.?lefthook\.ya?ml|(?:gradle|maven)-wrapper\.properties|\.devcontainer\.json|\.ripgreprc|` +
		`pyrightconfig\.json|\.mcp\.json|\.claude\.json)(?:/|$)`)
	// folded are the characters a macOS disk takes for ASCII letters.
	folded   = strings.NewReplacer("\u017f", "s", "\u212a", "k", "\u00df", "ss", "\u1e9e", "ss", "\ufb00", "ff", "\ufb01", "fi", "\ufb02", "fl", "\ufb03", "ffi", "\ufb04", "ffl", "\ufb05", "st", "\ufb06", "st")
	worktree = regexp.MustCompile(`/\.claude/worktrees/[^/]+/`)
)

func fold(path string) string { return strings.ToLower(folded.Replace(path)) }

// Protected reports whether a write to path needs an answer whatever the allow rules say: it holds repository state, or
// configuration that runs programs.
func Protected(path string, dirs Dirs) bool {
	return slices.ContainsFunc(spellings(absolute(expandHome(path, dirs.Home), dirs.Cwd)), func(p string) bool {
		p = fold(p)
		inAgent := dirs.Agent != "" && (within(p, fold(filepath.Clean(dirs.Agent))) || within(p, fold(realPath(dirs.Agent))))
		return inAgent || protectedName.MatchString(worktree.ReplaceAllString(p, "/"))
	})
}

const maxMatches = 1000

// globInside reports whether every file a shell pattern may match from dir is in the working directory. Bash and Go
// read classes differently, a match that starts with a dash is an option, and ? may be one byte or one character.
func globInside(pattern, dir string, dirs Dirs) bool {
	if strings.Contains(pattern, "[") {
		return false
	}
	root := dir
	if filepath.IsAbs(pattern) {
		root, pattern = "/", strings.TrimLeft(pattern, "/")
	}
	matches, err := fs.Glob(os.DirFS(root), path.Clean(strings.ReplaceAll(pattern, "?", "*")))
	return err == nil && len(matches) <= maxMatches && !slices.ContainsFunc(matches, func(match string) bool {
		return strings.HasPrefix(match, "-") || !InWorkingDir(absolute(match, root), dirs)
	})
}

// isGitDir reports whether git takes dir itself for a repository, whose configuration names programs git runs.
func isGitDir(dir string) bool {
	_, err := os.Lstat(filepath.Join(dir, "HEAD"))
	return err == nil
}

// teeStays reports whether every file a tee command writes is in the working directory or allowed by an Edit rule, and
// none is protected. A rule for tee covers no other.
func teeStays(rules, words []string, unsure []bool, places []string, dirs Dirs) bool {
	options := true
	for i, word := range words[1:] {
		if options && (word == "-a" || word == "-i" || word == "-ai" || word == "--append" || word == "--") {
			options = word != "--"
			continue
		}
		// On macOS an option after a file is another file.
		options = false
		if unsure[i+1] || strings.HasPrefix(word, "-") || strings.HasPrefix(word, "~") || strings.ContainsAny(word, "\\\x00") || len(places) == 0 {
			return false
		}
		if slices.ContainsFunc(places, func(dir string) bool {
			file := absolute(word, dir)
			return Protected(file, dirs) || !InWorkingDir(file, dirs) && !AllowedFile(rules, "Edit", file, dirs)
		}) {
			return false
		}
	}
	return true
}
