// Package risk raises high-risk items from the paths a change touches; it never lowers a self-declared risk.
package risk

import (
	"fmt"
	"os/exec"
	"path"
	"regexp"
	"slices"
	"sort"
	"strings"

	"github.com/pavp/bushi/internal/content"
)

type Finding struct {
	Item  int
	Class string
	Path  string
}

var (
	migrationDirs = []string{"migrations", "migration", "migrate"}
	authName      = regexp.MustCompile(`^(auth|authn|authz|oauth|rbac|acl|security|permissions?)([_.-]|$)`)
	ciPaths       = regexp.MustCompile(`^(\.github/workflows/|\.circleci/|\.buildkite/)|(^|/)(\.gitlab-ci\.ya?ml|Jenkinsfile|azure-pipelines\.ya?ml)$`)
	manifests     = regexp.MustCompile(`^(go\.(mod|sum)|package(-lock)?\.json|yarn\.lock|pnpm-lock\.yaml|Cargo\.(toml|lock)|requirements[\w.-]*\.txt|pyproject\.toml|poetry\.lock|Pipfile(\.lock)?|Gemfile(\.lock)?|pom\.xml|build\.gradle(\.kts)?|composer\.(json|lock))$`)
	proseFile     = regexp.MustCompile(`(?i)\.(md|markdown|rst|adoc)$`)
	agentText     = regexp.MustCompile(`(?i)(^|/)((SKILL|CLAUDE|AGENTS|GEMINI)(\.\w+)?\.md$|[\w.-]*(instructions|prompt|agent)s?\.md$|(agents?|skills?|prompts?|commands?|rules?|instructions|output-styles|\.[^/]+)/)`)
)

// passiveDoc reports whether path is documentation no program or agent follows, by its name alone. A .txt file is
// left out, since it often holds data.
func passiveDoc(path string) bool {
	return proseFile.MatchString(path) && !IsInstructionText(path) && !agentText.MatchString(path)
}

// Classify returns one finding per path that falls in a narrow high-risk class; passive documentation never does.
func Classify(paths []string) []Finding {
	var out []Finding
	for _, p := range paths {
		if passiveDoc(p) {
			continue
		}
		segs := strings.Split(p, "/")
		base := path.Base(p)
		switch {
		case slices.ContainsFunc(segs[:len(segs)-1], func(s string) bool { return slices.Contains(migrationDirs, s) }):
			out = append(out, Finding{content.RiskData, "migration", p})
		case slices.ContainsFunc(segs, func(s string) bool { return authName.MatchString(s) }):
			out = append(out, Finding{content.RiskSecurity, "auth", p})
		case ciPaths.MatchString(p):
			out = append(out, Finding{content.RiskDelivery, "CI", p})
		case manifests.MatchString(base):
			out = append(out, Finding{content.RiskDelivery, "dependency manifest", p})
		}
	}
	return out
}

// ChangedPaths lists the paths changed since base: commits, staged and unstaged edits, and untracked files.
func ChangedPaths(repo, base string) ([]string, error) {
	seen := map[string]bool{}
	for _, args := range [][]string{
		{"diff", "--name-only", base},
		{"ls-files", "--others", "--exclude-standard"},
	} {
		out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).Output()
		if err != nil {
			return nil, fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
		}
		for _, l := range strings.Split(strings.TrimSpace(string(out)), "\n") {
			if l != "" {
				seen[l] = true
			}
		}
	}
	paths := make([]string, 0, len(seen))
	for p := range seen {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	return paths, nil
}
