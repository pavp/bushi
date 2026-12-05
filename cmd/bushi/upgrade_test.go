package main

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/engram"
	"github.com/pavp/bushi/internal/execrun"
	"github.com/pavp/bushi/internal/globalrecord"
	"github.com/pavp/bushi/internal/selfupdate"
)

// upgradeAt points the menu's upgrade at a release download of the given version, with GitHub's latest
// release answering status, and v1.4.0 for a redirect.
func upgradeAt(t *testing.T, version string, status int) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "/pavp/bushi/releases/tag/v1.4.0")
		w.WriteHeader(status)
	}))
	t.Cleanup(srv.Close)
	bin := filepath.Join(t.TempDir(), "bushi")
	prev := upgradeDeps
	t.Cleanup(func() { upgradeDeps = prev })
	upgradeDeps = func() selfupdate.Deps {
		return selfupdate.Deps{HTTP: srv.Client(), Run: execrun.Exec, Stream: execrun.Stream, LookPath: func(string) (string, error) { return "", os.ErrNotExist },
			Writable: selfupdate.Writable, Repo: srv.URL, Version: version, Resolved: bin, Stable: bin, GOOS: "linux", GOARCH: "amd64"}
	}
}

func lockIsFree(t *testing.T, recordDir string) {
	t.Helper()
	release, err := globalrecord.Lock(recordDir, 0)
	if err != nil {
		t.Fatalf("Upgrade left the global lock held: %v", err)
	}
	release()
}

func TestTheMenusUpgradeRefreshesEveryInstallWhenBushiIsCurrent(t *testing.T) {
	home := t.TempDir()
	t.Setenv(globalrecord.HomeEnv, home)
	a, _ := filepath.EvalSymlinks(t.TempDir())
	installIn(t, a)
	agent := filepath.Join(a, "agents", "bushi-writer.md")
	os.Remove(agent)
	prevShell := shellConfigDir
	shellConfigDir = ""
	t.Cleanup(func() { shellConfigDir = prevShell })
	upgradeAt(t, "1.4.0", http.StatusFound)
	seen, set := "", true
	upgradeEngram = func(string) engram.Upgraded {
		seen, set = os.LookupEnv("CLAUDE_CONFIG_DIR")
		return engram.Upgraded{From: "3.7.2", To: "3.8.0", Notes: []string{"tap lags"}}
	}
	t.Cleanup(func() { upgradeEngram = defaultUpgradeEngram })
	var out bytes.Buffer
	u, err := cliOps{}.Upgrade(&out)
	if err != nil || u.Handoff != nil || u.Reason != "" || u.From != "" {
		t.Fatalf("upgraded %+v, err %v; want a refresh, output:\n%s", u, err, out.String())
	}
	if !slices.Equal(u.Converged, []string{a}) || len(u.Failed) != 0 || u.EngramFrom != "3.7.2" || u.EngramTo != "3.8.0" || !slices.Equal(u.Notes, []string{"tap lags"}) {
		t.Errorf("upgraded %+v", u)
	}
	for _, w := range []string{"bushi 1.4.0 is the latest release", "upgraded engram 3.7.2 -> 3.8.0", "converged " + a} {
		if !strings.Contains(out.String(), w) {
			t.Errorf("output lacks %q:\n%s", w, out.String())
		}
	}
	if _, err := os.Stat(agent); err != nil {
		t.Errorf("agent not restored: %v", err)
	}
	if set {
		t.Errorf("the installs converged with CLAUDE_CONFIG_DIR=%q; want the shell's unset variable", seen)
	}
	if got := os.Getenv("CLAUDE_CONFIG_DIR"); got != a {
		t.Errorf("CLAUDE_CONFIG_DIR=%q after the upgrade; want the menu's %s back", got, a)
	}
	lockIsFree(t, home)
}

func TestTheMenusUpgradeSaysWhyItCannotReplaceAManualInstall(t *testing.T) {
	home := t.TempDir()
	t.Setenv(globalrecord.HomeEnv, home)
	upgradeAt(t, "dev", http.StatusFound)
	var out bytes.Buffer
	u, err := cliOps{}.Upgrade(&out)
	if err != nil || !strings.Contains(u.Reason, "development build (version dev)") || !strings.Contains(u.Command, "brew install pavp/tap/bushi") || len(u.Converged) != 0 {
		t.Fatalf("upgraded %+v, err %v, output:\n%s", u, err, out.String())
	}
	lockIsFree(t, home)
}

func TestTheMenusUpgradeFailsWithItsLastLine(t *testing.T) {
	home := t.TempDir()
	t.Setenv(globalrecord.HomeEnv, home)
	upgradeAt(t, "1.3.0", http.StatusInternalServerError)
	var out bytes.Buffer
	u, err := cliOps{}.Upgrade(&out)
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if err == nil || err.Error() != lines[len(lines)-1] || !strings.Contains(err.Error(), "could not verify the latest release") || u.Handoff != nil {
		t.Fatalf("upgraded %+v, err %v; want the last line of:\n%s", u, err, out.String())
	}
	lockIsFree(t, home)
}
