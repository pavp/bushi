package install

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func failingInstall(t *testing.T, before func(bushiDir string)) string {
	t.Helper()
	opts := setup(t)
	dir := opts.Adapter.ConfigDir()
	bushiDir := filepath.Join(dir, "bushi")
	if before != nil {
		os.MkdirAll(bushiDir, 0o700)
		before(bushiDir)
	}
	os.WriteFile(filepath.Join(dir, "settings.json"), []byte("{not json"), 0o644)
	if err := Install(opts); err == nil {
		t.Fatal("install succeeded with a malformed settings.json")
	}
	return bushiDir
}

func dirNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func TestAFailedInstallRemovesTheLockItAddedToAnExistingBushiDir(t *testing.T) {
	t.Parallel()
	bushiDir := failingInstall(t, func(d string) {
		os.WriteFile(filepath.Join(d, "hook.log"), []byte("x\n"), 0o600)
	})
	if got := dirNames(t, bushiDir); !slices.Equal(got, []string{"hook.log"}) {
		t.Errorf("bushi/ holds %v, want only the user's hook.log", got)
	}
}

func TestAFailedInstallKeepsALockThatWasAlreadyThere(t *testing.T) {
	t.Parallel()
	bushiDir := failingInstall(t, func(d string) {
		os.WriteFile(filepath.Join(d, "lock"), nil, 0o600)
	})
	if got := dirNames(t, bushiDir); !slices.Equal(got, []string{"lock"}) {
		t.Errorf("bushi/ holds %v, want the lock that was there", got)
	}
}

func TestAFailedFirstInstallRemovesTheBushiDirItCreated(t *testing.T) {
	t.Parallel()
	bushiDir := failingInstall(t, nil)
	if _, err := os.Stat(bushiDir); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("bushi/ left behind: %v", err)
	}
}

func TestUninstallPlanNamesTheWholeBushiDirectory(t *testing.T) {
	t.Parallel()
	opts := setup(t)
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	bushiDir := filepath.Join(opts.Adapter.ConfigDir(), "bushi")
	os.WriteFile(filepath.Join(bushiDir, "hook.log"), []byte("x\n"), 0o600)
	want := planLine("remove", "bushi", bushiDir+" (the whole directory: "+strings.Join(dirNames(t, bushiDir), ", ")+")")
	if out := dryRunUninstall(t, opts); !strings.Contains(out, want) || !strings.Contains(want, "hook.log") {
		t.Errorf("plan lacks %q:\n%s", want, out)
	}
}
