package claude

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/pavp/bushi/internal/check"
)

// ancestorMemoryFinding reports the home's memory files a non-default config directory still loads: Claude
// Code reads memory files from every directory above the project, so under $HOME a separate instance picks
// up the default instance's ~/.claude/CLAUDE.md, and the home's CLAUDE.md or AGENTS.md, as project memory.
func (a Adapter) ancestorMemoryFinding(layers []settingsFile) check.Finding {
	f := check.Finding{ID: "ancestor-memory", Level: check.OK, Consumers: []check.Consumer{check.Doctor},
		Message: "no memory file of another setup loads as project memory"}
	home, cwd := realPath(a.Home), realPath(a.Cwd)
	if home == "" || realPath(a.Root.Dir) == filepath.Join(home, ".claude") || cwd != home && !strings.HasPrefix(cwd, home+string(filepath.Separator)) {
		return f
	}
	var excludes []string
	for _, l := range layers {
		list, _ := l.doc["claudeMdExcludes"].([]any)
		for _, p := range list {
			if s, ok := p.(string); ok {
				excludes = append(excludes, s)
			}
		}
	}
	var loaded []string
	for _, p := range []string{filepath.Join(home, ".claude", "CLAUDE.md"), filepath.Join(home, "CLAUDE.md"), filepath.Join(home, "AGENTS.md")} {
		if _, err := os.Stat(p); err == nil && !matchesAny(p, excludes) {
			loaded = append(loaded, p)
		}
	}
	if len(loaded) == 0 {
		return f
	}
	list, _ := json.Marshal(loaded)
	f.Level, f.Consumers = check.Warn, []check.Consumer{check.Install, check.Doctor}
	f.Message = fmt.Sprintf("Claude Code loads %s as project memory in every project under %s, mixing another setup's instructions into this config directory's sessions", strings.Join(loaded, ", "), home)
	f.Remedy = fmt.Sprintf(`add them to claudeMdExcludes in %s: "claudeMdExcludes": %s`, filepath.Join(a.Root.Dir, "settings.json"), list)
	return f
}

func matchesAny(path string, patterns []string) bool {
	for _, p := range patterns {
		if ok, _ := filepath.Match(p, path); ok {
			return true
		}
	}
	return false
}

func realPath(p string) string {
	if p == "" {
		return ""
	}
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return filepath.Clean(p)
}
