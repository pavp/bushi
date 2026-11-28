package claude

import (
	"encoding/json"
	"os"
	"path/filepath"

	"github.com/pavp/bushi/internal/manifest"
)

const engramPluginKey = "engram@engram"

// EngramSetupKeys are the settings entries engram setup writes besides the plugin itself.
func (a Adapter) EngramSetupKeys() []manifest.Entry {
	settings := filepath.Join(a.Root.Dir, "settings.json")
	return []manifest.Entry{
		{ID: "engram.settings.enabledPlugins." + engramPluginKey, Kind: manifest.KindJSON, File: settings, JSONPath: []string{"enabledPlugins", engramPluginKey}},
		{ID: "engram.settings.extraKnownMarketplaces.engram", Kind: manifest.KindJSON, File: settings, JSONPath: []string{"extraKnownMarketplaces", "engram"}},
	}
}

// EngramAllowRules locates the permissions.allow rules setup adds for both Engram tool prefixes.
func (a Adapter) EngramAllowRules() (file string, path []string, prefixes []string) {
	return filepath.Join(a.Root.Dir, "settings.json"), []string{"permissions", "allow"}, []string{"mcp__engram__", "mcp__plugin_engram_engram__"}
}

// EngramMCP is the direct server entry setup registers through the claude CLI, and the command that removes it.
func (a Adapter) EngramMCP() (manifest.Entry, []string) {
	return manifest.Entry{ID: "engram.mcp", Kind: manifest.KindJSON, File: a.Root.ClaudeJSON, JSONPath: []string{"mcpServers", "engram"}},
		[]string{"claude", "mcp", "remove", "engram", "--scope", "user"}
}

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
