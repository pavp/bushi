package install

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/globalrecord"
	"github.com/pavp/bushi/internal/manifest"
)

func withRecord(t *testing.T, opts Options) Options {
	t.Helper()
	opts.RecordDir = filepath.Join(t.TempDir(), ".bushi")
	return opts
}

func resolved(t *testing.T, dir string) string {
	t.Helper()
	r, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func loadRecord(t *testing.T, dir string) *globalrecord.Record {
	t.Helper()
	r, err := globalrecord.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestInstallRecordsTheConfigDirAndPrunesStaleInstalls(t *testing.T) {
	t.Parallel()
	opts := withRecord(t, setup(t))
	stale := globalrecord.New()
	stale.Add(filepath.Join(t.TempDir(), "gone"), "claude-code")
	if err := globalrecord.Save(opts.RecordDir, stale); err != nil {
		t.Fatal(err)
	}
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	r := loadRecord(t, opts.RecordDir)
	want := globalrecord.Install{ConfigDir: resolved(t, opts.Adapter.ConfigDir()), Runtime: "claude-code"}
	if len(r.Installs) != 1 || r.Installs[0] != want {
		t.Errorf("installs = %+v, want only %+v", r.Installs, want)
	}
}

func TestInstallDryRunWritesNoRecord(t *testing.T) {
	t.Parallel()
	opts := withRecord(t, setup(t))
	opts.DryRun = true
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if r := loadRecord(t, opts.RecordDir); len(r.Installs) != 0 {
		t.Errorf("dry run recorded %+v", r.Installs)
	}
}

func TestInstallRefusesWhileTheGlobalLockIsHeld(t *testing.T) {
	opts := withRecord(t, setup(t))
	release, err := globalrecord.Lock(opts.RecordDir, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	globalLockWait = 0
	t.Cleanup(func() { globalLockWait = defaultGlobalLockWait })
	if err := Install(opts); !errors.Is(err, globalrecord.ErrLocked) {
		t.Fatalf("err = %v, want ErrLocked", err)
	}
	if _, err := manifest.Load(opts.Adapter.ConfigDir()); err != nil {
		t.Fatal(err)
	}
}

func TestInstallRunsUnderAGlobalLockTheCallerHolds(t *testing.T) {
	t.Parallel()
	opts := withRecord(t, setup(t))
	release, err := globalrecord.Lock(opts.RecordDir, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	opts.RecordLocked = true
	if err := Install(opts); err != nil {
		t.Fatalf("Install under the caller's lock: %v", err)
	}
	if r := loadRecord(t, opts.RecordDir); !r.Has(opts.Adapter.ConfigDir()) {
		t.Errorf("install not recorded: %+v", r.Installs)
	}
	if _, err := globalrecord.Lock(opts.RecordDir, 0); !errors.Is(err, globalrecord.ErrLocked) {
		t.Errorf("Install released the caller's lock: %v", err)
	}
}

func TestInstallRefusesANewerRecordBeforeWriting(t *testing.T) {
	t.Parallel()
	opts := withRecord(t, setup(t))
	if err := os.MkdirAll(opts.RecordDir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(globalrecord.Path(opts.RecordDir), []byte(`{"schema": 99}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Install(opts); !errors.Is(err, globalrecord.ErrNewerSchema) {
		t.Fatalf("err = %v, want ErrNewerSchema", err)
	}
	if m, _ := manifest.Load(opts.Adapter.ConfigDir()); len(m.Artifacts) != 0 {
		t.Error("install wrote artifacts despite the newer record")
	}
}

func TestUninstallDropsTheInstallAndListsTheRemainingOnes(t *testing.T) {
	t.Parallel()
	opts := withRecord(t, setup(t))
	other := setup(t)
	other.RecordDir = opts.RecordDir
	for _, o := range []Options{opts, other} {
		if err := Install(o); err != nil {
			t.Fatal(err)
		}
	}
	var out bytes.Buffer
	opts.Out = &out
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	r := loadRecord(t, opts.RecordDir)
	if len(r.Installs) != 1 || r.Installs[0].ConfigDir != resolved(t, other.Adapter.ConfigDir()) {
		t.Errorf("installs = %+v", r.Installs)
	}
	if !strings.Contains(out.String(), "Bushi is still installed in:\n  "+resolved(t, other.Adapter.ConfigDir())) {
		t.Errorf("report misses the remaining install:\n%s", out.String())
	}
	if strings.Contains(out.String(), "remove the bushi binary") {
		t.Errorf("report suggests removing the binary while an install remains:\n%s", out.String())
	}
}

func TestUninstallOfTheLastInstallSuggestsRemovingTheBinary(t *testing.T) {
	t.Parallel()
	opts := withRecord(t, setup(t))
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	opts.Out = &out
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if r := loadRecord(t, opts.RecordDir); len(r.Installs) != 0 {
		t.Errorf("installs = %+v", r.Installs)
	}
	if !strings.Contains(out.String(), "No Bushi install remains; you can remove the bushi binary: /opt/bin/bushi") {
		t.Errorf("report:\n%s", out.String())
	}
}

func TestUninstallDryRunKeepsTheRecord(t *testing.T) {
	t.Parallel()
	opts := withRecord(t, setup(t))
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	opts.DryRun = true
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if r := loadRecord(t, opts.RecordDir); len(r.Installs) != 1 {
		t.Errorf("dry run changed the record: %+v", r.Installs)
	}
}
