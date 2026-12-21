package install

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/pavp/bushi/internal/engram"
	"github.com/pavp/bushi/internal/execrun"

	"github.com/pavp/bushi/internal/agents/pi"
)

func TestARuntimeWithoutAnEngramSetupRunsNoEngramStep(t *testing.T) {
	var calls [][]string
	opts := Options{
		Adapter:   pi.Adapter{Dir: t.TempDir(), Version: func(context.Context) (string, error) { return pi.MinVersion, nil }},
		BushiPath: "/opt/bin/bushi",
		Out:       &bytes.Buffer{},
		RecordDir: filepath.Join(t.TempDir(), "record"),
		Engram: engram.Deps{
			Run: func(_ context.Context, argv []string, _ time.Duration) (execrun.Result, error) {
				calls = append(calls, argv)
				return execrun.Result{Stdout: []byte("engram 3.8.0\n")}, nil
			},
			LookPath: func(string) (string, error) { return "/usr/local/bin/engram", nil },
		},
	}
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 0 {
		t.Errorf("install ran engram steps for a runtime with no Engram setup: %q", calls)
	}
}

func TestAPiInstallAddsThePackageBesideTheUsersAndUninstallRestoresThem(t *testing.T) {
	dir := t.TempDir()
	settings := filepath.Join(dir, "settings.json")
	original := `{"defaultProvider": "claude-bridge", "packages": ["npm:pi-claude-bridge@0.13.3"]}`
	if err := os.WriteFile(settings, []byte(original), 0o644); err != nil {
		t.Fatal(err)
	}
	opts := Options{
		Adapter:   pi.Adapter{Dir: dir, Version: func(context.Context) (string, error) { return pi.MinVersion, nil }},
		BushiPath: "/opt/bin/bushi",
		Out:       &bytes.Buffer{},
		RecordDir: filepath.Join(t.TempDir(), "record"),
	}
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	var got struct {
		DefaultProvider string   `json:"defaultProvider"`
		Packages        []string `json:"packages"`
	}
	data, _ := os.ReadFile(settings)
	if err := json.Unmarshal(data, &got); err != nil {
		t.Fatal(err)
	}
	if got.DefaultProvider != "claude-bridge" || len(got.Packages) != 2 || got.Packages[0] != "npm:pi-claude-bridge@0.13.3" || got.Packages[1] != pi.PackageSource {
		t.Fatalf("settings after install = %s", data)
	}
	for _, f := range []string{"package.json", filepath.Join("skills", "bushi-evidence", "SKILL.md")} {
		if _, err := os.Stat(filepath.Join(dir, "bushi", "package", f)); err != nil {
			t.Errorf("package file %s: %v", f, err)
		}
	}
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	data, _ = os.ReadFile(settings)
	got.Packages = nil
	if err := json.Unmarshal(data, &got); err != nil || len(got.Packages) != 1 || got.Packages[0] != "npm:pi-claude-bridge@0.13.3" || got.DefaultProvider != "claude-bridge" {
		t.Errorf("settings after uninstall = %s (%v)", data, err)
	}
	if _, err := os.Stat(filepath.Join(dir, "bushi")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("uninstall left the package directory (%v)", err)
	}
}
