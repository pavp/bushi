package main

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/pavp/bushi/internal/globalrecord"
)

// An install whose hooks run another existing bushi stored under a path with spaces is skipped.
func TestUpgradeSkipsAnotherBushiUnderAPathWithSpaces(t *testing.T) {
	home := t.TempDir()
	t.Setenv(globalrecord.HomeEnv, home)
	b, _ := filepath.EvalSymlinks(t.TempDir())
	dir := filepath.Join(t.TempDir(), "dev projects", "bin")
	os.MkdirAll(dir, 0o755)
	other := filepath.Join(dir, "bushi")
	if err := os.WriteFile(other, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	installWithBinary(t, home, b, other)
	settings, _ := os.ReadFile(filepath.Join(b, "settings.json"))
	var out bytes.Buffer
	converged, skipped, _, err := convergeRecorded(home, &out)
	if err != nil || slices.Contains(converged, b) || len(skipped) != 1 {
		t.Errorf("converged %v skipped %v err %v\n%s", converged, skipped, err, out.String())
	}
	if after, _ := os.ReadFile(filepath.Join(b, "settings.json")); !bytes.Equal(after, settings) {
		t.Errorf("the other bushi's install was switched")
	}
}

// An install whose hooks run a symlink to this bushi is its own and is converged.
func TestUpgradeConvergesAnInstallWhoseHooksRunASymlinkToThisBushi(t *testing.T) {
	home := t.TempDir()
	t.Setenv(globalrecord.HomeEnv, home)
	_, self, err := resolve()
	if err != nil {
		t.Fatal(err)
	}
	b, _ := filepath.EvalSymlinks(t.TempDir())
	link := filepath.Join(t.TempDir(), "bushi")
	if err := os.Symlink(self, link); err != nil {
		t.Fatal(err)
	}
	installWithBinary(t, home, b, link)
	var out bytes.Buffer
	converged, skipped, _, err := convergeRecorded(home, &out)
	if err != nil || !slices.Equal(converged, []string{b}) || len(skipped) != 0 {
		t.Errorf("converged %v skipped %v err %v\n%s", converged, skipped, err, out.String())
	}
}
