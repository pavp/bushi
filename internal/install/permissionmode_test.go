package install

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"

	"github.com/pavp/bushi/internal/check"
	"github.com/pavp/bushi/internal/jsonedit"
	"github.com/pavp/bushi/internal/manifest"
)

func setupMode(t *testing.T, mode string) (Options, string) {
	t.Helper()
	opts := setup(t)
	settings := filepath.Join(opts.Adapter.ConfigDir(), "settings.json")
	doc := fixtureSettings
	if mode != "" {
		doc = "{\n  \"permissions\": {\n    \"defaultMode\": \"" + mode + "\"\n  }\n}\n"
	}
	if err := os.WriteFile(settings, []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	return opts, settings
}

func defaultMode(t *testing.T, settings string) string {
	t.Helper()
	v, ok, err := jsonedit.Get(read(t, settings), []string{"permissions", "defaultMode"})
	if err != nil {
		t.Fatal(err)
	}
	if !ok {
		return ""
	}
	return string(v)
}

func TestInstallWithoutAPermissionModeLeavesDefaultModeAsItIs(t *testing.T) {
	for _, previous := range []string{"", "acceptEdits"} {
		opts, settings := setupMode(t, previous)
		if err := Install(opts); err != nil {
			t.Fatal(err)
		}
		want := ""
		if previous != "" {
			want = `"` + previous + `"`
		}
		if got := defaultMode(t, settings); got != want {
			t.Errorf("previous %q: defaultMode = %s, want %q", previous, got, want)
		}
		m, err := manifest.Load(opts.Adapter.ConfigDir())
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range m.Artifacts {
			if e.ID == "settings.permissions.defaultMode" {
				t.Errorf("previous %q: manifest records %+v", previous, e)
			}
		}
	}
}

func TestThePermissionModeIsSetAndUninstallRestoresThePreviousValue(t *testing.T) {
	for _, previous := range []string{"", "acceptEdits"} {
		opts, settings := setupMode(t, previous)
		opts.PermissionMode = "bypassPermissions"
		if err := Install(opts); err != nil {
			t.Fatal(err)
		}
		if got := defaultMode(t, settings); got != `"bypassPermissions"` {
			t.Errorf("previous %q: defaultMode after install = %s", previous, got)
		}
		opts.PermissionMode = ""
		if err := Uninstall(opts); err != nil {
			t.Fatal(err)
		}
		want := ""
		if previous != "" {
			want = `"` + previous + `"`
		}
		if got := defaultMode(t, settings); got != want {
			t.Errorf("previous %q: defaultMode after uninstall = %s, want %q", previous, got, want)
		}
	}
}

func TestAnInstallWithoutTheFlagKeepsTheModeTheUserOptedInto(t *testing.T) {
	opts, settings := setupMode(t, "acceptEdits")
	opts.PermissionMode = "bypassPermissions"
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	opts.PermissionMode = ""
	out := &bytes.Buffer{}
	opts.Out = out
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if got := defaultMode(t, settings); got != `"bypassPermissions"` {
		t.Errorf("defaultMode after a reinstall without the flag = %s\n%s", got, out)
	}
	for _, f := range Check(opts.Adapter, opts.BushiPath) {
		if f.ID == "artifacts" && f.Level != check.OK {
			t.Errorf("doctor after the reinstall: %s", f.Text())
		}
	}
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if got := defaultMode(t, settings); got != `"acceptEdits"` {
		t.Errorf("defaultMode after uninstall = %s, want the user's acceptEdits", got)
	}
}

func TestADryRunWithAPermissionModeWritesNothing(t *testing.T) {
	opts, settings := setupMode(t, "acceptEdits")
	before := read(t, settings)
	opts.PermissionMode = "bypassPermissions"
	opts.DryRun = true
	out := &bytes.Buffer{}
	opts.Out = out
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if after := read(t, settings); !bytes.Equal(before, after) {
		t.Errorf("settings changed:\n%s", after)
	}
	if _, err := os.Stat(manifest.Path(opts.Adapter.ConfigDir())); !os.IsNotExist(err) {
		t.Errorf("manifest written: %v", err)
	}
	if !bytes.Contains(out.Bytes(), []byte("settings.permissions.defaultMode")) {
		t.Errorf("plan does not show the mode:\n%s", out)
	}
}
