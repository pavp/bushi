package main

import (
	"bytes"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/agents/pi"
	"github.com/pavp/bushi/internal/globalrecord"
)

// isolatePi is isolate with a pi of version on PATH and its agent directory.
func isolatePi(t *testing.T, version string) (claudeDir, piDir string) {
	t.Helper()
	claudeDir = isolate(t)
	piDir = t.TempDir()
	t.Setenv("PI_CODING_AGENT_DIR", piDir)
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "pi"), []byte("#!/bin/sh\necho "+version+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return claudeDir, piDir
}

func TestRuntimePiInstallsChecksAndUninstallsOnlyPi(t *testing.T) {
	claudeDir, piDir := isolatePi(t, pi.MinVersion)
	var before bytes.Buffer
	run([]string{"doctor", "--offline", "--runtime", "pi"}, &before, &bytes.Buffer{})
	if want := "fix: run bushi install --runtime pi\n"; !strings.Contains(before.String(), want) || strings.Contains(before.String(), "run bushi install\n") {
		t.Errorf("doctor before the install does not name the Pi install command:\n%s", before.String())
	}
	runOK(t, "install", "--runtime", "pi")
	if _, err := os.Stat(filepath.Join(piDir, "bushi", "package", "index.ts")); err != nil {
		t.Errorf("no Pi package: %v", err)
	}
	if entries, _ := os.ReadDir(claudeDir); len(entries) != 0 {
		t.Errorf("--runtime pi wrote in the Claude Code directory: %v", entries)
	}

	var stdout, stderr bytes.Buffer
	run([]string{"doctor", "--offline", "--runtime", "pi"}, &stdout, &stderr)
	if out := stdout.String(); !strings.Contains(out, "ok    pi-version") || !strings.Contains(out, "ok    pi-package") || strings.Contains(out, "claude-version") {
		t.Errorf("doctor --runtime pi:\n%s%s", out, stderr.String())
	}

	runOK(t, "install")
	claude := snapshot(t, claudeDir)
	runOK(t, "uninstall", "--yes", "--runtime", "pi")
	if entries, _ := os.ReadDir(piDir); len(entries) != 0 {
		t.Errorf("uninstall --runtime pi left %v", entries)
	}
	if after := snapshot(t, claudeDir); !maps.Equal(after, claude) {
		t.Errorf("uninstall --runtime pi changed the Claude Code install: %v, want %v", slices.Sorted(maps.Keys(after)), slices.Sorted(maps.Keys(claude)))
	}
}

func TestUpgradeConvergesARecordedPiInstallAsPi(t *testing.T) {
	_, piDir := isolatePi(t, pi.MinVersion)
	runOK(t, "install", "--runtime", "pi")
	index := filepath.Join(piDir, "bushi", "package", "index.ts")
	want, err := os.ReadFile(index)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(index); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	recordDir := os.Getenv(globalrecord.HomeEnv)
	converged, skipped, failed, err := convergeRecorded(recordDir, &out)
	if err != nil || len(converged) != 1 || !globalrecord.SameDir(converged[0], piDir) || len(skipped)+len(failed) != 0 {
		t.Fatalf("converged %v, skipped %v, failed %v, err = %v, output:\n%s", converged, skipped, failed, err, out.String())
	}
	if got, _ := os.ReadFile(index); !bytes.Equal(got, want) {
		t.Error("the Pi package was not restored")
	}
	if _, err := os.Stat(filepath.Join(piDir, "agents")); !os.IsNotExist(err) {
		t.Errorf("Claude Code's files are in the Pi directory: %v", err)
	}
	record, err := globalrecord.Load(recordDir)
	if err != nil || len(record.Installs) != 1 || record.Installs[0].Runtime != pi.RuntimeID {
		t.Errorf("record after the upgrade: %+v, %v", record, err)
	}
}

func TestDoctorAllChecksARecordedPiInstallAsPi(t *testing.T) {
	isolatePi(t, pi.MinVersion)
	runOK(t, "install", "--runtime", "pi")
	var stdout, stderr bytes.Buffer
	run([]string{"doctor", "--all", "--offline"}, &stdout, &stderr)
	if out := stdout.String(); !strings.Contains(out, "ok    pi-package") || !strings.Contains(out, "ok    artifacts") || strings.Contains(out, "claude-version") {
		t.Errorf("doctor --all:\n%s%s", out, stderr.String())
	}
}

func TestWithoutTheFlagOrWithClaudeCodeTheCommandsTargetClaudeCode(t *testing.T) {
	for _, flag := range [][]string{nil, {"--runtime", "claude-code"}} {
		claudeDir, piDir := isolatePi(t, pi.MinVersion)
		runOK(t, append([]string{"install"}, flag...)...)
		if _, err := os.Stat(filepath.Join(claudeDir, "output-styles", "bushi.md")); err != nil {
			t.Errorf("%v: no Claude Code install: %v", flag, err)
		}
		runOK(t, append([]string{"uninstall", "--yes"}, flag...)...)
		if entries, _ := os.ReadDir(piDir); len(entries) != 0 {
			t.Errorf("%v: wrote in the Pi directory: %v", flag, entries)
		}
	}
}

func TestRuntimeRefusesWhatItCannotDoAndWritesNothing(t *testing.T) {
	for _, tc := range []struct {
		args []string
		want string
	}{
		{[]string{"install", "--runtime", "codex"}, "claude-code, pi"},
		{[]string{"install", "--runtime"}, "claude-code, pi"},
		{[]string{"uninstall", "--yes", "--runtime", "codex"}, "claude-code, pi"},
		{[]string{"doctor", "--runtime", "codex"}, "claude-code, pi"},
		{[]string{"install", "--runtime", "pi", "--permission-mode", "plan"}, "--permission-mode"},
		{[]string{"install", "--runtime", "pi", "--no-plan-gate"}, "--no-plan-gate"},
		{[]string{"doctor", "--all", "--runtime", "pi"}, "--all"},
	} {
		claudeDir, piDir := isolatePi(t, pi.MinVersion)
		var stdout, stderr bytes.Buffer
		if code := run(tc.args, &stdout, &stderr); code != 2 || !strings.Contains(stderr.String(), tc.want) || stdout.Len() != 0 {
			t.Errorf("%v: exit %d, stderr %q, stdout %q, want 2 naming %q", tc.args, code, stderr.String(), stdout.String(), tc.want)
		}
		for _, dir := range []string{claudeDir, piDir} {
			if entries, _ := os.ReadDir(dir); len(entries) != 0 {
				t.Errorf("%v: wrote %v", tc.args, entries)
			}
		}
	}
}

func TestInstallOnAnOlderPiExitsOneAndWritesNothing(t *testing.T) {
	_, piDir := isolatePi(t, "1.9.9")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"install", "--runtime", "pi"}, &stdout, &stderr); code != 1 || !strings.Contains(stderr.String(), "pi update") {
		t.Errorf("exit %d, stderr %q, want 1 naming pi update", code, stderr.String())
	}
	if entries, _ := os.ReadDir(piDir); len(entries) != 0 {
		t.Errorf("wrote %v", entries)
	}
}

func TestHelpDocumentsRuntime(t *testing.T) {
	var stdout, stderr bytes.Buffer
	run([]string{"help"}, &stdout, &stderr)
	if n := strings.Count(stdout.String(), "[--runtime <runtime>]"); n != 3 {
		t.Errorf("help names [--runtime <runtime>] %d times, want install, uninstall and doctor", n)
	}
}
