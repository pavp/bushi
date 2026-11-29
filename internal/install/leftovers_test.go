package install

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pavp/bushi/internal/engram"
	"github.com/pavp/bushi/internal/execrun"
	"github.com/pavp/bushi/internal/globalrecord"
)

func planLine(action, id, detail string) string {
	return fmt.Sprintf("%-16s %-28s %s\n", action, id, detail)
}

func dryRunUninstall(t *testing.T, opts Options) string {
	t.Helper()
	var out bytes.Buffer
	opts.Out, opts.DryRun = &out, true
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestRemoveEngramPlanChecksAChangedDownload(t *testing.T) {
	opts, _ := installedWithPlugin(t, true)
	path, hash := downloadedBinary(t, opts, "bin")
	os.WriteFile(path, []byte("replaced"), 0o755)
	setBinary(t, opts, globalrecord.EngramBinary{Method: globalrecord.MethodDownload, Path: path, Hash: hash})
	opts.RemoveEngram = true
	out := dryRunUninstall(t, opts)
	if !strings.Contains(out, "engram stays: "+path+" changed since Bushi installed it; to remove it: rm "+path+"\n") || strings.Contains(out, "engram.binary") {
		t.Errorf("plan:\n%s", out)
	}
}

func TestRemoveEngramPlanChecksThatEngramStillComesFromBrew(t *testing.T) {
	opts, _ := installedWithPlugin(t, true)
	cellar := filepath.Join(t.TempDir(), "Cellar", "engram")
	os.MkdirAll(cellar, 0o755)
	other := filepath.Join(t.TempDir(), "engram")
	os.WriteFile(other, []byte("x"), 0o755)
	setBinary(t, opts, globalrecord.EngramBinary{Method: globalrecord.MethodBrew, Formula: engram.Formula})
	run, look := opts.Engram.Run, opts.Engram.LookPath
	opts.Engram.LookPath = func(name string) (string, error) {
		switch name {
		case "brew":
			return "/b/brew", nil
		case "engram":
			return other, nil
		}
		return look(name)
	}
	opts.Engram.Run = func(ctx context.Context, argv []string, timeout time.Duration) (execrun.Result, error) {
		if strings.Join(argv, " ") == "/b/brew --cellar "+engram.Formula {
			return execrun.Result{Stdout: []byte(cellar + "\n")}, nil
		}
		return run(ctx, argv, timeout)
	}
	opts.RemoveEngram = true
	out := dryRunUninstall(t, opts)
	if !strings.Contains(out, "engram stays: engram on PATH ("+other+") no longer comes from brew formula "+engram.Formula+"; to remove it: brew uninstall "+engram.Formula+"\n") || strings.Contains(out, "engram.binary") {
		t.Errorf("plan:\n%s", out)
	}
}

func TestThePlanReadsTheProtocolModeBeforeARestore(t *testing.T) {
	id := "engram.protocol-mode.claude-code"
	t.Run("still slim", func(t *testing.T) {
		opts, fake := installedWithPlugin(t, true)
		withModeFile(t, &opts, fake.mode)
		if out := dryRunUninstall(t, opts); !strings.Contains(out, planLine("restore", id, "full")) {
			t.Errorf("plan:\n%s", out)
		}
	})
	t.Run("changed by the user", func(t *testing.T) {
		opts, _ := installedWithPlugin(t, true)
		withModeFile(t, &opts, "minimal")
		out := dryRunUninstall(t, opts)
		if !strings.Contains(out, planLine("keep", id, "minimal; no longer slim, left as it is")) || strings.Contains(out, "restore          "+id) {
			t.Errorf("plan:\n%s", out)
		}
	})
	t.Run("missing mode file", func(t *testing.T) {
		opts, _ := installedWithPlugin(t, true)
		file := filepath.Join(t.TempDir(), "protocol-mode.json")
		opts.Engram.ModeFile = file
		out := dryRunUninstall(t, opts)
		if !strings.Contains(out, planLine("keep", id, file+" holds no mode for claude-code; full is not restored")) || strings.Contains(out, "restore          "+id) {
			t.Errorf("plan:\n%s", out)
		}
	})
}

func installedWithoutContext7(t *testing.T, before func(dir string)) Options {
	t.Helper()
	opts := withRecord(t, setup(t))
	opts.NoContext7 = true
	dir := opts.Adapter.ConfigDir()
	if before != nil {
		before(dir)
	}
	fake := &fakeEngram{present: true, mode: "full", configDir: dir, onSetup: func() { engramSetupWrites(t, dir) }}
	opts.Engram = fake.deps()
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	opts.NoContext7 = false
	return opts
}

func TestUninstallRemovesTheEmptyFilesEngramSetupCreated(t *testing.T) {
	opts := installedWithoutContext7(t, nil)
	dir := opts.Adapter.ConfigDir()
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{filepath.Join(dir, ".claude.json"), filepath.Join(dir, "plugins", "installed_plugins.json")} {
		if data, err := os.ReadFile(f); err == nil {
			t.Errorf("%s left behind: %s", f, data)
		}
	}
}

func TestUninstallKeepsEmptyFilesThatExistedBeforeEngramSetup(t *testing.T) {
	claudeJSON := func(dir string) string { return filepath.Join(dir, ".claude.json") }
	registry := func(dir string) string { return filepath.Join(dir, "plugins", "installed_plugins.json") }
	opts := installedWithoutContext7(t, func(dir string) {
		os.WriteFile(claudeJSON(dir), []byte("{}"), 0o644)
		os.MkdirAll(filepath.Dir(registry(dir)), 0o755)
		os.WriteFile(registry(dir), []byte(`{"version":2,"plugins":{}}`), 0o644)
	})
	dir := opts.Adapter.ConfigDir()
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{claudeJSON(dir), registry(dir)} {
		if _, err := os.Stat(f); err != nil {
			t.Errorf("removed %s, which existed before engram setup: %v", f, err)
		}
	}
}
