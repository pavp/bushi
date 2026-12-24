package opencode

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func preflight(out string, err error) error {
	return Adapter{Version: func(context.Context) (string, error) { return out, err }}.Preflight()
}

func TestPreflightAcceptsTheFloorAndNewer(t *testing.T) {
	for _, out := range []string{"opencode v2.6.0\n", "opencode v2.6.7\n", "2.10.0", "v3.0.1\n"} {
		if err := preflight(out, nil); err != nil {
			t.Errorf("Preflight on %q = %v, want nil", out, err)
		}
	}
}

func TestPreflightRefusesWhatBushiCannotRunOnAndNamesTheNextStep(t *testing.T) {
	const install = "npm install -g @opencode/cli@latest"
	for _, tt := range []struct {
		name, out string
		err       error
		want      []string
	}{
		{"v1", "1.19.6\n", nil, []string{"1.19.6", MinVersion, install}},
		{"an older v2", "opencode v2.5.1\n", nil, []string{"2.5.1", MinVersion, install}},
		{"a missing binary", "", errors.New("executable file not found"), []string{"executable file not found", install}},
		{"text with no version", "Welcome to the wrapper\n", nil, []string{"Welcome to the wrapper", "opencode --version"}},
		{"a version inside other text", "wrapper for 2.6.7 ready\n", nil, []string{"opencode --version"}},
		{"a prerelease of the floor", "opencode v2.6.0-beta.1\n", nil, []string{"2.6.0-beta.1", "opencode --version"}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			err := preflight(tt.out, tt.err)
			if err == nil {
				t.Fatal("Preflight accepted it")
			}
			for _, want := range tt.want {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("err = %q, want it to hold %q", err, want)
				}
			}
		})
	}
}

func TestPreflightKeepsALongAnswerShort(t *testing.T) {
	err := preflight(strings.Repeat("x", 5000), nil)
	if err == nil {
		t.Fatal("Preflight accepted it")
	}
	if len(err.Error()) > 400 {
		t.Errorf("the refusal has %d characters, want at most 400: %v", len(err.Error()), err)
	}
}

func TestCommandVersionRunsOpencodeFromPath(t *testing.T) {
	bin := t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, "opencode"), []byte("#!/bin/sh\necho \"opencode v2.6.7 $1\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
	out, err := CommandVersion(context.Background())
	if err != nil || strings.TrimSpace(out) != "opencode v2.6.7 --version" {
		t.Errorf("CommandVersion = %q, %v", out, err)
	}
}
