package install

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/manifest"
)

func writeBushiConfig(t *testing.T, dir, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "bushi"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bushi", "config.json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestInstallRendersThresholdsFromConfig(t *testing.T) {
	t.Parallel()
	opts := setup(t)
	writeBushiConfig(t, opts.Adapter.ConfigDir(), `{"schema": 1, "thresholds": {"sliceBudget": 7777}}`)
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	style := read(t, filepath.Join(opts.Adapter.ConfigDir(), "output-styles", "bushi.md"))
	if !bytes.Contains(style, []byte("7777")) {
		t.Error("output style does not render the configured slice budget")
	}
}

func TestInstallFailsBeforeAnyWriteOnBadConfig(t *testing.T) {
	t.Parallel()
	opts := setup(t)
	writeBushiConfig(t, opts.Adapter.ConfigDir(), `{"schema": 1, "thresholds": {"sliceBudegt": 600}}`)
	err := Install(opts)
	if err == nil || !strings.Contains(err.Error(), "sliceBudegt") {
		t.Fatalf("Install err = %v, want it to name the unknown key", err)
	}
	if got := read(t, filepath.Join(opts.Adapter.ConfigDir(), "settings.json")); string(got) != fixtureSettings {
		t.Errorf("settings.json changed:\n%s", got)
	}
	if _, err := os.Stat(filepath.Join(opts.Adapter.ConfigDir(), "output-styles")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("output style written despite the bad config: %v", err)
	}
	if _, err := os.Stat(manifest.Path(opts.Adapter.ConfigDir())); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("manifest written despite the bad config: %v", err)
	}
}

func TestUninstallIgnoresABadConfig(t *testing.T) {
	t.Parallel()
	opts := setup(t)
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	writeBushiConfig(t, opts.Adapter.ConfigDir(), `not json`)
	if err := Uninstall(opts); err != nil {
		t.Fatalf("Uninstall with a bad config: %v", err)
	}
	if got := read(t, filepath.Join(opts.Adapter.ConfigDir(), "settings.json")); string(got) != fixtureSettings {
		t.Errorf("settings.json not restored:\n%s", got)
	}
}
