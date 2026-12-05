package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/pavp/bushi/internal/engram"
	"github.com/pavp/bushi/internal/globalrecord"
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
	converged, failed, err := convergeRecorded(home, &out)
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
