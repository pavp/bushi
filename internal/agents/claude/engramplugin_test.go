package claude

import (
	"os"
	"path/filepath"
	"testing"
)

func TestEngramPluginReadsTheInstalledPluginsRegistry(t *testing.T) {
	dir := t.TempDir()
	a := Adapter{Root: Root{Dir: dir}}
	if v, ok := a.EngramPlugin(); ok || v != "" {
		t.Errorf("no registry: %q, %v", v, ok)
	}
	os.MkdirAll(filepath.Join(dir, "plugins"), 0o755)
	reg := filepath.Join(dir, "plugins", "installed_plugins.json")
	os.WriteFile(reg, []byte(`{"version":2,"plugins":{"other@x":[{"version":"1.0.0"}]}}`), 0o644)
	if _, ok := a.EngramPlugin(); ok {
		t.Error("found engram among other plugins")
	}
	os.WriteFile(reg, []byte(`{"version":2,"plugins":{"engram@engram":[{"scope":"user","version":"0.1.28"}]}}`), 0o644)
	if v, ok := a.EngramPlugin(); !ok || v != "0.1.28" {
		t.Errorf("engram plugin = %q, %v", v, ok)
	}
	os.WriteFile(reg, []byte(`{not json`), 0o644)
	if _, ok := a.EngramPlugin(); ok {
		t.Error("malformed registry reported a plugin")
	}
}
