package claude

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/pavp/bushi/internal/agents"
	"github.com/pavp/bushi/internal/content"
)

// secretFiles returns whether an absolute path, or the file it leads to, is on the deny list. The list's patterns hold
// in every directory and ignore case; a template such as .env.example is no secret.
func secretFiles() func(path string) bool {
	home, _ := os.UserHomeDir()
	var dirs []string
	var names [][]string
	for _, pattern := range content.BaseDeny().Paths {
		if rest, ok := strings.CutPrefix(pattern, "~/"); ok {
			if home != "" {
				dir := strings.ToLower(filepath.Join(home, strings.TrimSuffix(rest, "/**")))
				dirs = append(dirs, dir, strings.ToLower(resolveMissing(filepath.Join(home, strings.TrimSuffix(rest, "/**")))))
			}
			continue
		}
		names = append(names, strings.Split(strings.TrimPrefix(pattern, "**/"), "/"))
	}
	listed := func(path string) bool {
		path = strings.ToLower(path)
		for _, dir := range dirs {
			if within(dir, path) {
				return true
			}
		}
		parts := strings.Split(path, string(filepath.Separator))
		for _, name := range names {
			if len(name) == 1 {
				base := parts[len(parts)-1]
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
	return func(path string) bool { return listed(filepath.Clean(path)) || listed(resolveMissing(path)) }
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
	return problem{ruleSecretFiles, fmt.Sprintf("this call was not run: %s is on Bushi's list of secret files, which no agent reads or changes: go on without it, and when the task needs something from it, ask the user; a template such as .env.example can be read", path)}
}

// GuardReads refuses a read of a secret file. Each input is one path of the same call.
func GuardReads(inputs []agents.Event) (agents.Decision, error) {
	if len(inputs) == 0 {
		return agents.Decision{}, nil
	}
	defer begin(inputs[0])()
	secret := secretFiles()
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
