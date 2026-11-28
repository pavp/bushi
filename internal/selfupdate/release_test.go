package selfupdate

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
	"strings"
	"testing"
)

func archive(t *testing.T, name string, body []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	tw.Write(body)
	tw.Close()
	gz.Close()
	return buf.Bytes()
}

func sum(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// fakeGitHub serves a release page redirect and the assets of one tag.
func fakeGitHub(t *testing.T, tag string, assets map[string][]byte, latestStatus int) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/releases/latest" {
			if latestStatus != http.StatusFound {
				w.WriteHeader(latestStatus)
				return
			}
			http.Redirect(w, r, "/releases/tag/"+tag, http.StatusFound)
			return
		}
		prefix := "/releases/download/" + tag + "/"
		if body, ok := assets[strings.TrimPrefix(r.URL.Path, prefix)]; ok && strings.HasPrefix(r.URL.Path, prefix) {
			w.Write(body)
			return
		}
		http.NotFound(w, r)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func TestLatestTagReadsTheRedirect(t *testing.T) {
	srv := fakeGitHub(t, "v1.4.0", nil, http.StatusFound)
	tag, err := LatestTag(context.Background(), srv.Client(), srv.URL)
	if err != nil || tag != "v1.4.0" {
		t.Errorf("LatestTag = %q, %v; want v1.4.0", tag, err)
	}
}

func TestLatestTagIsUnknownWhenRateLimitedOrOffline(t *testing.T) {
	for _, status := range []int{http.StatusForbidden, http.StatusTooManyRequests} {
		srv := fakeGitHub(t, "v1.4.0", nil, status)
		if _, err := LatestTag(context.Background(), srv.Client(), srv.URL); !errors.Is(err, ErrUnknown) {
			t.Errorf("status %d: err = %v, want ErrUnknown", status, err)
		}
	}
	srv := fakeGitHub(t, "v1.4.0", nil, http.StatusFound)
	srv.Close()
	if _, err := LatestTag(context.Background(), http.DefaultClient, srv.URL); !errors.Is(err, ErrUnknown) {
		t.Errorf("offline: err = %v, want ErrUnknown", err)
	}
}

func TestLatestTagRefusesATagThatIsNotAVersion(t *testing.T) {
	srv := fakeGitHub(t, "nightly", nil, http.StatusFound)
	if _, err := LatestTag(context.Background(), srv.Client(), srv.URL); err == nil || errors.Is(err, ErrUnknown) {
		t.Errorf("err = %v, want a hard error", err)
	}
}

func TestLatestTagSaysWhenNothingIsPublished(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "/releases", http.StatusFound)
	}))
	defer srv.Close()
	_, err := LatestTag(context.Background(), srv.Client(), srv.URL)
	if err == nil || !strings.Contains(err.Error(), "no release") {
		t.Errorf("err = %v, want no release published", err)
	}
}

func TestDownloadVerifiesTheChecksumAndExtractsBushi(t *testing.T) {
	bin := []byte("new bushi")
	name := "bushi_1.4.0_darwin_arm64.tar.gz"
	arc := archive(t, "bushi", bin)
	srv := fakeGitHub(t, "v1.4.0", map[string][]byte{name: arc, "checksums.txt": []byte(fmt.Sprintf("%s  %s\n", sum(arc), name))}, http.StatusFound)
	got, err := Download(context.Background(), srv.Client(), srv.URL, "v1.4.0", "darwin", "arm64")
	if err != nil || string(got) != string(bin) {
		t.Errorf("Download = %q, %v; want %q", got, err, bin)
	}
}

func TestDownloadRefusesAWrongOrMissingChecksum(t *testing.T) {
	name := "bushi_1.4.0_linux_amd64.tar.gz"
	arc := archive(t, "bushi", []byte("tampered"))
	for label, sums := range map[string]string{
		"mismatch": fmt.Sprintf("%s  %s\n", sum([]byte("other")), name),
		"missing":  fmt.Sprintf("%s  bushi_1.4.0_darwin_amd64.tar.gz\n", sum(arc)),
	} {
		srv := fakeGitHub(t, "v1.4.0", map[string][]byte{name: arc, "checksums.txt": []byte(sums)}, http.StatusFound)
		if _, err := Download(context.Background(), srv.Client(), srv.URL, "v1.4.0", "linux", "amd64"); err == nil {
			t.Errorf("%s: Download accepted the archive", label)
		}
	}
}

func TestParseVersion(t *testing.T) {
	for _, s := range []string{"1.2.3", "v1.2.3"} {
		if v, ok := ParseVersion(s); !ok || v != (Version{1, 2, 3}) {
			t.Errorf("ParseVersion(%q) = %v, %v", s, v, ok)
		}
	}
	for _, s := range []string{"dev", "0.0.0-SNAPSHOT-baaecc5", "1.2", "v1.2.3.4", "1.x.3"} {
		if _, ok := ParseVersion(s); ok {
			t.Errorf("ParseVersion(%q) accepted a version that is not clean X.Y.Z", s)
		}
	}
	if !(Version{1, 2, 3}).Less(Version{1, 10, 0}) || (Version{2, 0, 0}).Less(Version{1, 9, 9}) {
		t.Error("Less does not compare numerically")
	}
}
