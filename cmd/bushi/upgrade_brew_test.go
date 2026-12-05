package main

import (
	"bytes"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/pavp/bushi/internal/engram"
	"github.com/pavp/bushi/internal/execrun"
	"github.com/pavp/bushi/internal/globalrecord"
	"github.com/pavp/bushi/internal/ops"
	"github.com/pavp/bushi/internal/selfupdate"
	"github.com/pavp/bushi/internal/tui"
)

// fakeBrew fails brew upgrade with coloured, carriage-return and interleaved stdout/stderr output,
// unless FAKE_BREW_OK is set.
const fakeBrew = `#!/bin/sh
case "$1" in
info) echo '{"formulae":[{"versions":{"stable":"1.4.0"}}]}';;
update) echo "Already up-to-date.";;
upgrade)
  if [ -n "$FAKE_BREW_OK" ]; then echo "==> Pouring bushi--1.4.0"; exit 0; fi
  printf '\033[34m==>\033[0m \033[1mUpgrading pavp/tap/bushi\033[0m\n'
  printf 'progress  10%%\rprogress  50%%\rprogress 100%%\r\n'
  echo "warn-on-stderr" >&2
  i=0; while [ $i -lt 300 ]; do echo "out $i"; echo "err $i" >&2; i=$((i+1)); done
  echo "Error: bushi: SHA256 mismatch" >&2
  exit 1;;
esac
`

// brewInstall lays out a Homebrew Cellar install of bushi 1.3.0 run by fakeBrew, with the release
// server answering status, and points upgradeDeps at it as the given version.
func brewInstall(t *testing.T, version string, status int) (stable string) {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Location", "/pavp/bushi/releases/tag/v1.4.0")
		w.WriteHeader(status)
	}))
	t.Cleanup(srv.Close)
	root, _ := filepath.EvalSymlinks(t.TempDir())
	os.MkdirAll(filepath.Join(root, "bin"), 0o755)
	os.MkdirAll(filepath.Join(root, "Cellar/bushi/1.3.0/bin"), 0o755)
	os.WriteFile(filepath.Join(root, "bin/brew"), []byte(fakeBrew), 0o755)
	resolved := filepath.Join(root, "Cellar/bushi/1.3.0/bin/bushi")
	os.WriteFile(resolved, []byte("old binary"), 0o755)
	stable = filepath.Join(root, "bin/bushi")
	os.Symlink(resolved, stable)
	prev := upgradeDeps
	t.Cleanup(func() { upgradeDeps = prev })
	upgradeDeps = func() selfupdate.Deps {
		return selfupdate.Deps{HTTP: srv.Client(), Run: execrun.Exec, Stream: execrun.Stream, LookPath: func(string) (string, error) { return "", os.ErrNotExist },
			Writable: selfupdate.Writable, Repo: srv.URL, Version: version, Resolved: resolved, Stable: stable, GOOS: "darwin", GOARCH: "arm64"}
	}
	return stable
}

func TestBushiUpgradeKeepsBrewOutputBufferedOnABrewFailure(t *testing.T) {
	home := t.TempDir()
	t.Setenv(globalrecord.HomeEnv, home)
	stable := brewInstall(t, "1.3.0", http.StatusFound)
	var stdout, stderr bytes.Buffer
	code := runUpgradeApply(&stdout, &stderr)
	s := stdout.String()
	if code != selfupdate.ExitFailed || stderr.Len() != 0 {
		t.Errorf("exit %d, stderr %q", code, stderr.String())
	}
	if strings.Contains(s, "==> Upgrading") {
		t.Errorf("brew output streamed to stdout:\n%s", s)
	}
	// Only the error's stderr tail reaches stdout, as when brew's output was buffered.
	lines := strings.Split(strings.TrimSuffix(s, "\n"), "\n")
	if len(lines) > 40 || !strings.HasPrefix(lines[0], "bushi 1.3.0 (brew at ") ||
		!strings.HasPrefix(lines[1], "bushi upgrade failed: "+filepath.Dir(stable)+"/brew upgrade pavp/tap/bushi: exit 1: ") ||
		lines[len(lines)-1] != "Error: bushi: SHA256 mismatch" {
		t.Errorf("%d stdout lines:\n%s", len(lines), s)
	}
	if b, _ := os.ReadFile(stable); string(b) != "old binary" {
		t.Errorf("binary changed: %q", b)
	}
	lockIsFree(t, home)
}

func TestTheMenusUpgradeStreamsCleanBrewOutputAndFailsWithItsLastLine(t *testing.T) {
	home := t.TempDir()
	t.Setenv(globalrecord.HomeEnv, home)
	stable := brewInstall(t, "1.3.0", http.StatusFound)
	var out bytes.Buffer
	u, err := cliOps{}.Upgrade(&out)
	s := out.String()
	if err == nil || u.Handoff != nil {
		t.Fatalf("u %+v err %v", u, err)
	}
	if err.Error() != "Error: bushi: SHA256 mismatch" {
		t.Errorf("error is not the last line: %q", err.Error())
	}
	if strings.ContainsAny(s, "\r\x1b") {
		t.Errorf("output keeps CR or ANSI: %q", s)
	}
	for _, w := range []string{"==> Upgrading pavp/tap/bushi\n", "\nprogress 100%\n", "warn-on-stderr\n", "bushi upgrade failed: "} {
		if !strings.Contains(s, w) {
			t.Errorf("output lacks %q", w)
		}
	}
	streamed := s[:strings.Index(s, "bushi upgrade failed: ")]
	for i := 0; i < 300; i++ {
		for _, p := range []string{"out", "err"} {
			if n := strings.Count(streamed, "\n"+p+" "+strconv.Itoa(i)+"\n"); n != 1 {
				t.Errorf("%s %d appears %d times", p, i, n)
			}
		}
	}
	if b, _ := os.ReadFile(stable); string(b) != "old binary" {
		t.Errorf("binary changed")
	}
	lockIsFree(t, home)
}

func TestTheMenusUpgradeFailsWhileAnotherProcessHoldsTheLock(t *testing.T) {
	home := t.TempDir()
	t.Setenv(globalrecord.HomeEnv, home)
	brewInstall(t, "1.3.0", http.StatusFound)
	release, err := globalrecord.Lock(home, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if _, err := (cliOps{}).Upgrade(&bytes.Buffer{}); err == nil {
		t.Error("upgrade ran while another process held the lock")
	}
}

func TestTheMenusUpgradeHoldsTheLockUntilTheHandoffWhenReplaced(t *testing.T) {
	home := t.TempDir()
	t.Setenv(globalrecord.HomeEnv, home)
	t.Setenv("FAKE_BREW_OK", "1")
	stable := brewInstall(t, "1.3.0", http.StatusFound)
	os.Remove(stable)
	os.WriteFile(stable, []byte("#!/bin/sh\necho bushi 1.4.0\n"), 0o755)
	prev := execUpgraded
	t.Cleanup(func() { execUpgraded = prev })
	var gotLock *os.File
	var gotPath, gotFrom string
	gotMenu := false
	execUpgraded = func(p string, l *os.File, f string, menu bool) error {
		gotPath, gotLock, gotFrom, gotMenu = p, l, f, menu
		return os.ErrPermission
	}
	var out bytes.Buffer
	u, err := cliOps{}.Upgrade(&out)
	if err != nil || u.Handoff == nil || u.From != "1.3.0" || u.To != "1.4.0" {
		t.Fatalf("u %+v err %v out:\n%s", u, err, out.String())
	}
	if !strings.Contains(out.String(), "==> Pouring bushi--1.4.0") {
		t.Errorf("brew upgrade output not streamed:\n%s", out.String())
	}
	if r, err := globalrecord.Lock(home, 0); err == nil {
		r()
		t.Fatal("lock released before the handoff")
	}
	herr := u.Handoff()
	if gotLock == nil || gotPath != stable || gotFrom != "1.3.0" || !gotMenu {
		t.Errorf("handoff got path %q lock %v from %q menu %v", gotPath, gotLock, gotFrom, gotMenu)
	}
	if herr == nil || herr.Error() != "bushi 1.4.0 is installed, but it could not start (permission denied); run bushi upgrade again" {
		t.Errorf("handoff err %v", herr)
	}
	lockIsFree(t, home)
}

type upgradingOps struct{ *fakeOps }

func (upgradingOps) Status() (ops.Status, error) {
	return ops.Status{ConfigDir: "/c", Version: "1.3.0"}, nil
}
func (upgradingOps) Upgrade(out io.Writer) (ops.Upgraded, error) { return cliOps{}.Upgrade(out) }

func TestTheMenusUpgradeEndsOnTheResult(t *testing.T) {
	for _, c := range []struct {
		name, version string
		want          []string
	}{
		{"brewfail", "1.3.0", []string{"✗ Upgrade failed: Error: bushi: SHA256 mismatch", "bushi stays at 1.3.0."}},
		{"manual", "dev", []string{"● Bushi cannot upgrade this install: this is a development build (version dev)", "Run: brew install pavp/tap/bushi"}},
		{"current", "1.4.0", []string{"✓ Installs refreshed in"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv(globalrecord.HomeEnv, home)
			upgradeEngram = func(string) engram.Upgraded { return engram.Upgraded{} }
			t.Cleanup(func() { upgradeEngram = defaultUpgradeEngram })
			brewInstall(t, c.version, http.StatusFound)
			var m tea.Model = tui.New(upgradingOps{&fakeOps{}})
			var cmd tea.Cmd
			for _, k := range []tea.KeyPressMsg{{Code: tea.KeyDown}, {Code: tea.KeyEnter}, {Code: tea.KeyEnter}} {
				m, cmd = m.Update(k)
			}
			for i := 0; cmd != nil && i < 2000; i++ {
				msg := cmd()
				if _, ok := msg.(tea.QuitMsg); ok {
					break
				}
				if batch, ok := msg.(tea.BatchMsg); ok {
					msg = batch[0]()
				}
				m, cmd = m.Update(msg)
			}
			v := ansi.Strip(m.View().Content)
			for _, w := range c.want {
				if !strings.Contains(v, w) {
					t.Errorf("view lacks %q:\n%s", w, v)
				}
			}
			if tm := m.(tui.Model); tm.Handoff() != nil {
				t.Error("handoff set")
			}
			lockIsFree(t, home)
		})
	}
}
