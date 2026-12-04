package install

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func withModeFile(t *testing.T, opts *Options, mode string) string {
	t.Helper()
	file := filepath.Join(t.TempDir(), "protocol-mode.json")
	os.WriteFile(file, []byte(`{"claude-code": "`+mode+`"}`), 0o644)
	opts.Engram.ModeFile = file
	return file
}

func TestTheLastUninstallRestoresTheProtocolMode(t *testing.T) {
	t.Parallel()
	opts, fake := installedWithPlugin(t, true)
	file := withModeFile(t, &opts, fake.mode)
	var out bytes.Buffer
	opts.Out = &out
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(file); !strings.Contains(string(data), `"claude-code": "full"`) {
		t.Errorf("mode file = %s", data)
	}
	if r := loadRecord(t, opts.RecordDir); len(r.Engram.PreviousProtocolMode) != 0 {
		t.Errorf("record keeps %v after the restore", r.Engram.PreviousProtocolMode)
	}
	if !strings.Contains(out.String(), "restore          engram.protocol-mode.claude-code full") {
		t.Errorf("plan:\n%s", out.String())
	}
}

func TestAnUninstallWithInstallsLeftKeepsSlim(t *testing.T) {
	t.Parallel()
	opts, fake := installedWithPlugin(t, true)
	other := setup(t)
	other.RecordDir, other.Engram = opts.RecordDir, opts.Engram
	if err := Install(other); err != nil {
		t.Fatal(err)
	}
	file := withModeFile(t, &opts, fake.mode)
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(file); !strings.Contains(string(data), "slim") {
		t.Errorf("restored while another install remains: %s", data)
	}
	if r := loadRecord(t, opts.RecordDir); r.Engram.PreviousProtocolMode["claude-code"] != "full" {
		t.Errorf("previous mode dropped early: %v", r.Engram.PreviousProtocolMode)
	}
}

func TestAMissingModeFileAtTheLastUninstallWarns(t *testing.T) {
	t.Parallel()
	opts, _ := installedWithPlugin(t, true)
	file := filepath.Join(t.TempDir(), "protocol-mode.json")
	opts.Engram.ModeFile = file
	var out bytes.Buffer
	opts.Out = &out
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "warning: "+file+" holds no Engram protocol mode for claude-code, so it was not restored to full; run: engram setup claude-code --protocol=full\n") {
		t.Errorf("output:\n%s", out.String())
	}
}

func TestAModeTheUserChangedIsLeftAndReported(t *testing.T) {
	t.Parallel()
	opts, _ := installedWithPlugin(t, true)
	file := withModeFile(t, &opts, "minimal")
	var out bytes.Buffer
	opts.Out = &out
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(file); !strings.Contains(string(data), "minimal") {
		t.Errorf("mode file = %s", data)
	}
	if !strings.Contains(out.String(), "the Engram protocol mode for claude-code is no longer slim; left as it is") {
		t.Errorf("output:\n%s", out.String())
	}
}
