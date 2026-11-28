package install

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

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

func TestNoEngramWithOtherInstallsKeepsSlim(t *testing.T) {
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
