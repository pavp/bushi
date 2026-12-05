package claude

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/pavp/bushi/internal/check"
	"github.com/pavp/bushi/internal/content"
)

// MinVersion is advisory: install warns below it and proceeds. Bump it only together with the
// evidence in docs/feature-decisions.md (Install pipeline).
const MinVersion = "2.1.328"

const versionTimeout = 3 * time.Second

// CommandVersion runs `claude --version` with a short timeout.
func CommandVersion(ctx context.Context) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, versionTimeout)
	defer cancel()
	out, err := exec.CommandContext(ctx, "claude", "--version").Output()
	return string(out), err
}

var semver = regexp.MustCompile(`\b(\d+)\.(\d+)\.(\d+)\b`)

func parseVersion(s string) ([3]int, bool) {
	m := semver.FindStringSubmatch(s)
	if m == nil {
		return [3]int{}, false
	}
	var v [3]int
	for i := range v {
		v[i], _ = strconv.Atoi(m[i+1])
	}
	return v, true
}

func less(a, b [3]int) bool {
	for i := range a {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return false
}

// RuntimeChecks reports conditions Bushi warns about but never blocks on.
func (a Adapter) RuntimeChecks(bushiPath string) []check.Finding {
	var out []check.Finding
	if a.Version != nil {
		out = append(out, versionFinding(a.Version))
	}
	if a.Getenv != nil && a.GOOS == "darwin" {
		out = append(out, spellingFinding(a.Getenv("CLAUDE_CONFIG_DIR"), a.Home))
	}
	if a.Cwd != "" {
		layers, problems := a.settingsLayers()
		out = append(out, problems...)
		out = append(out, outputStyleFinding(layers), hooksEnabledFinding(layers), permissionModeFinding(layers))
		out = append(out, a.context7Findings(layers)...)
		out = append(out, a.agentShadowingFindings()...)
		out = append(out, overrideFindings(a.Root.Dir, layers)...)
		out = append(out, a.ancestorMemoryFinding(layers))
	}
	out = append(out, existingConfigFindings(a.Root.Dir, a.Home)...)
	return append(out, samePurposeSkillFindings(a.Root.Dir)...)
}

// samePurposeSkillFindings reports unprefixed skills that do what a Bushi skill does; both load, and Bushi never touches them.
func samePurposeSkillFindings(dir string) []check.Finding {
	skills, err := content.Skills(content.DefaultThresholds)
	if err != nil {
		return nil
	}
	out := []check.Finding{}
	for _, s := range skills {
		other := filepath.Join(dir, "skills", strings.TrimPrefix(s.Name, "bushi-"))
		if _, err := os.Stat(other); err == nil {
			out = append(out, check.Finding{ID: "same-purpose-skill", Level: check.Warn, Consumers: []check.Consumer{check.Install, check.Doctor},
				Message: fmt.Sprintf("%s covers the same purpose as Bushi's %s and both will load; Bushi leaves it in place", other, s.Name),
				Remedy:  fmt.Sprintf("remove or rename %s to load only Bushi's", other)})
		}
	}
	if len(out) == 0 {
		out = append(out, check.Finding{ID: "same-purpose-skill", Level: check.OK, Consumers: []check.Consumer{check.Doctor}, Message: "no skill duplicates a Bushi skill"})
	}
	return out
}

func versionFinding(version func(context.Context) (string, error)) check.Finding {
	f := check.Finding{ID: "claude-version", Level: check.Warn, Consumers: []check.Consumer{check.Install, check.Doctor}}
	raw, err := version(context.Background())
	if err != nil {
		f.Message = fmt.Sprintf("could not read the Claude Code version (claude --version: %v)", err)
		f.Remedy = fmt.Sprintf("put Claude Code %s or later on PATH", MinVersion)
		return f
	}
	got, ok := parseVersion(raw)
	if !ok {
		f.Message = fmt.Sprintf("could not parse the Claude Code version from %q", strings.TrimSpace(raw))
		f.Remedy = fmt.Sprintf("check that claude --version prints a version; Bushi needs %s or later", MinVersion)
		return f
	}
	min, _ := parseVersion(MinVersion)
	if less(got, min) {
		f.Message = fmt.Sprintf("Claude Code %d.%d.%d is older than %s, the minimum Bushi supports", got[0], got[1], got[2], MinVersion)
		f.Remedy = "update Claude Code"
		return f
	}
	f.Level, f.Consumers, f.Message = check.OK, []check.Consumer{check.Doctor}, fmt.Sprintf("Claude Code %d.%d.%d", got[0], got[1], got[2])
	return f
}

const isolationAdvice = "for a clean setup, install into an isolated config directory: CLAUDE_CONFIG_DIR=~/.claude-bushi bushi install"

func existingConfigFindings(dir, home string) []check.Finding {
	consumers := []check.Consumer{check.Install, check.Doctor}
	var out []check.Finding
	if data, err := os.ReadFile(filepath.Join(dir, "CLAUDE.md")); err == nil && len(strings.TrimSpace(string(data))) > 0 {
		f := check.Finding{ID: "existing-instructions", Level: check.Warn, Consumers: consumers, Message: fmt.Sprintf(
			"%s already holds instructions (about %d tokens) that load alongside Bushi's; Bushi does not migrate or remove them",
			filepath.Join(dir, "CLAUDE.md"), len(data)/4)}
		// Only the default directory is shared with the user's own setup; any other one is already isolated.
		if def, err := ResolveRoot(func(string) string { return "" }, home); err == nil {
			if real, err := resolve(dir); err == nil && real == def.Dir {
				f.Remedy = isolationAdvice
			}
		}
		out = append(out, f)
	} else {
		out = append(out, check.Finding{ID: "existing-instructions", Level: check.OK, Consumers: []check.Consumer{check.Doctor}, Message: "no instructions in " + filepath.Join(dir, "CLAUDE.md")})
	}
	if n, err := foreignHooks(filepath.Join(dir, "settings.json")); err == nil && n > 0 {
		// Other tools (a terminal app, an editor) add their own hooks on purpose: report them, but there is nothing to fix.
		out = append(out, check.Finding{ID: "foreign-hooks", Level: check.OK, Consumers: []check.Consumer{check.Doctor}, Message: fmt.Sprintf(
			"%s has %d hook command(s) from other tools; Bushi leaves them as they are", filepath.Join(dir, "settings.json"), n)})
	} else if err == nil {
		out = append(out, check.Finding{ID: "foreign-hooks", Level: check.OK, Consumers: []check.Consumer{check.Doctor}, Message: "no hooks Bushi does not own"})
	}
	return out
}

// foreignHooks counts hook commands that are not a bushi binary's `hook`, wherever it lives; an unreadable file counts none,
// since install reports malformed settings on its own.
func foreignHooks(path string) (int, error) {
	data, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	var settings struct {
		Hooks map[string][]struct {
			Hooks []struct {
				Command string `json:"command"`
			} `json:"hooks"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(data, &settings); err != nil {
		return 0, err
	}
	n := 0
	for _, groups := range settings.Hooks {
		for _, g := range groups {
			for _, h := range g.Hooks {
				if !content.IsBushiHookCommand(h.Command) {
					n++
				}
			}
		}
	}
	return n, nil
}
