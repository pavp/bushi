package main

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

func releaseArchive(t *testing.T, body string) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	tw.WriteHeader(&tar.Header{Name: "bushi", Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg})
	tw.Write([]byte(body))
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

// serveReleases serves v1.2.0 as the latest release and v1.1.0, with checksums that sums returns.
func serveReleases(t *testing.T, sums func(name string, archive []byte) string) *httptest.Server {
	t.Helper()
	files := map[string][]byte{}
	for _, v := range []string{"1.1.0", "1.2.0"} {
		name := fmt.Sprintf("bushi_%s_%s_%s.tar.gz", v, runtime.GOOS, runtime.GOARCH)
		arc := releaseArchive(t, "bushi "+v+"\n")
		files["/releases/download/v"+v+"/"+name] = arc
		files["/releases/download/v"+v+"/checksums.txt"] = []byte(sums(name, arc))
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/releases/latest" {
			http.Redirect(w, r, "/releases/tag/v1.2.0", http.StatusFound)
			return
		}
		if b, ok := files[r.URL.Path]; ok {
			w.Write(b)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func goodSums(name string, arc []byte) string {
	s := sha256.Sum256(arc)
	return hex.EncodeToString(s[:]) + "  " + name + "\n"
}

func runInstallSh(t *testing.T, srv *httptest.Server, dir string, args ...string) (string, error) {
	t.Helper()
	script, _ := filepath.Abs("../../install.sh")
	// Reading the script makes it an input of the test, which does not see what sh reads.
	if _, err := os.ReadFile(script); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("sh", append([]string{script}, args...)...)
	cmd.Env = append(os.Environ(), "BUSHI_RELEASE_BASE="+srv.URL, "BUSHI_INSTALL_DIR="+dir)
	out, err := cmd.CombinedOutput()
	return string(out), err
}

func TestInstallShInstallsTheLatestRelease(t *testing.T) {
	dir := t.TempDir()
	out, err := runInstallSh(t, serveReleases(t, goodSums), dir)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "bushi")); string(got) != "bushi 1.2.0\n" {
		t.Errorf("installed %q", got)
	}
	if !strings.Contains(out, "Installed bushi 1.2.0") {
		t.Errorf("output:\n%s", out)
	}
}

func TestInstallShInstallsAGivenVersion(t *testing.T) {
	dir := t.TempDir()
	if out, err := runInstallSh(t, serveReleases(t, goodSums), dir, "v1.1.0"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "bushi")); string(got) != "bushi 1.1.0\n" {
		t.Errorf("installed %q", got)
	}
}

func TestInstallShRefusesAWrongOrMissingChecksum(t *testing.T) {
	for label, sums := range map[string]func(string, []byte) string{
		"mismatch": func(name string, _ []byte) string { return strings.Repeat("0", 64) + "  " + name + "\n" },
		"missing":  func(string, []byte) string { return strings.Repeat("0", 64) + "  other.tar.gz\n" },
	} {
		dir := t.TempDir()
		out, err := runInstallSh(t, serveReleases(t, sums), dir)
		if err == nil || !strings.Contains(out, "nothing was installed") {
			t.Errorf("%s: err %v, output:\n%s", label, err, out)
		}
		if _, err := os.Stat(filepath.Join(dir, "bushi")); err == nil {
			t.Errorf("%s: bushi was installed", label)
		}
	}
}

func TestInstallShRejectsAVersionThatIsNotXYZBeforeDownloading(t *testing.T) {
	for _, v := range []string{"1.2", "1.2.3.4", "v1..2"} {
		requests := 0
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { requests++; http.NotFound(w, r) }))
		dir := t.TempDir()
		out, err := runInstallSh(t, srv, dir, v)
		srv.Close()
		if err == nil || !strings.Contains(out, "is not X.Y.Z") || requests != 0 {
			t.Errorf("%s: err %v, %d requests, output:\n%s", v, err, requests, out)
		}
	}
}
