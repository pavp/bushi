package install

import (
	"bytes"
	"context"
	"errors"
	"os"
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
	opts, fake := installedWithPlugin(t, false)
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if contains(fake.calls, pluginUninstall) {
		t.Errorf("removed the user's plugin: %v", fake.calls)
	}
}

func TestAFailedPluginUninstallWarnsAndFinishesTheUninstall(t *testing.T) {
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

func TestUninstallDryRunPlansThePluginWithoutRemovingIt(t *testing.T) {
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
