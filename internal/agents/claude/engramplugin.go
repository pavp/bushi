package claude

import (
	"encoding/json"
	"os"
	"path/filepath"
)

const engramPluginKey = "engram@engram"

// EngramPluginUninstall removes the plugin but keeps its data, which plain uninstall would delete.
func (a Adapter) EngramPluginUninstall() []string {
	return []string{"claude", "plugin", "uninstall", engramPluginKey, "--keep-data"}
}

// EngramPlugin reports the Engram plugin version Claude Code has installed in this config directory.
// An unreadable registry counts as absent, so Bushi never claims a plugin it cannot see.
func (a Adapter) EngramPlugin() (string, bool) {
	data, err := os.ReadFile(filepath.Join(a.Root.Dir, "plugins", "installed_plugins.json"))
	if err != nil {
		return "", false
	}
	var reg struct {
		Plugins map[string][]struct {
			Version string `json:"version"`
		} `json:"plugins"`
	}
	if json.Unmarshal(data, &reg) != nil || len(reg.Plugins[engramPluginKey]) == 0 {
		return "", false
	}
	return reg.Plugins[engramPluginKey][0].Version, true
}
