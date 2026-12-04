package install

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pavp/bushi/internal/engram"
	"github.com/pavp/bushi/internal/execrun"
	"github.com/pavp/bushi/internal/globalrecord"
	"github.com/pavp/bushi/internal/manifest"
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
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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
	t.Run("malformed mode file", func(t *testing.T) {
		opts, _ := installedWithPlugin(t, true)
		file := filepath.Join(t.TempDir(), "protocol-mode.json")
		os.WriteFile(file, []byte("[1,2]"), 0o644)
		opts.Engram.ModeFile = file
		out := dryRunUninstall(t, opts)
		if !strings.Contains(out, fmt.Sprintf("%-16s %-28s %s has an unexpected format", "keep", id, file)) || strings.Contains(out, "restore          "+id) {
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
	t.Parallel()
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
	t.Parallel()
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

func TestUninstallLeavesAModeFileWithoutTheSlugUntouched(t *testing.T) {
	t.Parallel()
	opts, _ := installedWithPlugin(t, true)
	file := filepath.Join(t.TempDir(), "protocol-mode.json")
	const doc = `{"other-agent": "slim"}`
	os.WriteFile(file, []byte(doc), 0o644)
	opts.Engram.ModeFile = file
	var out bytes.Buffer
	opts.Out = &out
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), planLine("keep", "engram.protocol-mode.claude-code", file+" holds no mode for claude-code; full is not restored")) ||
		!strings.Contains(out.String(), "warning: "+file+" holds no Engram protocol mode for claude-code") {
		t.Errorf("output:\n%s", out.String())
	}
	if data, _ := os.ReadFile(file); string(data) != doc {
		t.Errorf("mode file = %s, want it unchanged", data)
	}
}

func TestCreatedFilesSurviveASetupRerun(t *testing.T) {
	t.Parallel()
	opts, fake, _ := installedWithSetupKeys(t)
	dir := opts.Adapter.ConfigDir()
	m, _ := manifest.Load(dir)
	before := slices.Clone(m.Engram.CreatedFiles)
	fake.version = "3.9.9"
	calls := len(fake.calls)
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(fake.calls[calls:], func(c string) bool { return strings.Contains(c, " setup ") }) {
		t.Fatalf("engram setup did not run again: %v", fake.calls[calls:])
	}
	if m, _ = manifest.Load(dir); len(before) == 0 || !slices.Equal(m.Engram.CreatedFiles, before) {
		t.Errorf("createdFiles = %v, want %v", m.Engram.CreatedFiles, before)
	}
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, "plugins", "installed_plugins.json")); !os.IsNotExist(err) {
		t.Errorf("registry engram setup created is still there: %v", err)
	}
}

func TestUninstallKeepsCreatedFilesThatHoldData(t *testing.T) {
	t.Parallel()
	t.Run("registry with another plugin", func(t *testing.T) {
		opts, _, _ := installedWithSetupKeys(t)
		reg := filepath.Join(opts.Adapter.ConfigDir(), "plugins", "installed_plugins.json")
		const other = `{"version":2,"plugins":{"other@x":[{"version":"1"}]}}`
		run := opts.Engram.Run
		opts.Engram.Run = func(ctx context.Context, argv []string, timeout time.Duration) (execrun.Result, error) {
			r, err := run(ctx, argv, timeout)
			if strings.Join(argv, " ") == pluginUninstall {
				os.WriteFile(reg, []byte(other), 0o644)
			}
			return r, err
		}
		if err := Uninstall(opts); err != nil {
			t.Fatal(err)
		}
		if data, _ := os.ReadFile(reg); string(data) != other {
			t.Errorf("registry = %q, want it kept", data)
		}
	})
	t.Run(".claude.json with Claude Code's data", func(t *testing.T) {
		opts := installedWithoutContext7(t, nil)
		claudeJSON := filepath.Join(opts.Adapter.ConfigDir(), ".claude.json")
		const data = `{"numStartups":3}`
		os.WriteFile(claudeJSON, []byte(data), 0o644)
		if err := Uninstall(opts); err != nil {
			t.Fatal(err)
		}
		if got, _ := os.ReadFile(claudeJSON); string(got) != data {
			t.Errorf(".claude.json = %q, want it kept", got)
		}
	})
}
