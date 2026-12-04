package install

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/agents/claude"
)

const mcpRemove = "claude mcp remove engram --scope user"

func editJSON(t *testing.T, path string, f func(map[string]any)) {
	t.Helper()
	doc := map[string]any{}
	if data, err := os.ReadFile(path); err == nil {
		if err := json.Unmarshal(data, &doc); err != nil {
			t.Fatal(err)
		}
	}
	f(doc)
	data, _ := json.MarshalIndent(doc, "", "  ")
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func sub(m map[string]any, k string) map[string]any {
	if v, ok := m[k].(map[string]any); ok {
		return v
	}
	v := map[string]any{}
	m[k] = v
	return v
}

// engramSetupWrites mimics what the live probe saw engram setup write.
func engramSetupWrites(t *testing.T, configDir string) {
	writePluginRegistry(t, configDir)
	editJSON(t, filepath.Join(configDir, "settings.json"), func(d map[string]any) {
		sub(d, "enabledPlugins")["engram@engram"] = true
		sub(d, "extraKnownMarketplaces")["engram"] = map[string]any{"source": map[string]any{"source": "github", "repo": "Gentleman-Programming/engram"}}
		perms := sub(d, "permissions")
		allow, _ := perms["allow"].([]any)
		for _, r := range []any{"mcp__engram__mem_save", "mcp__plugin_engram_engram__mem_save"} {
			if !containsAny(allow, r) {
				allow = append(allow, r)
			}
		}
		perms["allow"] = allow
	})
	editJSON(t, filepath.Join(configDir, ".claude.json"), func(d map[string]any) {
		sub(d, "mcpServers")["engram"] = map[string]any{"type": "stdio", "command": "/b/engram", "args": []any{"mcp", "--tools=agent"}}
	})
}

func adapterAt(dir string) claude.Adapter {
	return claude.Adapter{Root: claude.Root{Dir: dir, ClaudeJSON: filepath.Join(dir, ".claude.json")}}
}

func containsAny(list []any, v any) bool {
	for _, x := range list {
		if x == v {
			return true
		}
	}
	return false
}

func readJSON(t *testing.T, path string) map[string]any {
	t.Helper()
	doc := map[string]any{}
	data, err := os.ReadFile(path)
	if err != nil {
		return doc
	}
	json.Unmarshal(data, &doc)
	return doc
}

func TestUninstallRemovesTheKeysEngramSetupAdded(t *testing.T) {
	t.Parallel()
	opts := withRecord(t, setup(t))
	dir := opts.Adapter.ConfigDir()
	fake := &fakeEngram{present: true, mode: "full", onSetup: func() { engramSetupWrites(t, dir) }}
	opts.Engram = fake.deps()
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	opts.Out = &out
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	s := readJSON(t, filepath.Join(dir, "settings.json"))
	for _, k := range []string{"enabledPlugins", "extraKnownMarketplaces"} {
		if _, ok := s[k]; ok {
			t.Errorf("settings.json keeps %s: %v", k, s[k])
		}
	}
	if allow, _ := sub(s, "permissions")["allow"].([]any); len(allow) != 1 || allow[0] != "Bash(ls)" {
		t.Errorf("allow = %v, want only the user's Bash(ls)", allow)
	}
	if !contains(fake.calls, mcpRemove) {
		t.Errorf("calls = %v, want %q", fake.calls, mcpRemove)
	}
	if !strings.Contains(out.String(), "remove           engram.settings.extraKnownMarketplaces.engram") {
		t.Errorf("plan:\n%s", out.String())
	}
}

func TestUninstallLeavesNoEmptyContainerSetupOrBushiCreated(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	opts := withRecord(t, setup(t))
	opts.Adapter = adapterAt(dir)
	fake := &fakeEngram{present: true, mode: "full", configDir: dir, onSetup: func() { engramSetupWrites(t, dir) }}
	opts.Engram = fake.deps()
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if s := readJSON(t, filepath.Join(dir, "settings.json")); len(s) != 0 {
		t.Errorf("settings.json left %v", s)
	}
	if c := readJSON(t, filepath.Join(dir, ".claude.json")); c["mcpServers"] != nil {
		t.Errorf(".claude.json left mcpServers %v", c["mcpServers"])
	}
}

func TestUninstallKeepsEngramKeysTheUserHadOrChanged(t *testing.T) {
	t.Parallel()
	opts := withRecord(t, setup(t))
	dir := opts.Adapter.ConfigDir()
	editJSON(t, filepath.Join(dir, "settings.json"), func(d map[string]any) {
		sub(d, "permissions")["allow"] = []any{"mcp__engram__mem_save"}
	})
	editJSON(t, filepath.Join(dir, ".claude.json"), func(d map[string]any) {
		sub(d, "mcpServers")["engram"] = map[string]any{"command": "/mine/engram"}
	})
	fake := &fakeEngram{present: true, mode: "full", onSetup: func() { engramSetupWrites(t, dir) }}
	opts.Engram = fake.deps()
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	editJSON(t, filepath.Join(dir, "settings.json"), func(d map[string]any) {
		sub(d, "extraKnownMarketplaces")["engram"] = map[string]any{"source": "mine"}
	})
	var out bytes.Buffer
	opts.Out = &out
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	s := readJSON(t, filepath.Join(dir, "settings.json"))
	allow, _ := sub(s, "permissions")["allow"].([]any)
	if len(allow) != 1 || allow[0] != "mcp__engram__mem_save" {
		t.Errorf("allow = %v, want only the user's rule", allow)
	}
	if _, ok := sub(s, "extraKnownMarketplaces")["engram"]; !ok {
		t.Error("removed a marketplace entry the user changed")
	}
	if !strings.Contains(out.String(), "keep             engram.settings.extraKnownMarketplaces.engram") {
		t.Errorf("plan:\n%s", out.String())
	}
	if contains(fake.calls, mcpRemove) {
		t.Error("removed an MCP entry the user had before setup")
	}
}
