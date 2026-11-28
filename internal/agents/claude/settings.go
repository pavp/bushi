package claude

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/pavp/bushi/internal/check"
	"github.com/pavp/bushi/internal/content"
)

// ManagedDir is the system directory of file-based managed settings for goos, empty when unknown.
func ManagedDir(goos string) string {
	switch goos {
	case "darwin":
		return "/Library/Application Support/ClaudeCode"
	case "linux":
		return "/etc/claude-code"
	}
	return ""
}

type settingsFile struct {
	scope string
	path  string
	doc   map[string]any
}

// settingsLayers returns the settings files doctor can see, highest precedence first. It is best-effort:
// --settings, MDM profiles and server-managed settings are invisible to it.
func (a Adapter) settingsLayers() ([]settingsFile, []check.Finding) {
	var paths []settingsFile
	if a.ManagedDir != "" {
		paths = append(paths, settingsFile{scope: "managed settings", path: filepath.Join(a.ManagedDir, "managed-settings.json")})
		dropIns, _ := filepath.Glob(filepath.Join(a.ManagedDir, "managed-settings.d", "*.json"))
		sort.Sort(sort.Reverse(sort.StringSlice(dropIns)))
		for _, p := range dropIns {
			paths = append(paths, settingsFile{scope: "managed settings", path: p})
		}
	}
	paths = append(paths,
		settingsFile{scope: "project local settings", path: filepath.Join(repoRoot(a.Cwd), ".claude", "settings.local.json")},
		settingsFile{scope: "shared project settings", path: filepath.Join(a.Cwd, ".claude", "settings.json")},
		settingsFile{scope: "user settings", path: filepath.Join(a.Root.Dir, "settings.json")})
	var out []settingsFile
	var problems []check.Finding
	for _, s := range paths {
		data, err := os.ReadFile(s.path)
		if err != nil {
			continue
		}
		if err := json.Unmarshal(data, &s.doc); err != nil {
			problems = append(problems, check.Finding{ID: "settings-files", Level: check.Warn, Consumers: []check.Consumer{check.Doctor},
				Message: fmt.Sprintf("%s is not valid JSON (%v); Claude Code reports it as a settings error", s.path, err), Remedy: "fix the JSON in that file"})
			continue
		}
		out = append(out, s)
	}
	return out, problems
}

// repoRoot is where Claude Code keeps settings.local.json: the git repository root, else dir itself.
func repoRoot(dir string) string {
	for d := dir; ; d = filepath.Dir(d) {
		if _, err := os.Stat(filepath.Join(d, ".git")); err == nil {
			return d
		}
		if filepath.Dir(d) == d {
			return dir
		}
	}
}

// effective returns the value of a key path from the highest layer that sets it.
func effective(layers []settingsFile, path ...string) (any, *settingsFile) {
	for i := range layers {
		var v any = layers[i].doc
		for _, k := range path {
			m, ok := v.(map[string]any)
			if !ok {
				v = nil
				break
			}
			v = m[k]
		}
		if v != nil {
			return v, &layers[i]
		}
	}
	return nil, nil
}

var sessionAndDoctor = []check.Consumer{check.Doctor, check.SessionStart}

func outputStyleFinding(layers []settingsFile) check.Finding {
	f := check.Finding{ID: "output-style", Level: check.OK, Consumers: sessionAndDoctor}
	v, from := effective(layers, "outputStyle")
	switch {
	case from == nil:
		f.Level, f.Message = check.Warn, "outputStyle is not set in any settings file doctor can read, so Bushi's working instructions do not load"
		f.Remedy = "run bushi install"
	case v != styleName:
		f.Level = check.Warn
		f.Message = fmt.Sprintf("outputStyle resolves to %v from %s (%s), so Bushi's working instructions do not load", v, from.scope, from.path)
		f.Remedy = "remove outputStyle from " + from.path
	default:
		f.Message = fmt.Sprintf("outputStyle is %s, from %s (%s)", styleName, from.scope, from.path)
	}
	return f
}

func hooksEnabledFinding(layers []settingsFile) check.Finding {
	f := check.Finding{ID: "hooks-enabled", Level: check.OK, Consumers: []check.Consumer{check.Doctor}, Message: "hooks are enabled"}
	for _, key := range []string{"disableAllHooks", "allowManagedHooksOnly"} {
		if v, from := effective(layers, key); v == true {
			f.Level = check.Fail
			f.Message = fmt.Sprintf("%s is true in %s (%s), so Bushi's hooks never run", key, from.scope, from.path)
			f.Remedy = "remove " + key + " from " + from.path + ", or ask whoever manages it"
			return f
		}
	}
	return f
}

// shadowedAllowFindings reports allow rules a Bushi ask rule always overrides, since rules evaluate deny, then
// ask, then allow: an allow equal to an ask rule, or a literal Bash command an ask rule covers.
func shadowedAllowFindings(layers []settingsFile) []check.Finding {
	consumers := []check.Consumer{check.Doctor}
	var out []check.Finding
	for _, l := range layers {
		perms, _ := l.doc["permissions"].(map[string]any)
		allows, _ := perms["allow"].([]any)
		for _, v := range allows {
			allow, _ := v.(string)
			for _, g := range content.Guards() {
				if ask := askRule(g); allow == ask || coveredLiteral(ask, allow) {
					out = append(out, check.Finding{ID: "permissions-allow", Level: check.Warn, Consumers: consumers,
						Message: fmt.Sprintf("allow rule %s in %s never applies: Bushi's ask rule %s prompts first", allow, l.path, ask),
						Remedy:  "remove it from " + l.path + "; Bushi's guard keeps asking"})
					break
				}
			}
		}
	}
	if len(out) == 0 {
		out = append(out, check.Finding{ID: "permissions-allow", Level: check.OK, Consumers: consumers, Message: "no allow rule is shadowed by a Bushi ask rule"})
	}
	return out
}

// coveredLiteral reports whether allow is a wildcard-free Bash rule whose command the ask rule's pattern matches.
func coveredLiteral(ask, allow string) bool {
	if !strings.HasPrefix(allow, "Bash(") || !strings.HasSuffix(allow, ")") || strings.Contains(allow, "*") {
		return false
	}
	pattern := "^" + strings.ReplaceAll(regexp.QuoteMeta(strings.TrimSuffix(strings.TrimPrefix(ask, "Bash("), ")")), `\*`, ".*") + "$"
	ok, _ := regexp.MatchString(pattern, strings.TrimSuffix(strings.TrimPrefix(allow, "Bash("), ")"))
	return ok
}

func permissionModeFinding(layers []settingsFile) check.Finding {
	f := check.Finding{ID: "permissions-mode", Level: check.OK, Consumers: []check.Consumer{check.Doctor}}
	const headless = "in claude -p sessions an ask rule denies the command instead of prompting"
	mode, from := effective(layers, "permissions", "defaultMode")
	switch {
	case mode == "dontAsk":
		f.Level = check.Warn
		f.Message = fmt.Sprintf("permissions.defaultMode is dontAsk in %s (%s), so Bushi's ask rules deny guarded commands instead of prompting; %s too", from.scope, from.path, headless)
		f.Remedy = "pick another defaultMode if you want the guards to prompt"
	case from != nil:
		f.Message = fmt.Sprintf("permissions.defaultMode is %v; %s", mode, headless)
	default:
		f.Message = "permissions.defaultMode is not set; " + headless
	}
	return f
}

// agentShadowingFindings reports project agents named like Bushi's: project agents take precedence over user agents.
func (a Adapter) agentShadowingFindings() []check.Finding {
	agents, err := content.Agents(content.DefaultThresholds, content.Features{})
	if err != nil {
		return nil
	}
	dir := filepath.Join(a.Cwd, ".claude", "agents")
	var names []string
	for _, ag := range agents {
		if _, err := os.Stat(filepath.Join(dir, ag.Name+".md")); err == nil {
			names = append(names, ag.Name)
		}
	}
	if len(names) == 0 {
		return []check.Finding{{ID: "agent-shadowing", Level: check.OK, Consumers: sessionAndDoctor, Message: "no project agent overrides a Bushi agent in " + dir}}
	}
	return []check.Finding{{ID: "agent-shadowing", Level: check.Warn, Consumers: sessionAndDoctor,
		Message: fmt.Sprintf("project agents in %s override Bushi's: %s", dir, strings.Join(names, ", ")),
		Remedy:  "rename or remove them in this project to use Bushi's"}}
}
