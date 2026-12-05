package execrun

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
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

// lineRecorder keeps each Write as one line and signals the first one.
type lineRecorder struct {
	mu    sync.Mutex
	lines []string
	first chan struct{}
}

func (r *lineRecorder) Write(p []byte) (int, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if len(r.lines) == 0 {
		close(r.first)
	}
	r.lines = append(r.lines, string(p))
	return len(p), nil
}

func TestStreamWritesEachLineAsItArrivesWithoutCarriageReturnsOrColours(t *testing.T) {
	gate := filepath.Join(t.TempDir(), "gate")
	p := script(t, "printf '==> Upgrading pavp/tap/bushi\\r\\n'\n"+
		"while [ ! -e "+gate+" ]; do sleep 0.05; done\n"+
		"printf '\\033[34m==>\\033[0m \\033[1mPouring\\033[0m bushi.tar.gz\\n'\n"+
		"printf '#   10%%\\r###   60%%\\r######  100.0%%\\n'\n"+
		"echo 'Warning: tap lags' >&2\n"+
		"printf 'no newline'\n")
	rec := &lineRecorder{first: make(chan struct{})}
	done := make(chan error, 1)
	var res Result
	go func() {
		var err error
		res, err = Stream(context.Background(), []string{p}, 10*time.Second, rec)
		done <- err
	}()
	select {
	case <-rec.first:
	case <-time.After(5 * time.Second):
		t.Fatal("the first line did not arrive while the command ran")
	}
	if err := os.WriteFile(gate, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	// stdout and stderr come through separate pipes, so only each stream keeps its order.
	var stdout []string
	warnings := 0
	for _, l := range rec.lines {
		if l == "Warning: tap lags\n" {
			warnings++
			continue
		}
		stdout = append(stdout, l)
	}
	want := "==> Upgrading pavp/tap/bushi\n|==> Pouring bushi.tar.gz\n|######  100.0%\n|no newline\n"
	if strings.Join(stdout, "|") != want || warnings != 1 {
		t.Errorf("lines = %q", rec.lines)
	}
	if !strings.Contains(string(res.Stdout), "\033[34m") || string(res.Stderr) != "Warning: tap lags\n" {
		t.Errorf("the result does not keep the raw output: %+v", res)
	}
}

func TestStreamReportsANonZeroExitLikeExec(t *testing.T) {
	p := script(t, "echo broken >&2; exit 3\n")
	var out strings.Builder
	res, err := Stream(context.Background(), []string{p}, 5*time.Second, &out)
	if err == nil || res.ExitCode != 3 || !strings.Contains(err.Error(), "exit 3: broken") || out.String() != "broken\n" {
		t.Errorf("res = %+v, err = %v, out = %q", res, err, out.String())
	}
}
