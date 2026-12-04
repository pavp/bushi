package install

import (
	"bytes"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/globalrecord"
	"github.com/pavp/bushi/internal/manifest"
)

func TestUninstallWithoutAManifestFinishesTheRecordedEngramStep(t *testing.T) {
	t.Parallel()
	opts, fake := installedWithPlugin(t, true)
	file := withModeFile(t, &opts, fake.mode)
	os.Remove(manifest.Path(opts.Adapter.ConfigDir()))
	var out bytes.Buffer
	opts.Out = &out
	if err := Uninstall(opts); !errors.Is(err, ErrUnrecorded) {
		t.Fatalf("err = %v, want ErrUnrecorded (artifacts are still listed)", err)
	}
	if data, _ := os.ReadFile(file); !strings.Contains(string(data), `"claude-code": "full"`) {
		t.Errorf("mode file = %s", data)
	}
	r := loadRecord(t, opts.RecordDir)
	if len(r.Installs) != 0 || len(r.Engram.PreviousProtocolMode) != 0 {
		t.Errorf("record = %+v", r)
	}
	if !strings.Contains(out.String(), "restore          engram.protocol-mode.claude-code full") {
		t.Errorf("output:\n%s", out.String())
	}
}

func TestUninstallWithoutAManifestOrARecordedInstallLeavesEngramAlone(t *testing.T) {
	t.Parallel()
	opts, fake := installedWithPlugin(t, true)
	file := withModeFile(t, &opts, fake.mode)
	os.Remove(manifest.Path(opts.Adapter.ConfigDir()))
	other := opts
	other.RecordDir = t.TempDir()
	if err := Uninstall(other); !errors.Is(err, ErrUnrecorded) {
		t.Fatalf("err = %v", err)
	}
	if data, _ := os.ReadFile(file); !strings.Contains(string(data), "slim") {
		t.Errorf("restored without a recorded install: %s", data)
	}
}

func TestUninstallWithoutAManifestDryRunChangesNothing(t *testing.T) {
	t.Parallel()
	opts, fake := installedWithPlugin(t, true)
	file := withModeFile(t, &opts, fake.mode)
	os.Remove(manifest.Path(opts.Adapter.ConfigDir()))
	opts.DryRun = true
	var out bytes.Buffer
	opts.Out = &out
	Uninstall(opts)
	if data, _ := os.ReadFile(file); !strings.Contains(string(data), "slim") {
		t.Errorf("dry run restored the mode: %s", data)
	}
	if r := loadRecord(t, opts.RecordDir); len(r.Installs) != 1 {
		t.Errorf("dry run changed the record: %+v", r.Installs)
	}
	if !strings.Contains(out.String(), "restore          engram.protocol-mode.claude-code full") {
		t.Errorf("dry run lacks the plan line:\n%s", out.String())
	}
}

func TestRemoveEngramPlanWithoutAManifestSaysTheBinaryStays(t *testing.T) {
	t.Parallel()
	opts, _ := installedWithPlugin(t, true)
	path, hash := downloadedBinary(t, opts, "bin")
	setBinary(t, opts, globalrecord.EngramBinary{Method: globalrecord.MethodDownload, Path: path, Hash: hash})
	os.Remove(manifest.Path(opts.Adapter.ConfigDir()))
	var out bytes.Buffer
	opts.Out, opts.DryRun, opts.RemoveEngram = &out, true, true
	Uninstall(opts)
	if strings.Contains(out.String(), "engram.binary") || !strings.Contains(out.String(), "engram stays: an Engram plugin Bushi cannot remove remains") {
		t.Errorf("plan:\n%s", out.String())
	}
}
