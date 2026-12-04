package install

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pavp/bushi/internal/engram"
	"github.com/pavp/bushi/internal/execrun"
	"github.com/pavp/bushi/internal/globalrecord"
)

const otherToolsLine = "other tools using engram will break; Bushi cannot detect them all"

func setBinary(t *testing.T, opts Options, b globalrecord.EngramBinary) {
	t.Helper()
	r := loadRecord(t, opts.RecordDir)
	r.Engram.Binary = &b
	if err := globalrecord.Save(opts.RecordDir, r); err != nil {
		t.Fatal(err)
	}
}

func downloadedBinary(t *testing.T, opts Options, content string) (string, string) {
	t.Helper()
	path := filepath.Join(opts.RecordDir, "bin", "engram")
	os.MkdirAll(filepath.Dir(path), 0o755)
	os.WriteFile(path, []byte(content), 0o755)
	sum := sha256.Sum256([]byte(content))
	return path, hex.EncodeToString(sum[:])
}

func TestRemoveEngramDeletesADownloadedBinaryWithAMatchingHash(t *testing.T) {
	t.Parallel()
	opts, _ := installedWithPlugin(t, true)
	path, hash := downloadedBinary(t, opts, "bin")
	setBinary(t, opts, globalrecord.EngramBinary{Method: globalrecord.MethodDownload, Path: path, Hash: hash})
	var out bytes.Buffer
	opts.Out, opts.RemoveEngram = &out, true
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("binary still there: %v", err)
	}
	if r := loadRecord(t, opts.RecordDir); r.Engram.Binary != nil {
		t.Errorf("record keeps %+v", r.Engram.Binary)
	}
	for _, want := range []string{"remove           engram.binary", otherToolsLine, "Engram memory data stays in"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("output lacks %q:\n%s", want, out.String())
		}
	}
}

func TestRemoveEngramRefusesAChangedDownload(t *testing.T) {
	t.Parallel()
	opts, _ := installedWithPlugin(t, true)
	path, _ := downloadedBinary(t, opts, "bin")
	setBinary(t, opts, globalrecord.EngramBinary{Method: globalrecord.MethodDownload, Path: path, Hash: strings.Repeat("0", 64)})
	var out bytes.Buffer
	opts.Out, opts.RemoveEngram = &out, true
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil {
		t.Error("deleted a binary whose hash changed")
	}
	if !strings.Contains(out.String(), "warning: kept engram: "+path+" changed since Bushi installed it; to remove it: rm "+path) {
		t.Errorf("output:\n%s", out.String())
	}
}

func TestRemoveEngramRunsBrewWhenEngramStillResolvesToTheFormula(t *testing.T) {
	t.Parallel()
	opts, fake := installedWithPlugin(t, true)
	cellar := filepath.Join(t.TempDir(), "Cellar", "engram")
	real := filepath.Join(cellar, "3.7.2", "bin", "engram")
	os.MkdirAll(filepath.Dir(real), 0o755)
	os.WriteFile(real, []byte("x"), 0o755)
	link := filepath.Join(t.TempDir(), "engram")
	os.Symlink(real, link)
	setBinary(t, opts, globalrecord.EngramBinary{Method: globalrecord.MethodBrew, Formula: engram.Formula})
	run, look := opts.Engram.Run, opts.Engram.LookPath
	opts.Engram.LookPath = func(name string) (string, error) {
		switch name {
		case "brew":
			return "/b/brew", nil
		case "engram":
			return link, nil
		}
		return look(name)
	}
	opts.Engram.Run = func(ctx context.Context, argv []string, timeout time.Duration) (execrun.Result, error) {
		if strings.Join(argv, " ") == "/b/brew --cellar "+engram.Formula {
			fake.calls = append(fake.calls, strings.Join(argv, " "))
			return execrun.Result{Stdout: []byte(cellar + "\n")}, nil
		}
		return run(ctx, argv, timeout)
	}
	opts.RemoveEngram = true
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if !contains(fake.calls, "/b/brew uninstall "+engram.Formula) {
		t.Errorf("calls = %v", fake.calls)
	}
}

func TestRemoveEngramIsSkippedWithAReason(t *testing.T) {
	t.Parallel()
	t.Run("not installed by Bushi", func(t *testing.T) {
		opts, _ := installedWithPlugin(t, true)
		var out bytes.Buffer
		opts.Out, opts.RemoveEngram = &out, true
		if err := Uninstall(opts); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(out.String(), "engram stays: Bushi did not install it") {
			t.Errorf("output:\n%s", out.String())
		}
	})
	t.Run("another install remains", func(t *testing.T) {
		opts, _ := installedWithPlugin(t, true)
		other := setup(t)
		other.RecordDir, other.Engram = opts.RecordDir, opts.Engram
		if err := Install(other); err != nil {
			t.Fatal(err)
		}
		path, hash := downloadedBinary(t, opts, "bin")
		setBinary(t, opts, globalrecord.EngramBinary{Method: globalrecord.MethodDownload, Path: path, Hash: hash})
		var out bytes.Buffer
		opts.Out, opts.RemoveEngram = &out, true
		if err := Uninstall(opts); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(path); err != nil || !strings.Contains(out.String(), "engram stays: Bushi is still installed in other config directories") {
			t.Errorf("stat %v, output:\n%s", err, out.String())
		}
	})
	t.Run("plugin uninstall failed", func(t *testing.T) {
		opts, _ := installedWithPlugin(t, true)
		path, hash := downloadedBinary(t, opts, "bin")
		setBinary(t, opts, globalrecord.EngramBinary{Method: globalrecord.MethodDownload, Path: path, Hash: hash})
		run := opts.Engram.Run
		opts.Engram.Run = func(ctx context.Context, argv []string, timeout time.Duration) (execrun.Result, error) {
			if argv[0] == "claude" {
				return execrun.Result{}, errors.New("exit 1")
			}
			return run(ctx, argv, timeout)
		}
		var out bytes.Buffer
		opts.Out, opts.RemoveEngram = &out, true
		if err := Uninstall(opts); err != nil {
			t.Fatal(err)
		}
		if _, err := os.Stat(path); err != nil || !strings.Contains(out.String(), "engram stays: the Engram plugin could not be removed") {
			t.Errorf("stat %v, output:\n%s", err, out.String())
		}
	})
}

func TestRemoveEngramDryRunOnlyPlans(t *testing.T) {
	t.Parallel()
	opts, _ := installedWithPlugin(t, true)
	path, hash := downloadedBinary(t, opts, "bin")
	setBinary(t, opts, globalrecord.EngramBinary{Method: globalrecord.MethodDownload, Path: path, Hash: hash})
	var out bytes.Buffer
	opts.Out, opts.RemoveEngram, opts.DryRun = &out, true, true
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); err != nil || !strings.Contains(out.String(), otherToolsLine) {
		t.Errorf("stat %v, output:\n%s", err, out.String())
	}
}
