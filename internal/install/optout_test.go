package install

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pavp/bushi/internal/config"
	"github.com/pavp/bushi/internal/execrun"
	"github.com/pavp/bushi/internal/globalrecord"
	"github.com/pavp/bushi/internal/manifest"
)

func installedWithSetupKeys(t *testing.T) (Options, *fakeEngram, string) {
	t.Helper()
	opts := withRecord(t, setup(t))
	dir := opts.Adapter.ConfigDir()
	fake := &fakeEngram{present: true, mode: "full", configDir: dir, onSetup: func() { engramSetupWrites(t, dir) }}
	opts.Engram = fake.deps()
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	file := withModeFile(t, &opts, fake.mode)
	return opts, fake, file
}

func TestNoEngramOnAnExistingInstallRetiresEngram(t *testing.T) {
	t.Parallel()
	opts, fake, file := installedWithSetupKeys(t)
	bin := filepath.Join(opts.RecordDir, "bin", "engram")
	os.MkdirAll(filepath.Dir(bin), 0o755)
	os.WriteFile(bin, []byte("bin"), 0o755)
	setBinary(t, opts, globalrecord.EngramBinary{Method: globalrecord.MethodDownload, Path: bin, Hash: "x"})
	var out bytes.Buffer
	opts.Out, opts.NoEngram = &out, true
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if !contains(fake.calls, pluginUninstall) || !contains(fake.calls, mcpRemove) {
		t.Errorf("calls = %v", fake.calls)
	}
	s := readJSON(t, filepath.Join(opts.Adapter.ConfigDir(), "settings.json"))
	if _, ok := s["extraKnownMarketplaces"]; ok {
		t.Errorf("settings keep the setup keys: %v", s)
	}
	if data, _ := os.ReadFile(file); !strings.Contains(string(data), `"claude-code": "full"`) {
		t.Errorf("mode file = %s", data)
	}
	if m, _ := manifest.Load(opts.Adapter.ConfigDir()); m.Engram != nil {
		t.Errorf("manifest keeps Engram state %+v", m.Engram)
	}
	if _, err := os.Stat(bin); err != nil {
		t.Error("the opt-out removed the engram binary")
	}
	if !strings.Contains(out.String(), "retire           engram") {
		t.Errorf("output lacks the retire line:\n%s", out.String())
	}
	before := len(fake.calls)
	opts.NoEngram = false
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if len(fake.calls) != before {
		t.Errorf("a later run without the flag touched engram again: %v", fake.calls[before:])
	}
}

func TestNoEngramAfterAFailedPluginUninstallKeepsItsSettingAndTheMode(t *testing.T) {
	t.Parallel()
	opts, _, file := installedWithSetupKeys(t)
	run := opts.Engram.Run
	opts.Engram.Run = func(ctx context.Context, argv []string, timeout time.Duration) (execrun.Result, error) {
		if strings.Join(argv, " ") == pluginUninstall {
			return execrun.Result{ExitCode: 1}, errors.New("claude plugin uninstall: exit 1: not logged in")
		}
		return run(ctx, argv, timeout)
	}
	var out bytes.Buffer
	opts.Out, opts.NoEngram = &out, true
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	s := readJSON(t, filepath.Join(opts.Adapter.ConfigDir(), "settings.json"))
	if v := sub(s, "enabledPlugins")["engram@engram"]; v != true {
		t.Errorf("enabledPlugins.engram@engram = %v, want it kept for the plugin still installed", v)
	}
	if data, _ := os.ReadFile(file); !strings.Contains(string(data), `"claude-code": "slim"`) {
		t.Errorf("mode file = %s, want slim kept", data)
	}
	if !strings.Contains(out.String(), "the Engram protocol mode for claude-code stays slim while the Engram plugin is installed") {
		t.Errorf("output:\n%s", out.String())
	}
	if m, err := manifest.Load(opts.Adapter.ConfigDir()); err != nil || m.Engram == nil || !m.Engram.PluginOwned {
		t.Fatalf("manifest Engram state after the failed uninstall = %+v, %v; want it kept", m, err)
	}
	opts.Engram.Run = run
	out.Reset()
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "retire           engram") {
		t.Errorf("the next run did not retry the retirement:\n%s", out.String())
	}
	if m, err := manifest.Load(opts.Adapter.ConfigDir()); err != nil || m.Engram != nil {
		t.Errorf("manifest Engram state after a successful retry = %+v, %v; want it dropped", m.Engram, err)
	}
}

func TestOptingBackInAfterAFailedRetirementRunsSetupAgain(t *testing.T) {
	t.Parallel()
	opts, fake, _ := installedWithSetupKeys(t)
	run := opts.Engram.Run
	opts.Engram.Run = func(ctx context.Context, argv []string, timeout time.Duration) (execrun.Result, error) {
		if strings.Join(argv, " ") == pluginUninstall {
			return execrun.Result{ExitCode: 1}, errors.New("claude plugin uninstall: exit 1: not logged in")
		}
		return run(ctx, argv, timeout)
	}
	opts.NoEngram = true
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	before := len(fake.calls)
	opts.NoEngram = false
	cfg, err := config.Load(opts.Adapter.ConfigDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.SetOptOut(config.OptOutEngram, false); err != nil {
		t.Fatal(err)
	}
	if err := config.Save(opts.Adapter.ConfigDir(), cfg); err != nil {
		t.Fatal(err)
	}
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	setupRan := false
	for _, c := range fake.calls[before:] {
		setupRan = setupRan || strings.Contains(c, " setup ")
	}
	if !setupRan {
		t.Errorf("opting back in did not run engram setup again: %v", fake.calls[before:])
	}
	if m, err := manifest.Load(opts.Adapter.ConfigDir()); err != nil || m.Engram == nil || m.Engram.SetupVersion == "" || !m.Engram.PluginOwned {
		t.Errorf("manifest Engram state after opting back in = %+v, %v", m.Engram, err)
	}
}

func TestNoEngramWithOtherInstallsKeepsSlim(t *testing.T) {
	t.Parallel()
	opts, _, file := installedWithSetupKeys(t)
	other := setup(t)
	other.RecordDir, other.Engram = opts.RecordDir, opts.Engram
	if err := Install(other); err != nil {
		t.Fatal(err)
	}
	opts.NoEngram = true
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(file); !strings.Contains(string(data), "slim") {
		t.Errorf("restored the mode while another install remains: %s", data)
	}
}

func TestNoEngramDryRunOnlyPlansTheRetirement(t *testing.T) {
	t.Parallel()
	opts, fake, file := installedWithSetupKeys(t)
	before := len(fake.calls)
	var out bytes.Buffer
	opts.Out, opts.NoEngram, opts.DryRun = &out, true, true
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if contains(fake.calls[before:], pluginUninstall) {
		t.Error("dry run uninstalled the plugin")
	}
	if data, _ := os.ReadFile(file); !strings.Contains(string(data), "slim") {
		t.Errorf("dry run restored the mode: %s", data)
	}
	if !strings.Contains(out.String(), "uninstall        engram.plugin") {
		t.Errorf("dry run lacks the plan:\n%s", out.String())
	}
}

func TestEngramStaysIsPrintedOnce(t *testing.T) {
	t.Parallel()
	opts, _ := installedWithPlugin(t, true)
	var out bytes.Buffer
	opts.Out, opts.RemoveEngram = &out, true
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(out.String(), "engram stays:"); n != 1 {
		t.Errorf("\"engram stays:\" printed %d times:\n%s", n, out.String())
	}
}
