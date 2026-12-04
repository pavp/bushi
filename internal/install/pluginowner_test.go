package install

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/pavp/bushi/internal/manifest"
)

func writePluginRegistry(t *testing.T, configDir string) {
	t.Helper()
	os.MkdirAll(filepath.Join(configDir, "plugins"), 0o755)
	if err := os.WriteFile(filepath.Join(configDir, "plugins", "installed_plugins.json"), []byte(`{"version":2,"plugins":{"engram@engram":[{"version":"0.1.28"}]}}`), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSetupThatAddsThePluginRecordsOwnershipAndVersion(t *testing.T) {
	t.Parallel()
	opts := withRecord(t, setup(t))
	fake := &fakeEngram{present: true, onSetup: func() { writePluginRegistry(t, opts.Adapter.ConfigDir()) }}
	opts.Engram = fake.deps()
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	m, err := manifest.Load(opts.Adapter.ConfigDir())
	if err != nil {
		t.Fatal(err)
	}
	if m.Schema != 3 || m.Engram == nil || !m.Engram.PluginOwned || m.Engram.SetupVersion != "3.7.2" {
		t.Errorf("manifest engram = %+v (schema %d)", m.Engram, m.Schema)
	}
	fake.onSetup = nil
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if m, _ := manifest.Load(opts.Adapter.ConfigDir()); m.Engram == nil || !m.Engram.PluginOwned {
		t.Errorf("a later run dropped plugin ownership: %+v", m.Engram)
	}
}

func TestAPluginPresentBeforeSetupIsNotBushis(t *testing.T) {
	t.Parallel()
	opts := withRecord(t, setup(t))
	writePluginRegistry(t, opts.Adapter.ConfigDir())
	fake := &fakeEngram{present: true}
	opts.Engram = fake.deps()
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	m, _ := manifest.Load(opts.Adapter.ConfigDir())
	if m.Engram == nil || m.Engram.PluginOwned || m.Engram.SetupVersion != "3.7.2" {
		t.Errorf("manifest engram = %+v", m.Engram)
	}
}

func TestASchemaTwoManifestStillLoads(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()
	os.MkdirAll(filepath.Join(dir, "bushi"), 0o700)
	os.WriteFile(manifest.Path(dir), []byte(`{"schema":2,"runtime":"claude-code","artifacts":[]}`), 0o600)
	m, err := manifest.Load(dir)
	if err != nil || m.Engram != nil {
		t.Errorf("schema 2 = %+v, %v", m, err)
	}
}
