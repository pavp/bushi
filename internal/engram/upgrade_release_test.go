package engram

import (
	"context"
	"os"
	"path/filepath"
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
	u := Upgrade(context.Background(), d)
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
	u := Upgrade(context.Background(), d)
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
	if u := Upgrade(context.Background(), d); u.Replaced != nil || len(u.Notes) != 0 {
		t.Fatalf("Upgrade = %+v", u)
	}
	if after, _ := os.Stat(path); !os.SameFile(before, after) {
		t.Error("the latest engram was rewritten")
	}
}

func TestUpgradeLeavesADevBuildEngramToItsOwner(t *testing.T) {
	d, _ := releaseEngram(t, "dev", "engram 3.7.2\n")
	if u := Upgrade(context.Background(), d); u.Replaced != nil || len(u.Notes) != 1 {
		t.Fatalf("Upgrade = %+v", u)
	}
}
