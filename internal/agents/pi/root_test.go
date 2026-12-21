package pi

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestResolveDirPrefersPiCodingAgentDir(t *testing.T) {
	custom := t.TempDir()
	got, err := ResolveDir(func(k string) string {
		if k == "PI_CODING_AGENT_DIR" {
			return custom
		}
		return ""
	}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	want, _ := filepath.EvalSymlinks(custom)
	if got != want {
		t.Fatalf("dir = %q, want %q", got, want)
	}
}

func TestResolveDirDefaultsToTheHomeAgentDir(t *testing.T) {
	home := t.TempDir()
	got, err := ResolveDir(func(string) string { return "" }, home)
	if err != nil {
		t.Fatal(err)
	}
	real, _ := filepath.EvalSymlinks(home)
	if want := filepath.Join(real, ".pi", "agent"); got != want {
		t.Fatalf("dir = %q, want %q", got, want)
	}
}

func TestResolveDirExpandsATildeAsPiDoes(t *testing.T) {
	home := t.TempDir()
	real, _ := filepath.EvalSymlinks(home)
	for value, want := range map[string]string{"~": real, "~/pix": filepath.Join(home, "pix")} {
		if got, err := ResolveDir(func(string) string { return value }, home); err != nil || got != want {
			t.Errorf("ResolveDir(%q) = %q, %v, want %q", value, got, err, want)
		}
	}
}

func TestResolveDirNeedsAHomeWithoutTheVariable(t *testing.T) {
	if _, err := ResolveDir(func(string) string { return "" }, ""); err == nil || !strings.Contains(err.Error(), "PI_CODING_AGENT_DIR") {
		t.Fatalf("err = %v, want one naming PI_CODING_AGENT_DIR", err)
	}
}

func version(out string, err error) func(context.Context) (string, error) {
	return func(context.Context) (string, error) { return out, err }
}

func TestPreflightRefusesWhenPiIsMissingAndNamesTheInstaller(t *testing.T) {
	err := Adapter{Version: version("", &exec.Error{Name: "pi", Err: exec.ErrNotFound})}.Preflight()
	if err == nil || !strings.Contains(err.Error(), InstallCommand) {
		t.Fatalf("err = %v, want the install command %q", err, InstallCommand)
	}
}

func TestPreflightRefusesAnOlderPiAndSaysToUpdate(t *testing.T) {
	err := Adapter{Version: version("1.9.4\n", nil)}.Preflight()
	if err == nil || !strings.Contains(err.Error(), "pi update") || !strings.Contains(err.Error(), "1.9.4") || !strings.Contains(err.Error(), MinVersion) {
		t.Fatalf("err = %v, want 1.9.4, %s and pi update", err, MinVersion)
	}
}

func TestPreflightRefusesAnUnreadableVersion(t *testing.T) {
	for _, v := range []func(context.Context) (string, error){version("no version here", nil), version("", errors.New("exit status 1"))} {
		if err := (Adapter{Version: v}).Preflight(); err == nil {
			t.Fatal("Preflight accepted a version it could not read")
		}
	}
}

func TestPreflightAcceptsTheFloorAndNewer(t *testing.T) {
	for _, v := range []string{MinVersion + "\n", "1.10.1", "2.0.0"} {
		if err := (Adapter{Version: version(v, nil)}).Preflight(); err != nil {
			t.Fatalf("Preflight(%q) = %v, want nil", v, err)
		}
	}
}

func TestCommandVersionRunsPiFromPath(t *testing.T) {
	bin := t.TempDir()
	script := filepath.Join(bin, "pi")
	if err := os.WriteFile(script, []byte(fmt.Sprintf("#!/bin/sh\necho %s\n", "1.10.0")), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	out, err := CommandVersion(context.Background())
	if err != nil || strings.TrimSpace(out) != "1.10.0" {
		t.Fatalf("CommandVersion = %q, %v", out, err)
	}
}
