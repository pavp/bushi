package engram

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pavp/bushi/internal/execrun"
	"github.com/pavp/bushi/internal/globalrecord"
)

func tarball(t *testing.T, name string, body []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	tw.WriteHeader(&tar.Header{Name: "README.md", Mode: 0o644, Size: 2})
	tw.Write([]byte("hi"))
	tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body))})
	tw.Write(body)
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

type fakeRelease struct {
	srv      *httptest.Server
	archive  []byte
	checksum string
}

func serveRelease(t *testing.T, archive []byte, checksums func(sum string) string) *fakeRelease {
	t.Helper()
	r := &fakeRelease{archive: archive}
	sum := sha256.Sum256(archive)
	r.checksum = hex.EncodeToString(sum[:])
	mux := http.NewServeMux()
	r.srv = httptest.NewServer(mux)
	t.Cleanup(r.srv.Close)
	mux.HandleFunc("/latest", func(w http.ResponseWriter, _ *http.Request) {
		fmt.Fprintf(w, `{"tag_name":"v3.7.2","assets":[{"name":"checksums.txt","browser_download_url":"%[1]s/checksums.txt"},{"name":"engram_3.7.2_darwin_arm64.tar.gz","browser_download_url":"%[1]s/a.tar.gz"}]}`, r.srv.URL)
	})
	mux.HandleFunc("/checksums.txt", func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, checksums(r.checksum)) })
	mux.HandleFunc("/a.tar.gz", func(w http.ResponseWriter, _ *http.Request) { w.Write(r.archive) })
	return r
}

func versionRunner(calls *[]string) execrun.Runner {
	return func(_ context.Context, argv []string, _ time.Duration) (execrun.Result, error) {
		*calls = append(*calls, strings.Join(argv, " "))
		if argv[len(argv)-1] == "version" {
			return execrun.Result{Stdout: []byte("engram 3.7.2\n")}, nil
		}
		return execrun.Result{}, nil
	}
}

func downloadDeps(r *fakeRelease, calls *[]string) Deps {
	return Deps{
		Run:        versionRunner(calls),
		LookPath:   func(string) (string, error) { return "", errors.New("not found") },
		HTTP:       r.srv.Client(),
		ReleaseURL: r.srv.URL + "/latest",
		GOOS:       "darwin",
		GOARCH:     "arm64",
		PathEnv:    "/usr/bin:/bin",
	}
}

func TestAcquireDownloadsAndVerifiesTheChecksum(t *testing.T) {
	body := []byte("#!/bin/sh\necho engram 3.7.2\n")
	r := serveRelease(t, tarball(t, "engram", body), func(sum string) string {
		return "deadbeef  engram_3.7.2_linux_amd64.tar.gz\n" + sum + "  engram_3.7.2_darwin_arm64.tar.gz\n"
	})
	var calls []string
	binDir := filepath.Join(t.TempDir(), "bin")
	got, err := Acquire(context.Background(), downloadDeps(r, &calls), binDir)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(binDir, "engram")
	data, err := os.ReadFile(path)
	if err != nil || !bytes.Equal(data, body) {
		t.Fatalf("installed binary = %q, %v", data, err)
	}
	if info, _ := os.Stat(path); info.Mode().Perm() != 0o755 {
		t.Errorf("mode = %o", info.Mode().Perm())
	}
	sum := sha256.Sum256(body)
	want := globalrecord.EngramBinary{Method: globalrecord.MethodDownload, Path: path, Hash: hex.EncodeToString(sum[:])}
	if got.Owned == nil || *got.Owned != want {
		t.Errorf("owned = %+v, want %+v", got.Owned, want)
	}
	if got.Binary.Status != Current || got.Binary.Path != path {
		t.Errorf("binary = %+v", got.Binary)
	}
	if len(got.Notes) != 1 || !strings.Contains(got.Notes[0], binDir+" is not on PATH") {
		t.Errorf("notes = %v", got.Notes)
	}
	d := downloadDeps(r, &calls)
	d.PathEnv = "/usr/bin:" + binDir + "/"
	if again, err := Acquire(context.Background(), d, binDir); err != nil || len(again.Notes) != 0 {
		t.Errorf("bin dir on PATH with a trailing slash: notes %v, err %v", again.Notes, err)
	}
}

func TestAcquireReplacesALeftoverNewFile(t *testing.T) {
	body := []byte("bin")
	r := serveRelease(t, tarball(t, "engram", body), func(sum string) string { return sum + "  engram_3.7.2_darwin_arm64.tar.gz\n" })
	binDir := t.TempDir()
	target := filepath.Join(t.TempDir(), "elsewhere")
	os.WriteFile(target, []byte("keep"), 0o644)
	os.Symlink(target, filepath.Join(binDir, "engram.new"))
	var calls []string
	if _, err := Acquire(context.Background(), downloadDeps(r, &calls), binDir); err != nil {
		t.Fatal(err)
	}
	if data, _ := os.ReadFile(target); string(data) != "keep" {
		t.Errorf("wrote through the leftover symlink: %q", data)
	}
}

func TestAcquireFailsClosedWithoutAMatchingChecksum(t *testing.T) {
	for name, checksums := range map[string]func(string) string{
		"mismatch": func(string) string { return strings.Repeat("0", 64) + "  engram_3.7.2_darwin_arm64.tar.gz\n" },
		"no line":  func(string) string { return strings.Repeat("0", 64) + "  engram_3.7.2_linux_amd64.tar.gz\n" },
	} {
		t.Run(name, func(t *testing.T) {
			r := serveRelease(t, tarball(t, "engram", []byte("x")), checksums)
			var calls []string
			binDir := filepath.Join(t.TempDir(), "bin")
			if _, err := Acquire(context.Background(), downloadDeps(r, &calls), binDir); err == nil || !strings.Contains(err.Error(), "checksum") {
				t.Fatalf("err = %v, want a checksum error", err)
			}
			if entries, _ := os.ReadDir(binDir); len(entries) != 0 {
				t.Errorf("left files behind: %v", entries)
			}
		})
	}
}

func TestAcquireRefusesAnArchiveWithoutTheBinary(t *testing.T) {
	r := serveRelease(t, tarball(t, "other", []byte("x")), func(sum string) string { return sum + "  engram_3.7.2_darwin_arm64.tar.gz\n" })
	var calls []string
	if _, err := Acquire(context.Background(), downloadDeps(r, &calls), t.TempDir()); err == nil || !strings.Contains(err.Error(), "no engram binary") {
		t.Errorf("err = %v", err)
	}
}

func TestAcquireUsesBrewWhenPresent(t *testing.T) {
	var calls []string
	installed := false
	d := Deps{
		Run: func(ctx context.Context, argv []string, timeout time.Duration) (execrun.Result, error) {
			if argv[0] == "/b/brew" {
				installed = true
			}
			return versionRunner(&calls)(ctx, argv, timeout)
		},
		LookPath: func(name string) (string, error) {
			switch {
			case name == "brew":
				return "/b/brew", nil
			case name == "engram" && installed:
				return "/b/engram", nil
			}
			return "", errors.New("not found")
		},
	}
	got, err := Acquire(context.Background(), d, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if calls[0] != "/b/brew install gentleman-programming/tap/engram" {
		t.Errorf("calls = %v", calls)
	}
	if got.Owned == nil || *got.Owned != (globalrecord.EngramBinary{Method: globalrecord.MethodBrew, Formula: Formula}) {
		t.Errorf("owned = %+v", got.Owned)
	}
	if got.Binary.Path != "/b/engram" || got.Binary.Status != Current {
		t.Errorf("binary = %+v", got.Binary)
	}
}
