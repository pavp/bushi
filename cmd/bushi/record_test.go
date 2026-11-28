package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/pavp/bushi/internal/globalrecord"
)

// TestMain keeps every test in this package off the developer's real ~/.bushi.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "bushi-home-")
	if err != nil {
		panic(err)
	}
	os.Setenv(globalrecord.HomeEnv, dir)
	code := m.Run()
	os.RemoveAll(dir)
	os.Exit(code)
}

func TestInstallAndUninstallKeepTheGlobalRecord(t *testing.T) {
	home := t.TempDir()
	t.Setenv(globalrecord.HomeEnv, home)
	configDir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("CLAUDE_CONFIG_DIR", configDir)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"install"}, &stdout, &stderr); code != 0 {
		t.Fatalf("install exit %d: %s", code, stderr.String())
	}
	r, err := globalrecord.Load(home)
	if err != nil || len(r.Installs) != 1 || r.Installs[0].ConfigDir != configDir || r.Installs[0].Runtime != "claude-code" {
		t.Fatalf("record after install = %+v, %v", r, err)
	}
	if code := run([]string{"uninstall", "--yes"}, &stdout, &stderr); code != 0 {
		t.Fatalf("uninstall exit %d: %s", code, stderr.String())
	}
	if r, err = globalrecord.Load(home); err != nil || len(r.Installs) != 0 {
		t.Fatalf("record after uninstall = %+v, %v", r, err)
	}
}

func TestARelativeBushiHomeFailsTheInstall(t *testing.T) {
	t.Setenv(globalrecord.HomeEnv, "relative")
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	var stdout, stderr bytes.Buffer
	if code := run([]string{"install"}, &stdout, &stderr); code != 1 || !bytes.Contains(stderr.Bytes(), []byte("BUSHI_HOME must be an absolute path")) {
		t.Errorf("exit %d, stderr %q", code, stderr.String())
	}
}
