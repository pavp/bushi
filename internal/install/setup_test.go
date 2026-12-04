package install

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/pavp/bushi/internal/execrun"
)

const setupCall = "/b/engram setup claude-code --protocol=slim --allow-memory-writes"

func TestInstallRunsEngramSetupForTheRuntime(t *testing.T) {
	t.Parallel()
	fake := &fakeEngram{present: true}
	opts := withRecord(t, setup(t))
	opts.Engram = fake.deps()
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if !contains(fake.calls, setupCall) {
		t.Errorf("calls = %v, want %q", fake.calls, setupCall)
	}
}

func TestAFailedEngramSetupIsAWarning(t *testing.T) {
	t.Parallel()
	fake := &fakeEngram{present: true}
	opts := withRecord(t, setup(t))
	opts.Engram = fake.deps()
	run := opts.Engram.Run
	opts.Engram.Run = func(ctx context.Context, argv []string, timeout time.Duration) (execrun.Result, error) {
		if len(argv) > 1 && argv[1] == "setup" {
			return execrun.Result{ExitCode: 1}, errors.New("engram setup claude-code: exit 1: claude not found")
		}
		return run(ctx, argv, timeout)
	}
	var out bytes.Buffer
	opts.Out = &out
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "warning: engram setup failed (engram setup claude-code: exit 1: claude not found); memory tools stay unavailable until it succeeds: run bushi install again") {
		t.Errorf("output:\n%s", out.String())
	}
}

func TestNoSetupWithoutAUsableEngram(t *testing.T) {
	t.Parallel()
	fake := &fakeEngram{}
	opts := withRecord(t, setup(t))
	opts.Engram = fake.deps()
	opts.Engram.GOOS = "plan9"
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if contains(fake.calls, setupCall) {
		t.Errorf("setup ran without engram: %v", fake.calls)
	}
}

func TestDryRunPlansTheSetupWithoutRunningIt(t *testing.T) {
	t.Parallel()
	fake := &fakeEngram{present: true}
	opts := withRecord(t, setup(t))
	opts.Engram = fake.deps()
	var out bytes.Buffer
	opts.Out, opts.DryRun = &out, true
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "install would run: "+setupCall) || contains(fake.calls, setupCall) {
		t.Errorf("calls %v, output:\n%s", fake.calls, out.String())
	}
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}
