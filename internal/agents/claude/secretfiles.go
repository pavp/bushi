package claude

import (
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/pavp/bushi/internal/agents"
	"github.com/pavp/bushi/internal/content"
)

// secretFiles returns whether an absolute path, or a file it leads to, is on the deny list for a session in cwd. The
// list ignores case, as the disk may. Its directories in the home are known by identity, since a disk can hold a second path to
// them; its names hold anywhere, but the folders above the session's project do not make the project a secret. A
// template such as .env.example is no secret.
func secretFiles(cwd string) func(path string) bool {
	home, _ := os.UserHomeDir()
	var dirs []string
	var known []os.FileInfo
	var names [][]string
	for _, pattern := range content.BaseDeny().Paths {
		rest, inHome := strings.CutPrefix(pattern, "~/")
		if !inHome {
			names = append(names, strings.Split(strings.TrimPrefix(pattern, "**/"), "/"))
			continue
		}
		if home == "" {
			continue
		}
		dir := filepath.Join(home, strings.TrimSuffix(rest, "/**"))
		dirs = append(dirs, folded(hops(dir))...)
		if info, err := os.Stat(dir); err == nil {
			known = append(known, info)
		}
	}
	projects := folded(hops(cmp.Or(repositoryAbove(filepath.Clean(cwd)), cwd)))
	seen := map[string]bool{}
	// inKnown reports whether path or a directory above it is one of known.
	var inKnown func(path string) bool
	inKnown = func(path string) bool {
		found, ok := seen[path]
		if !ok {
			info, err := os.Stat(path)
			found = err == nil && slices.ContainsFunc(known, func(k os.FileInfo) bool { return os.SameFile(k, info) }) ||
				filepath.Dir(path) != path && inKnown(filepath.Dir(path))
			seen[path] = found
		}
		return found
	}
	listed := func(path string) bool {
		if slices.ContainsFunc(dirs, func(dir string) bool { return within(dir, path) }) {
			return true
		}
		base := filepath.Base(path)
		for _, project := range projects {
			if rel, err := filepath.Rel(project, path); err == nil && within(project, path) {
				path = rel
				break
			}
		}
		parts := strings.Split(path, string(filepath.Separator))
		for _, name := range names {
			if len(name) == 1 {
				if ok, _ := filepath.Match(name[0], base); ok && !envTemplate(base) {
					return true
				}
				continue
			}
			for i := range len(parts) - len(name) + 1 {
				if matchesAll(name, parts[i:i+len(name)]) {
					return true
				}
			}
		}
		return false
	}
	return func(path string) bool {
		all := hops(path)
		return slices.ContainsFunc(folded(all), listed) || inKnown(all[len(all)-1])
	}
}

// hops are path and each path its links lead to in turn, the last one free of links; the target of a link need not
// exist.
func hops(path string) []string {
	path = filepath.Clean(path)
	out := []string{path}
	// A loop of links ends at the limit systems set.
	for range 40 {
		next := followFirst(path)
		if next == path {
			break
		}
		path = next
		out = append(out, path)
	}
	return out
}

// followFirst replaces the first link in path, from the root down, with its target.
func followFirst(path string) string {
	sep := string(filepath.Separator)
	for i := 1; i <= len(path); i++ {
		if i < len(path) && path[i:i+1] != sep {
			continue
		}
		target, err := os.Readlink(path[:i])
		if err != nil {
			continue
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(filepath.Dir(path[:i]), target)
		}
		return filepath.Join(target, path[i:])
	}
	return path
}

// folded are paths with each letter replaced by one that stands for all its cases, the long s and the Kelvin sign
// included, which strings.ToLower leaves apart from s and k.
func folded(paths []string) []string {
	out := make([]string, len(paths))
	for i, p := range paths {
		out[i] = strings.Map(func(r rune) rune {
			least := r
			for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
				least = min(least, f)
			}
			return unicode.ToLower(least)
		}, p)
	}
	return out
}

func matchesAll(patterns, parts []string) bool {
	for i, p := range patterns {
		if ok, _ := filepath.Match(p, parts[i]); !ok {
			return false
		}
	}
	return true
}

// secretProblem refuses a call that reads or changes path when it is a secret file.
func secretProblem(secret func(string) bool, cwd, path string) problem {
	if path == "" || isUnserved(ruleSecretFiles) || !secret(joinDir(cwd, path)) {
		return problem{}
	}
	return problem{ruleSecretFiles, fmt.Sprintf("%s is on Bushi's list of secret files, which no agent reads or changes: go on without it, and when the task needs something from it, ask the user; a template such as .env.example can be read", path)}
}

// GuardReads refuses a read of a secret file. Each input is one path of the same call.
func GuardReads(inputs []agents.Event) (agents.Decision, error) {
	if len(inputs) == 0 {
		return agents.Decision{}, nil
	}
	defer begin(inputs[0])()
	secret := secretFiles(inputs[0].Cwd)
	var problems []problem
	for _, input := range inputs {
		if p := secretProblem(secret, input.Cwd, input.Tool.FilePath); p.text != "" {
			problems = append(problems, p)
		}
	}
	refused, notices := byLevel(inputs[0].StateDir, problems)
	if len(refused) > 0 {
		return deny(inputs[0], "pre-tool-use-read", rulesOf(refused), refusal(stamp("%s", refused[0].text)))
	}
	return agents.Decision{Context: notify(inputs[0], "pre-tool-use-read", notices)}, nil
}
