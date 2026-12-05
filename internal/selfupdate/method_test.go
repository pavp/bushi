package selfupdate

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pavp/bushi/internal/execrun"
)

func noBrew(string) (string, error) { return "", errors.New("not found") }
func writable(string) bool          { return true }

func TestDetectMethod(t *testing.T) {
	prefix := t.TempDir()
	brew := filepath.Join(prefix, "bin", "brew")
	os.MkdirAll(filepath.Dir(brew), 0o755)
	os.WriteFile(brew, []byte("#!/bin/sh\n"), 0o755)
	cellar := filepath.Join(prefix, "Cellar", "bushi", "1.0.0", "bin", "bushi")

	cases := []struct {
		name, resolved, version string
		writable                func(string) bool
		want                    Method
		reason                  string
	}{
		{"brew", cellar, "1.0.0", writable, Brew, ""},
		{"release", "/home/u/.local/bin/bushi", "1.0.0", writable, Release, ""},
		{"dev build", "/home/u/go/bin/bushi", "dev", writable, Manual, "development build"},
		{"snapshot", "/home/u/.local/bin/bushi", "0.0.0-SNAPSHOT-abc", writable, Manual, "development build"},
		{"nix", "/nix/store/abc-bushi/bin/bushi", "1.0.0", writable, Manual, "nix"},
		{"mise", "/home/u/.local/share/mise/installs/bushi/1.0.0/bushi", "1.0.0", writable, Manual, "mise"},
		{"unwritable", "/usr/local/bin/bushi", "1.0.0", func(string) bool { return false }, Manual, "cannot write"},
	}
	for _, c := range cases {
		got := DetectMethod(c.resolved, c.version, noBrew, c.writable)
		if got.Method != c.want || !strings.Contains(got.Reason, c.reason) {
			t.Errorf("%s: DetectMethod = %+v, want %s with reason containing %q", c.name, got, c.want, c.reason)
		}
		if got.Method == Manual && got.Command == "" {
			t.Errorf("%s: a manual method prints no command", c.name)
		}
		if strings.Contains(got.Command, "sudo") {
			t.Errorf("%s: command suggests sudo: %q", c.name, got.Command)
		}
	}
	if got := DetectMethod(cellar, "1.0.0", noBrew, writable); got.Brew != brew {
		t.Errorf("brew = %q, want the prefix brew %q", got.Brew, brew)
	}
}

type fakeRun struct {
	calls [][]string
	// streamed lists the calls made through stream, by their arguments.
	streamed []string
	out      map[string]string
	err      map[string]error
}

func (f *fakeRun) run(_ context.Context, argv []string, _ time.Duration) (execrun.Result, error) {
	f.calls = append(f.calls, argv)
	key := strings.Join(argv[1:], " ")
	return execrun.Result{Stdout: []byte(f.out[key])}, f.err[key]
}

func (f *fakeRun) stream(ctx context.Context, argv []string, to time.Duration, w io.Writer) (execrun.Result, error) {
	f.streamed = append(f.streamed, strings.Join(argv[1:], " "))
	res, err := f.run(ctx, argv, to)
	w.Write(res.Stdout)
	return res, err
}

func TestBrewUpgradeRunsTheFormula(t *testing.T) {
	f := &fakeRun{}
	if err := BrewUpgrade(context.Background(), f.run, "/opt/homebrew/bin/brew"); err != nil {
		t.Fatal(err)
	}
	if len(f.calls) != 1 || strings.Join(f.calls[0], " ") != "/opt/homebrew/bin/brew upgrade "+Formula {
		t.Errorf("calls = %v", f.calls)
	}
}

func TestBrewUpdateRunsTheTapRefresh(t *testing.T) {
	f := &fakeRun{}
	if err := BrewUpdate(context.Background(), f.run, "/opt/homebrew/bin/brew"); err != nil {
		t.Fatal(err)
	}
	if len(f.calls) != 1 || strings.Join(f.calls[0], " ") != "/opt/homebrew/bin/brew update" {
		t.Errorf("calls = %v", f.calls)
	}
}

func TestBrewTargetReadsTheStableVersion(t *testing.T) {
	f := &fakeRun{out: map[string]string{"info --json=v2 " + Formula: `{"formulae":[{"versions":{"stable":"1.3.0"}}]}`}}
	v, err := BrewTarget(context.Background(), f.run, "brew", Formula)
	if err != nil || v != (Version{1, 3, 0}) {
		t.Errorf("BrewTarget = %v, %v; want 1.3.0", v, err)
	}
}

func TestVersionOfReadsTheBinary(t *testing.T) {
	f := &fakeRun{out: map[string]string{"version": "bushi 1.4.0\n"}}
	if v, err := VersionOf(context.Background(), f.run, "/x/bushi"); err != nil || v != (Version{1, 4, 0}) {
		t.Errorf("VersionOf = %v, %v", v, err)
	}
	f.out["version"] = "bushi dev\n"
	if _, err := VersionOf(context.Background(), f.run, "/x/bushi"); err == nil {
		t.Error("VersionOf accepted a development build")
	}
}
