package execrun

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

func script(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "fake")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestExecCapturesOutputAndDetachesStdin(t *testing.T) {
	p := script(t, "cat; echo out; echo err >&2\n")
	res, err := Exec(context.Background(), []string{p}, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if string(res.Stdout) != "out\n" || string(res.Stderr) != "err\n" || res.ExitCode != 0 {
		t.Errorf("res = %+v", res)
	}
}

func TestExecReportsANonZeroExitWithItsStderr(t *testing.T) {
	p := script(t, "echo broken >&2; exit 3\n")
	res, err := Exec(context.Background(), []string{p, "a"}, 5*time.Second)
	if err == nil || res.ExitCode != 3 || !strings.Contains(err.Error(), "exit 3") || !strings.Contains(err.Error(), "broken") {
		t.Errorf("res = %+v, err = %v", res, err)
	}
}

func TestExecKillsTheWholeProcessGroupOnTimeout(t *testing.T) {
	pidFile := filepath.Join(t.TempDir(), "pid")
	p := script(t, "sleep 30 & echo $! > "+pidFile+"; wait\n")
	start := time.Now()
	_, err := Exec(context.Background(), []string{p}, 300*time.Millisecond)
	if err == nil || !strings.Contains(err.Error(), "timed out after 300ms") {
		t.Fatalf("err = %v", err)
	}
	if time.Since(start) > 3*time.Second {
		t.Errorf("Exec returned after %s", time.Since(start))
	}
	data, _ := os.ReadFile(pidFile)
	pid, _ := strconv.Atoi(strings.TrimSpace(string(data)))
	time.Sleep(100 * time.Millisecond)
	if pid > 0 && syscall.Kill(pid, 0) == nil {
		syscall.Kill(pid, syscall.SIGKILL)
		t.Error("the child process outlived the timeout")
	}
}

func TestExecReportsAMissingBinary(t *testing.T) {
	if _, err := Exec(context.Background(), []string{filepath.Join(t.TempDir(), "absent")}, time.Second); err == nil {
		t.Error("missing binary ran")
	}
}
