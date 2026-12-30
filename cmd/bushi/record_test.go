package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/pavp/bushi/internal/globalrecord"
)

// TestMain keeps every test in this package off the developer's real ~/.bushi and ~/.engram and the OpenCode
// directory their shell names, and puts a fake engram first on PATH so no test installs engram with brew or
// from the network.
func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "bushi-home-")
	if err != nil {
		panic(err)
	}
	os.Setenv(globalrecord.HomeEnv, dir)
	os.Setenv("ENGRAM_DATA_DIR", filepath.Join(dir, "engram-data"))
	os.Unsetenv("OPENCODE_CONFIG_DIR")
	os.Unsetenv("XDG_CONFIG_HOME")
	// Read from the environment before TestMain runs, so unsetting the variable does not clear it.
	shellOpenCodeDir = ""
	// Port 1 refuses at once, so no test reads the developer's running Engram server.
	os.Setenv("ENGRAM_URL", "http://127.0.0.1:1")
	engramNewer = func(context.Context) (string, string, bool) { return "", "", false }
	bin := filepath.Join(dir, "fakebin")
	if err := os.MkdirAll(bin, 0o755); err != nil {
		panic(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "engram"), []byte("#!/bin/sh\ncase \"$1\" in version) echo engram 3.7.2 ;; protocol-mode) echo full ;;\n"+
		"setup) [ \"$2\" != opencode ] || { mkdir -p \"$XDG_CONFIG_HOME/opencode/plugins\" && cd \"$XDG_CONFIG_HOME/opencode\" && echo plugin > plugins/engram.ts && echo '{}' > opencode.json; } ;; esac\n"), 0o755); err != nil {
		panic(err)
	}
	os.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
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

func TestRemoveEngramIsAcceptedAndNotImpliedByYes(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	var stdout, stderr bytes.Buffer
	if code := run([]string{"install"}, &stdout, &stderr); code != 0 {
		t.Fatalf("install exit %d: %s", code, stderr.String())
	}
	stdout.Reset()
	if code := run([]string{"uninstall", "--dry-run", "--remove-engram"}, &stdout, &stderr); code != 0 || !bytes.Contains(stdout.Bytes(), []byte("engram stays: Bushi did not install it")) {
		t.Errorf("--remove-engram dry run: exit %d, stdout:\n%s", code, stdout.String())
	}
	stdout.Reset()
	if code := run([]string{"uninstall", "--yes"}, &stdout, &stderr); code != 0 || bytes.Contains(stdout.Bytes(), []byte("engram stays")) {
		t.Errorf("--yes alone touched engram: exit %d, stdout:\n%s", code, stdout.String())
	}
}

func TestDoctorAllReportsEveryRecordedInstall(t *testing.T) {
	t.Setenv(globalrecord.HomeEnv, t.TempDir())
	var dirs []string
	for i := 0; i < 2; i++ {
		dir, _ := filepath.EvalSymlinks(t.TempDir())
		dirs = append(dirs, dir)
		t.Setenv("CLAUDE_CONFIG_DIR", dir)
		var stdout, stderr bytes.Buffer
		if code := run([]string{"install"}, &stdout, &stderr); code != 0 {
			t.Fatalf("install exit %d: %s", code, stderr.String())
		}
	}
	var stdout, stderr bytes.Buffer
	code := run([]string{"doctor", "--all", "--offline"}, &stdout, &stderr)
	for _, d := range dirs {
		if !bytes.Contains(stdout.Bytes(), []byte("== "+d)) {
			t.Errorf("report lacks %s:\n%s", d, stdout.String())
		}
	}
	if code != 0 {
		t.Errorf("exit %d, stderr %q", code, stderr.String())
	}
	os.RemoveAll(filepath.Join(dirs[1], "bushi"))
	stdout.Reset()
	if code := run([]string{"doctor", "--all", "--offline"}, &stdout, &stderr); code != 1 || !bytes.Contains(stdout.Bytes(), []byte("stale-installs")) {
		t.Errorf("with a stale install: exit %d\n%s", code, stdout.String())
	}
}

func TestDoctorAllChecksAnInstallOfAnUnregisteredRuntimeAsClaudeCode(t *testing.T) {
	home := t.TempDir()
	t.Setenv(globalrecord.HomeEnv, home)
	dir, _ := filepath.EvalSymlinks(t.TempDir())
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"install"}, &stdout, &stderr); code != 0 {
		t.Fatalf("install exit %d: %s", code, stderr.String())
	}
	record, err := globalrecord.Load(home)
	if err != nil {
		t.Fatal(err)
	}
	record.Add(dir, "other")
	if err := globalrecord.Save(home, record); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	if code := run([]string{"doctor", "--all", "--offline"}, &stdout, &stderr); code != 0 || !bytes.Contains(stdout.Bytes(), []byte("== "+dir)) {
		t.Errorf("exit %d, stderr %q\n%s", code, stderr.String(), stdout.String())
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
