package main

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/pavp/bushi/internal/engram"
	"github.com/pavp/bushi/internal/globalrecord"
	"github.com/pavp/bushi/internal/install"
	"github.com/pavp/bushi/internal/selfupdate"
)

var defaultUpgradeEngram = upgradeEngram

func TestRecordReplacedEngramUpdatesOnlyAnOwnedBinary(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(t.TempDir(), "engram")
	os.WriteFile(path, []byte("x"), 0o755)
	r := globalrecord.New()
	r.Engram.Binary = &globalrecord.EngramBinary{Method: globalrecord.MethodDownload, Path: path, Hash: "old"}
	if err := globalrecord.Save(home, r); err != nil {
		t.Fatal(err)
	}
	if err := recordReplacedEngram(home, engram.ReplacedBinary{Path: path, Hash: "new"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := globalrecord.Load(home); got.Engram.Binary.Hash != "new" {
		t.Errorf("hash = %q, want new", got.Engram.Binary.Hash)
	}
	other := t.TempDir()
	globalrecord.Save(other, globalrecord.New())
	if err := recordReplacedEngram(other, engram.ReplacedBinary{Path: path, Hash: "new"}); err != nil {
		t.Fatal(err)
	}
	if got, _ := globalrecord.Load(other); got.Engram.Binary != nil {
		t.Errorf("upgrade created ownership: %+v", got.Engram.Binary)
	}
}

func installIn(t *testing.T, configDir string) {
	t.Helper()
	t.Setenv("CLAUDE_CONFIG_DIR", configDir)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"install"}, &stdout, &stderr); code != 0 {
		t.Fatalf("install in %s: exit %d: %s", configDir, code, stderr.String())
	}
}

func TestReplacedBinaryAdoptsTheLockAndConverges(t *testing.T) {
	home := t.TempDir()
	t.Setenv(globalrecord.HomeEnv, home)
	a, _ := filepath.EvalSymlinks(t.TempDir())
	installIn(t, a)
	agent := filepath.Join(a, "agents", "bushi-writer.md")
	os.Remove(agent)
	lock, release, err := globalrecord.LockHandle(home, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	upgradeEngram = func(string) engram.Upgraded { return engram.Upgraded{From: "3.7.2", To: "3.7.2", Current: true} }
	t.Cleanup(func() { upgradeEngram = defaultUpgradeEngram })
	t.Setenv(upgradeLockFDEnv, fmt.Sprint(lock.Fd()))
	t.Setenv(upgradeFromEnv, "1.3.0")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"upgrade"}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d, stderr: %s\nstdout:\n%s", code, stderr.String(), stdout.String())
	}
	for _, w := range []string{"upgraded bushi 1.3.0 -> dev", "engram 3.7.2 is current", "converged " + a, "Restart your Claude Code sessions"} {
		if !strings.Contains(stdout.String(), w) {
			t.Errorf("missing %q in:\n%s", w, stdout.String())
		}
	}
	if _, err := os.Stat(agent); err != nil {
		t.Errorf("agent not restored: %v", err)
	}
	if os.Getenv(upgradeLockFDEnv) != "" {
		t.Error("the lock descriptor variable leaked into later commands")
	}
}

func TestUpgradeReportsALaggingEngramTapAndExitsZero(t *testing.T) {
	home := t.TempDir()
	t.Setenv(globalrecord.HomeEnv, home)
	a, _ := filepath.EvalSymlinks(t.TempDir())
	installIn(t, a)
	lock, release, err := globalrecord.LockHandle(home, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	note := "GitHub has engram 3.8.0, but brew still offers 3.7.2 after brew update: the tap lags the release, so engram stays at 3.7.2"
	upgradeEngram = func(string) engram.Upgraded {
		return engram.Upgraded{From: "3.7.2", To: "3.7.2", Current: true, Notes: []string{note}}
	}
	t.Cleanup(func() { upgradeEngram = defaultUpgradeEngram })
	t.Setenv(upgradeLockFDEnv, fmt.Sprint(lock.Fd()))
	t.Setenv(upgradeFromEnv, "1.3.0")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"upgrade"}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d, stderr: %s\nstdout:\n%s", code, stderr.String(), stdout.String())
	}
	for _, w := range []string{"engram 3.7.2 is current", note} {
		if !strings.Contains(stdout.String(), w) {
			t.Errorf("missing %q in:\n%s", w, stdout.String())
		}
	}
}

func TestConvergeRecordedRepairsEveryInstallAndSkipsALockedOne(t *testing.T) {
	home := t.TempDir()
	t.Setenv(globalrecord.HomeEnv, home)
	a, _ := filepath.EvalSymlinks(t.TempDir())
	b, _ := filepath.EvalSymlinks(t.TempDir())
	installIn(t, a)
	installIn(t, b)
	agent := filepath.Join(a, "agents", "bushi-writer.md")
	if err := os.Remove(agent); err != nil {
		t.Fatal(err)
	}
	release, err := globalrecord.Lock(home, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	held, err := os.OpenFile(filepath.Join(b, "bushi", "lock"), os.O_RDWR, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	if err := syscall.Flock(int(held.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	converged, _, failed, err := convergeRecorded(home, &out)
	if err != nil || len(failed) != 1 || failed[0].Dir != b || !slices.Equal(converged, []string{a}) {
		t.Fatalf("converged %v, failed %v, err = %v, output:\n%s", converged, failed, err, out.String())
	}
	if _, err := os.Stat(agent); err != nil {
		t.Errorf("the removed agent was not restored in %s: %v", a, err)
	}
	if !strings.Contains(out.String(), "converged "+a) || !strings.Contains(out.String(), "failed "+b) {
		t.Errorf("output:\n%s", out.String())
	}
}

// installWithBinary installs Bushi in dir with hooks that run bin, as another bushi's install records them.
func installWithBinary(t *testing.T, recordDir, dir, bin string) {
	t.Helper()
	base, _, err := resolve()
	if err != nil {
		t.Fatal(err)
	}
	home, _ := os.UserHomeDir()
	a, err := adapterFor(base, globalrecord.Install{ConfigDir: dir, Runtime: base.RuntimeID()}, home, false)
	if err == nil {
		err = install.Install(install.Options{Adapter: a, BushiPath: bin, RecordDir: recordDir, Engram: engramDeps(home), Out: io.Discard})
	}
	if err != nil {
		t.Fatalf("install in %s with %s: %v", dir, bin, err)
	}
}

func TestUpgradeSkipsAnInstallWhoseHooksRunAnotherBushi(t *testing.T) {
	home := t.TempDir()
	t.Setenv(globalrecord.HomeEnv, home)
	a, _ := filepath.EvalSymlinks(t.TempDir())
	b, _ := filepath.EvalSymlinks(t.TempDir())
	other := filepath.Join(t.TempDir(), "bushi")
	if err := os.WriteFile(other, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	installIn(t, a)
	installWithBinary(t, home, b, other)
	settings, _ := os.ReadFile(filepath.Join(b, "settings.json"))
	agent := filepath.Join(b, "agents", "bushi-writer.md")
	if err := os.Remove(agent); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	converged, skipped, failed, err := convergeRecorded(home, &out)
	if err != nil || len(failed) != 0 || !slices.Equal(converged, []string{a}) || !slices.Equal(skipped, []selfupdate.Skipped{{Dir: b, Binary: other}}) {
		t.Fatalf("converged %v, skipped %v, failed %v, err = %v, output:\n%s", converged, skipped, failed, err, out.String())
	}
	if _, err := os.Stat(agent); err == nil {
		t.Errorf("the skipped install %s was converged", b)
	}
	if after, _ := os.ReadFile(filepath.Join(b, "settings.json")); !bytes.Equal(after, settings) {
		t.Errorf("the skipped install's settings changed:\n%s", after)
	}
	if !strings.Contains(out.String(), "skipped "+b+": hooks run "+other+"\n") || strings.Contains(out.String(), "converged "+b) {
		t.Errorf("output:\n%s", out.String())
	}
}

func TestDryRunClassifiesInstallsOnlyWhenThisBushiResolves(t *testing.T) {
	home := t.TempDir()
	t.Setenv(globalrecord.HomeEnv, home)
	a, _ := filepath.EvalSymlinks(t.TempDir())
	b, _ := filepath.EvalSymlinks(t.TempDir())
	other := filepath.Join(t.TempDir(), "bushi")
	if err := os.WriteFile(other, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	installIn(t, a)
	installWithBinary(t, home, b, other)
	record, err := globalrecord.Load(home)
	if err != nil {
		t.Fatal(err)
	}
	installs, skipped := dryRunInstalls(record)
	if !slices.Equal(installs, []string{a}) || !slices.Equal(skipped, []selfupdate.Skipped{{Dir: b, Binary: other}}) {
		t.Errorf("resolved: installs %v, skipped %v", installs, skipped)
	}
	t.Setenv("HOME", "")
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	installs, skipped = dryRunInstalls(record)
	if !slices.Equal(installs, []string{a, b}) || len(skipped) != 0 {
		t.Errorf("unresolved: installs %v, skipped %v", installs, skipped)
	}
}

func TestUpgradeAdoptsAnInstallWhoseBushiIsGone(t *testing.T) {
	home := t.TempDir()
	t.Setenv(globalrecord.HomeEnv, home)
	b, _ := filepath.EvalSymlinks(t.TempDir())
	gone := filepath.Join(t.TempDir(), "bushi")
	installWithBinary(t, home, b, gone)
	var out bytes.Buffer
	converged, skipped, failed, err := convergeRecorded(home, &out)
	if err != nil || len(failed) != 0 || len(skipped) != 0 || !slices.Equal(converged, []string{b}) {
		t.Fatalf("converged %v, skipped %v, failed %v, err = %v, output:\n%s", converged, skipped, failed, err, out.String())
	}
	if settings, _ := os.ReadFile(filepath.Join(b, "settings.json")); bytes.Contains(settings, []byte(gone)) {
		t.Errorf("the adopted install still runs %s:\n%s", gone, settings)
	}
}

func TestEngramReportSaysCurrentOnlyWhenVerified(t *testing.T) {
	var out bytes.Buffer
	writeEngramUpgrade(&out, engram.Upgraded{From: "3.6.0", To: "3.6.0", Notes: []string{"could not download the latest engram"}})
	if !strings.Contains(out.String(), "engram 3.6.0 was not upgraded") || strings.Contains(out.String(), "is current") {
		t.Errorf("output:\n%s", out.String())
	}
}

func TestAFailedHandoffSaysTheNewVersionIsInstalledButCouldNotStart(t *testing.T) {
	prev := execUpgraded
	t.Cleanup(func() { execUpgraded = prev })
	var from string
	execUpgraded = func(_ string, _ *os.File, f string, _ bool) error { from = f; return syscall.ENOEXEC }
	err := handOff("/opt/homebrew/bin/bushi", nil, selfupdate.Outcome{From: "1.3.0", To: "1.4.0", Replaced: true}, false)
	if from != "1.3.0" || err == nil || err.Error() != "bushi 1.4.0 is installed, but it could not start (exec format error); run bushi upgrade again" {
		t.Errorf("from %q, err %v", from, err)
	}
}
