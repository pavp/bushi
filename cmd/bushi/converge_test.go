package main

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"github.com/pavp/bushi/internal/globalrecord"
)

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
	lock, release, err := globalrecord.LockInheritable(home, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	t.Setenv(upgradeLockFDEnv, fmt.Sprint(lock.Fd()))
	t.Setenv(upgradeFromEnv, "1.3.0")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"upgrade"}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d, stderr: %s\nstdout:\n%s", code, stderr.String(), stdout.String())
	}
	for _, w := range []string{"upgraded bushi 1.3.0 -> dev", "engram 3.7.2 is current", "not installed with brew", "converged " + a, "Restart your Claude Code sessions"} {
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
	failed, err := convergeRecorded(home, &out)
	if err != nil || failed != 1 {
		t.Fatalf("failed = %d, err = %v, output:\n%s", failed, err, out.String())
	}
	if _, err := os.Stat(agent); err != nil {
		t.Errorf("the removed agent was not restored in %s: %v", a, err)
	}
	if !strings.Contains(out.String(), "converged "+a) || !strings.Contains(out.String(), "failed "+b) {
		t.Errorf("output:\n%s", out.String())
	}
}
