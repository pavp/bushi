package install

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/manifest"
	"github.com/pavp/bushi/internal/plan"
)

// simulateCrashAfterApply leaves what a first install that died between apply and finalize leaves:
// every artifact written, the manifest holding them only as pending.
func simulateCrashAfterApply(t *testing.T, opts Options) {
	t.Helper()
	dir := opts.Adapter.ConfigDir()
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	m, err := manifest.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	m.Pending, m.Artifacts = m.Artifacts, []manifest.Entry{}
	if err := manifest.Save(dir, m); err != nil {
		t.Fatal(err)
	}
}

func assertCleanlyUninstalled(t *testing.T, opts Options) {
	t.Helper()
	dir := opts.Adapter.ConfigDir()
	for _, f := range []string{"output-styles", "agents", "bushi"} {
		if _, err := os.Stat(filepath.Join(dir, f)); !os.IsNotExist(err) {
			t.Errorf("%s left after uninstall", f)
		}
	}
	if got := read(t, filepath.Join(dir, "settings.json")); string(got) != fixtureSettings {
		t.Errorf("settings.json not restored:\n%s", got)
	}
}

func TestRerunAfterCrashKeepsPreviousValues(t *testing.T) {
	opts := setup(t)
	simulateCrashAfterApply(t, opts)
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	assertCleanlyUninstalled(t, opts)
}

func TestUninstallAfterCrashRemovesPendingArtifacts(t *testing.T) {
	opts := setup(t)
	simulateCrashAfterApply(t, opts)
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	assertCleanlyUninstalled(t, opts)
}

func TestRerunAfterCrashBeforeAnyWriteStillOverwritesForeignValue(t *testing.T) {
	opts := setup(t)
	dir := opts.Adapter.ConfigDir()
	simulateCrashAfterApply(t, opts)
	for _, f := range []string{"output-styles", "agents"} {
		os.RemoveAll(filepath.Join(dir, f))
	}
	os.WriteFile(filepath.Join(dir, "settings.json"), []byte(fixtureSettings), 0o644)

	out := &bytes.Buffer{}
	opts.Out = out
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "overwrite") || strings.Contains(out.String(), "modified") {
		t.Errorf("rerun report:\n%s", out)
	}
	opts.Out = &bytes.Buffer{}
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	assertCleanlyUninstalled(t, opts)
}

func TestVerifyReportsEveryMismatch(t *testing.T) {
	dir := t.TempDir()
	var decisions []plan.Decision
	for _, name := range []string{"a.md", "b.md"} {
		path := filepath.Join(dir, name)
		os.WriteFile(path, []byte("changed by someone else"), 0o644)
		d := plan.Desired{Entry: manifest.Entry{ID: "file." + name, Kind: manifest.KindFile, File: path, Hash: manifest.HashBytes([]byte("bushi"))}}
		decisions = append(decisions, plan.Decision{State: plan.Update, Desired: &d})
	}
	err := verify(decisions)
	if err == nil {
		t.Fatal("verify passed with two mismatches")
	}
	for _, id := range []string{"file.a.md", "file.b.md"} {
		if !strings.Contains(err.Error(), id) {
			t.Errorf("verify error does not name %s: %v", id, err)
		}
	}
}
