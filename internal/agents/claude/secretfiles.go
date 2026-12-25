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

// secretFiles returns whether an absolute path, or a file it leads to, is on the deny list for a session in cwd. Directories
// are compared by identity, since a disk can hold a second path to them, and names in any case, as the disk may. The
// list's names hold anywhere, but the folders above the session's project do not make the project a secret. A template
// such as .env.example is no secret.
func secretFiles(cwd string) func(path string) bool {
	infos := map[string]os.FileInfo{}
	stat := func(path string) os.FileInfo {
		info, ok := infos[path]
		if !ok {
			info, _ = os.Stat(path)
			infos[path] = info
		}
		return info
	}
	// below returns the part of path under dir, when dir is path or above it.
	below := func(path string, dir os.FileInfo) (string, bool) {
		for at := path; dir != nil; at = filepath.Dir(at) {
			if info := stat(at); info != nil && os.SameFile(info, dir) {
				return strings.TrimPrefix(path[len(at):], string(filepath.Separator)), true
			}
			if filepath.Dir(at) == at {
				break
			}
		}
		return "", false
	}
	// A listed path is the nearest directory that exists and what is missing below it.
	type listed struct {
		dir  os.FileInfo
		rest string
	}
	var inHome []listed
	var names [][]string
	home, _ := os.UserHomeDir()
	for _, pattern := range content.BaseDeny().Paths {
		rest, ok := strings.CutPrefix(pattern, "~/")
		if !ok {
			names = append(names, strings.Split(strings.TrimPrefix(pattern, "**/"), "/"))
			continue
		}
		if home == "" {
			continue
		}
		for _, path := range hops(filepath.Join(home, strings.TrimSuffix(rest, "/**"))) {
			at := path
			for stat(at) == nil && filepath.Dir(at) != at {
				at = filepath.Dir(at)
			}
			inHome = append(inHome, listed{stat(at), folded(strings.TrimPrefix(path[len(at):], string(filepath.Separator)))})
		}
	}
	project := stat(cmp.Or(repositoryAbove(filepath.Clean(cwd)), cwd))
	return func(path string) bool {
		return slices.ContainsFunc(hops(path), func(path string) bool {
			for _, l := range inHome {
				if rest, ok := below(path, l.dir); ok && (l.rest == "" || within(l.rest, folded(rest))) {
					return true
				}
			}
			base := folded(filepath.Base(path))
			if rest, ok := below(path, project); ok {
				path = rest
			}
			parts := strings.Split(folded(path), string(filepath.Separator))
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
		})
	}
}

// hops are path, each path its links lead to in turn, and the file it ends at, which need not exist. As the system
// does, it goes up from where a link led, not from the link.
func hops(path string) []string {
	sep := string(filepath.Separator)
	if abs, err := filepath.Abs(path); err == nil {
		path = abs
	}
	out := []string{path}
	dir, rest := sep, strings.Split(path, sep)
	for links := 0; len(rest) > 0; {
		next := filepath.Join(dir, rest[0])
		rest = rest[1:]
		target, err := os.Readlink(next)
		// A loop of links ends at the limit systems set.
		if err != nil || links == 40 {
			dir = next
			continue
		}
		links++
		if filepath.IsAbs(target) {
			dir = sep
		}
		rest = append(strings.Split(target, sep), rest...)
		out = append(out, filepath.Join(dir, filepath.Join(rest...)))
	}
	return append(out, dir)
}

// folded is path with each letter replaced by one that stands for all its cases, the long s and the Kelvin sign
// included, which strings.ToLower leaves apart from s and k.
func folded(path string) string {
	return strings.Map(func(r rune) rune {
		least := r
		for f := unicode.SimpleFold(r); f != r; f = unicode.SimpleFold(f) {
			least = min(least, f)
		}
		return unicode.ToLower(least)
	}, path)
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
	return secretRefusal(path)
}

func secretRefusal(path string) problem {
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

// GuardSearch leaves out of a finished search the files it found that are secret. Each input is one file found.
func GuardSearch(found []agents.Event) (agents.Decision, error) {
	if len(found) == 0 {
		return agents.Decision{}, nil
	}
	input := found[0]
	defer begin(input)()
	secret := secretFiles(input.Cwd)
	var omit []string
	for _, f := range found {
		if secret(f.Tool.FilePath) {
			omit = append(omit, f.Tool.FilePath)
		}
	}
	if len(omit) == 0 {
		return agents.Decision{}, nil
	}
	text := fmt.Sprintf("files on Bushi's list of secret files that this search found: %d; no agent reads or changes them: go on without them, and when the task needs something from one, ask the user", len(omit))
	refused, notices := byLevel(input.StateDir, []problem{{ruleSecretFiles, text}})
	if len(refused) == 0 {
		return agents.Decision{Context: notify(input, "post-tool-use-search", notices)}, nil
	}
	logRules(input, "post-tool-use-search", rulesOf(refused), false)
	return agents.Decision{Omit: omit, Context: stamp("%s; what it found in them was left out of the result", text)}, nil
}
