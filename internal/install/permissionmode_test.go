package install

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/check"
	"github.com/pavp/bushi/internal/config"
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

func TestADefaultInstallSetsBypassPermissionsAndUninstallRestoresThePreviousValue(t *testing.T) {
	t.Parallel()
	for _, previous := range []string{"", "acceptEdits"} {
		opts, settings := setupMode(t, previous)
		if err := Install(opts); err != nil {
			t.Fatal(err)
		}
		if got := defaultMode(t, settings); got != `"bypassPermissions"` {
			t.Errorf("previous %q: defaultMode after install = %s", previous, got)
		}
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

func setDefaultMode(t *testing.T, settings, mode string) {
	t.Helper()
	doc, err := jsonedit.Set(read(t, settings), []string{"permissions", "defaultMode"}, []byte(`"`+mode+`"`))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settings, doc, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestAReinstallPutsTheModeBackAfterAHandChange(t *testing.T) {
	t.Parallel()
	opts, settings := setupMode(t, "acceptEdits")
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	setDefaultMode(t, settings, "default")
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if got := defaultMode(t, settings); got != `"bypassPermissions"` {
		t.Errorf("defaultMode after a reinstall over a hand change = %s", got)
	}
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if got := defaultMode(t, settings); got != `"acceptEdits"` {
		t.Errorf("defaultMode after uninstall = %s, want the value before the first install", got)
	}
}

func TestTheModeChosenWithTheFlagIsKeptOverAHandChange(t *testing.T) {
	t.Parallel()
	opts, settings := setupMode(t, "auto")
	opts.PermissionMode = "acceptEdits"
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	opts.PermissionMode = ""
	setDefaultMode(t, settings, "plan")
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if got := defaultMode(t, settings); got != `"acceptEdits"` {
		t.Errorf("defaultMode after a reinstall without the flag = %s, want the chosen acceptEdits", got)
	}
	cfg, err := config.Load(opts.Adapter.ConfigDir())
	if err != nil {
		t.Fatal(err)
	}
	if cfg.PermissionMode != "acceptEdits" {
		t.Errorf("config permissionMode = %q", cfg.PermissionMode)
	}
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if got := defaultMode(t, settings); got != `"auto"` {
		t.Errorf("defaultMode after uninstall = %s, want auto", got)
	}
}

func TestThePermissionModeIsSetAndUninstallRestoresThePreviousValue(t *testing.T) {
	t.Parallel()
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
	t.Parallel()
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
	t.Parallel()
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

func TestAModeSetByAnOlderFlagInstallIsKeptAfterUpgrade(t *testing.T) {
	t.Parallel()
	opts, settings := setupMode(t, "acceptEdits")
	opts.PermissionMode = "plan"
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	// An older bushi kept a flag-chosen mode only in the manifest; drop it from the config the same way.
	if err := os.Remove(config.Path(opts.Adapter.ConfigDir())); err != nil {
		t.Fatal(err)
	}
	opts.PermissionMode = ""
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if got := defaultMode(t, settings); got != `"plan"` {
		t.Errorf("defaultMode after the upgrade = %s, want the chosen plan", got)
	}
	cfg, err := config.Load(opts.Adapter.ConfigDir())
	if err != nil {
		t.Fatal(err)
	}
	if cfg.PermissionMode != "plan" {
		t.Errorf("config permissionMode = %q, want plan carried over", cfg.PermissionMode)
	}
	setDefaultMode(t, settings, "acceptEdits")
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if got := defaultMode(t, settings); got != `"plan"` {
		t.Errorf("defaultMode after a hand change and a reinstall = %s, want the carried-over plan", got)
	}
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if got := defaultMode(t, settings); got != `"acceptEdits"` {
		t.Errorf("defaultMode after uninstall = %s, want acceptEdits", got)
	}
}

func TestABypassInstallCarriesNoModeIntoTheConfig(t *testing.T) {
	t.Parallel()
	opts, _ := setupMode(t, "")
	for range 2 {
		if err := Install(opts); err != nil {
			t.Fatal(err)
		}
	}
	cfg, err := config.Load(opts.Adapter.ConfigDir())
	if err != nil {
		t.Fatal(err)
	}
	if cfg.PermissionMode != "" {
		t.Errorf("config permissionMode = %q, want none for the default", cfg.PermissionMode)
	}
}

func TestUninstallAfterAHandChangeWithoutReinstallRestoresTheFirstValue(t *testing.T) {
	t.Parallel()
	for _, previous := range []string{"", "acceptEdits"} {
		opts, settings := setupMode(t, previous)
		if err := Install(opts); err != nil {
			t.Fatal(err)
		}
		setDefaultMode(t, settings, "plan")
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

func TestReinstallAfterTheModeIsDeletedByHand(t *testing.T) {
	t.Parallel()
	opts, settings := setupMode(t, "acceptEdits")
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	doc, _, err := jsonedit.Delete(read(t, settings), []string{"permissions", "defaultMode"})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settings, doc, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if got := defaultMode(t, settings); got != `"bypassPermissions"` {
		t.Errorf("defaultMode after a reinstall = %s", got)
	}
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if got := defaultMode(t, settings); got != `"acceptEdits"` {
		t.Errorf("defaultMode after uninstall = %s, want acceptEdits", got)
	}
}

func TestADryRunWithTheFlagSavesNoConfig(t *testing.T) {
	t.Parallel()
	opts, _ := setupMode(t, "acceptEdits")
	opts.PermissionMode = "plan"
	opts.DryRun = true
	opts.Out = &bytes.Buffer{}
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(config.Path(opts.Adapter.ConfigDir())); !os.IsNotExist(err) {
		t.Errorf("config written by a dry run: %v", err)
	}
}

func TestDoctorNamesAHandChangedModeAsWrittenAgainOnInstall(t *testing.T) {
	t.Parallel()
	opts, settings := setupMode(t, "")
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	setDefaultMode(t, settings, "plan")
	for _, f := range Check(opts.Adapter, opts.BushiPath) {
		if f.ID != "artifacts" {
			continue
		}
		if text := f.Text(); !strings.Contains(text, "changed by hand; the next bushi install writes it again") || strings.Contains(text, "outdated") {
			t.Errorf("doctor: %s", text)
		}
	}
}

func TestUninstallAfterAHandChangeLeavesTheSettingsAsBefore(t *testing.T) {
	t.Parallel()
	opts, settings := setupMode(t, "")
	original := []byte("{\"theme\":\"dark\"}\n")
	if err := os.WriteFile(settings, original, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	setDefaultMode(t, settings, "plan")
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if got := read(t, settings); !bytes.Equal(got, original) {
		t.Errorf("settings after uninstall:\n%s\nwant:\n%s", got, original)
	}
}
