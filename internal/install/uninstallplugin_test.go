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

	"github.com/pavp/bushi/internal/execrun"
	"github.com/pavp/bushi/internal/manifest"
)

const pluginUninstall = "claude plugin uninstall engram@engram --keep-data"

func installedWithPlugin(t *testing.T, owned bool) (Options, *fakeEngram) {
	t.Helper()
	opts := withRecord(t, setup(t))
	if !owned {
		writePluginRegistry(t, opts.Adapter.ConfigDir())
	}
	fake := &fakeEngram{present: true, mode: "full", configDir: opts.Adapter.ConfigDir(), onSetup: func() { writePluginRegistry(t, opts.Adapter.ConfigDir()) }}
	opts.Engram = fake.deps()
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	return opts, fake
}

func TestUninstallRemovesTheEngramPluginBushiInstalled(t *testing.T) {
	t.Parallel()
	opts, fake := installedWithPlugin(t, true)
	var out bytes.Buffer
	opts.Out = &out
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if !contains(fake.calls, pluginUninstall) {
		t.Errorf("calls = %v", fake.calls)
	}
	if !strings.Contains(out.String(), "uninstall        engram.plugin") {
		t.Errorf("plan lacks the plugin line:\n%s", out.String())
	}
}

func TestUninstallLeavesAPluginBushiDidNotInstall(t *testing.T) {
	t.Parallel()
	opts, fake := installedWithPlugin(t, false)
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if contains(fake.calls, pluginUninstall) {
		t.Errorf("removed the user's plugin: %v", fake.calls)
	}
}

func TestAFailedPluginUninstallWarnsAndFinishesTheUninstall(t *testing.T) {
	t.Parallel()
	opts, _ := installedWithPlugin(t, true)
	run := opts.Engram.Run
	opts.Engram.Run = func(ctx context.Context, argv []string, timeout time.Duration) (execrun.Result, error) {
		if argv[0] == "claude" {
			return execrun.Result{ExitCode: 1}, errors.New("claude plugin uninstall: exit 1: not logged in")
		}
		return run(ctx, argv, timeout)
	}
	var out bytes.Buffer
	opts.Out = &out
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "warning: could not uninstall the Engram plugin (claude plugin uninstall: exit 1: not logged in); run: CLAUDE_CONFIG_DIR="+opts.Adapter.ConfigDir()+" "+pluginUninstall) {
		t.Errorf("output:\n%s", out.String())
	}
	if _, err := os.Stat(manifest.Path(opts.Adapter.ConfigDir())); !os.IsNotExist(err) {
		t.Errorf("manifest kept after an Engram failure: %v", err)
	}
}

func TestAFailedPluginUninstallKeepsItsSettingAndTheMode(t *testing.T) {
	t.Parallel()
	opts := withRecord(t, setup(t))
	dir := opts.Adapter.ConfigDir()
	settings := filepath.Join(dir, "settings.json")
	fake := &fakeEngram{present: true, mode: "full", configDir: dir, onSetup: func() {
		writePluginRegistry(t, dir)
		editJSON(t, settings, func(d map[string]any) { sub(d, "enabledPlugins")["engram@engram"] = true })
	}}
	opts.Engram = fake.deps()
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	file := withModeFile(t, &opts, fake.mode)
	run := opts.Engram.Run
	opts.Engram.Run = func(ctx context.Context, argv []string, timeout time.Duration) (execrun.Result, error) {
		if strings.Join(argv, " ") == pluginUninstall {
			return execrun.Result{ExitCode: 1}, errors.New("claude plugin uninstall: exit 1: not logged in")
		}
		return run(ctx, argv, timeout)
	}
	var out bytes.Buffer
	opts.Out = &out
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if v := sub(readJSON(t, settings), "enabledPlugins")["engram@engram"]; v != true {
		t.Errorf("enabledPlugins.engram@engram = %v, want it kept for the plugin still installed", v)
	}
	if data, _ := os.ReadFile(file); !strings.Contains(string(data), `"claude-code": "slim"`) {
		t.Errorf("mode file = %s, want slim kept", data)
	}
	if r := loadRecord(t, opts.RecordDir); r.Engram.PreviousProtocolMode["claude-code"] != "full" {
		t.Errorf("previous mode dropped: %v", r.Engram.PreviousProtocolMode)
	}
	if !strings.Contains(out.String(), "the Engram protocol mode for claude-code stays slim while the Engram plugin is installed; after removing the plugin, run: engram setup claude-code --protocol=full\n") {
		t.Errorf("output:\n%s", out.String())
	}
}

func TestUninstallDryRunPlansThePluginWithoutRemovingIt(t *testing.T) {
	t.Parallel()
	opts, fake := installedWithPlugin(t, true)
	var out bytes.Buffer
	opts.Out, opts.DryRun = &out, true
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if contains(fake.calls, pluginUninstall) || !strings.Contains(out.String(), "engram.plugin") {
		t.Errorf("calls %v, output:\n%s", fake.calls, out.String())
	}
}
