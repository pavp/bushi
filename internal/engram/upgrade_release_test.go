package engram

import (
	"context"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pavp/bushi/internal/execrun"
)

// fileVersionRunner answers "<path> version" with the file's own content, so a binary's bytes are its version.
func fileVersionRunner(_ context.Context, argv []string, _ time.Duration) (execrun.Result, error) {
	data, err := os.ReadFile(argv[0])
	return execrun.Result{Stdout: data}, err
}

func releaseEngram(t *testing.T, current, served string) (Deps, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "engram")
	os.WriteFile(path, []byte("engram "+current+"\n"), 0o755)
	r := serveRelease(t, tarball(t, "engram", []byte(served)), func(sum string) string { return sum + "  engram_3.7.2_darwin_arm64.tar.gz\n" })
	return Deps{Run: fileVersionRunner, LookPath: func(string) (string, error) { return path, nil }, HTTP: r.srv.Client(),
		ReleaseURL: r.srv.URL + "/latest", GOOS: "darwin", GOARCH: "arm64", PathEnv: filepath.Dir(path)}, path
}

func TestUpgradeReplacesAReleaseEngram(t *testing.T) {
	d, path := releaseEngram(t, "3.6.0", "engram 3.7.2\n")
	u := Upgrade(context.Background(), d, "")
	if u.From != "3.6.0" || u.To != "3.7.2" || len(u.Notes) != 0 || u.Replaced == nil {
		t.Fatalf("Upgrade = %+v", u)
	}
	if got, _ := os.ReadFile(path); string(got) != "engram 3.7.2\n" {
		t.Errorf("engram = %q", got)
	}
	if real, _ := filepath.EvalSymlinks(path); u.Replaced.Path != real || u.Replaced.Hash != hashOf([]byte("engram 3.7.2\n")) {
		t.Errorf("Replaced = %+v", u.Replaced)
	}
}

func TestUpgradeKeepsTheOldEngramWhenTheNewOneReportsAnotherVersion(t *testing.T) {
	d, path := releaseEngram(t, "3.6.0", "engram 3.7.1\n")
	u := Upgrade(context.Background(), d, "")
	if u.To != "3.6.0" || u.Replaced != nil || len(u.Notes) != 1 || !strings.Contains(u.Notes[0], "left at 3.6.0") {
		t.Fatalf("Upgrade = %+v", u)
	}
	if got, _ := os.ReadFile(path); string(got) != "engram 3.6.0\n" {
		t.Errorf("engram = %q, want the old one", got)
	}
}

func TestUpgradeLeavesTheLatestReleaseEngramAlone(t *testing.T) {
	d, path := releaseEngram(t, "3.7.2", "engram 3.7.2\n")
	before, _ := os.Stat(path)
	if u := Upgrade(context.Background(), d, ""); u.Replaced != nil || len(u.Notes) != 0 || !u.Current {
		t.Fatalf("Upgrade = %+v", u)
	}
	if after, _ := os.Stat(path); !os.SameFile(before, after) {
		t.Error("the latest engram was rewritten")
	}
}

func TestUpgradeLeavesADevBuildEngramToItsOwner(t *testing.T) {
	d, _ := releaseEngram(t, "dev", "engram 3.7.2\n")
	if u := Upgrade(context.Background(), d, ""); u.Replaced != nil || len(u.Notes) != 1 {
		t.Fatalf("Upgrade = %+v", u)
	}
}

type pathRecorder struct {
	paths *[]string
	next  http.RoundTripper
}

func (p pathRecorder) RoundTrip(r *http.Request) (*http.Response, error) {
	*p.paths = append(*p.paths, r.URL.Path)
	return p.next.RoundTrip(r)
}

func TestUpgradeComparesTheTagBeforeDownloadingTheArchive(t *testing.T) {
	d, _ := releaseEngram(t, "3.7.2", "engram 3.7.2\n")
	var paths []string
	client := *d.HTTP
	client.Transport = pathRecorder{&paths, d.HTTP.Transport}
	d.HTTP = &client
	if u := Upgrade(context.Background(), d, ""); u.Replaced != nil || len(u.Notes) != 0 {
		t.Fatalf("Upgrade = %+v", u)
	}
	if !slices.Contains(paths, "/latest") || slices.Contains(paths, "/a.tar.gz") || slices.Contains(paths, "/checksums.txt") {
		t.Errorf("requested %v; an engram at the latest tag needs only the release info", paths)
	}
}

func TestUpgradeReplacesTheDownloadedEngramOffPath(t *testing.T) {
	d, path := releaseEngram(t, "3.6.0", "engram 3.7.2\n")
	d.LookPath = func(string) (string, error) { return "", os.ErrNotExist }
	d.PathEnv = t.TempDir()
	u := Upgrade(context.Background(), d, filepath.Dir(path))
	if u.From != "3.6.0" || u.To != "3.7.2" || u.Replaced == nil || !u.Current {
		t.Fatalf("Upgrade = %+v", u)
	}
	if got, _ := os.ReadFile(path); string(got) != "engram 3.7.2\n" {
		t.Errorf("engram = %q", got)
	}
}

func TestUpgradeIsNotCurrentWhenTheDownloadFails(t *testing.T) {
	d, _ := releaseEngram(t, "3.6.0", "engram 3.7.2\n")
	d.ReleaseURL += "-missing"
	if u := Upgrade(context.Background(), d, t.TempDir()); u.Current || u.To != "3.6.0" || len(u.Notes) != 1 {
		t.Fatalf("Upgrade = %+v", u)
	}
}
