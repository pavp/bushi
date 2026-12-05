package selfupdate

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pavp/bushi/internal/execrun"
)

func releaseDeps(t *testing.T, version string, staged func(string) string) (Deps, string) {
	t.Helper()
	bin := []byte("bushi 1.4.0 binary")
	name := fmt.Sprintf("bushi_1.4.0_%s_%s.tar.gz", "linux", "amd64")
	arc := archive(t, "bushi", bin)
	srv := fakeGitHub(t, "v1.4.0", map[string][]byte{name: arc, "checksums.txt": []byte(fmt.Sprintf("%s  %s\n", sum(arc), name))}, http.StatusFound)
	target := filepath.Join(t.TempDir(), "bushi")
	os.WriteFile(target, []byte("old"), 0o755)
	f := &fakeRun{out: map[string]string{"version": staged(target)}}
	return Deps{HTTP: srv.Client(), Run: f.run, LookPath: noBrew, Writable: writable, Repo: srv.URL, Version: version,
		Resolved: target, Stable: target, GOOS: "linux", GOARCH: "amd64"}, target
}

func TestApplyReplacesARelease(t *testing.T) {
	d, target := releaseDeps(t, "1.3.0", func(string) string { return "bushi 1.4.0\n" })
	var out bytes.Buffer
	o := Apply(context.Background(), d, &out)
	if o.Code != ExitOK || !o.Replaced || o.To != "1.4.0" {
		t.Fatalf("outcome = %+v, output:\n%s", o, out.String())
	}
	if got, _ := os.ReadFile(target); string(got) != "bushi 1.4.0 binary" {
		t.Errorf("target = %q", got)
	}
}

func TestApplyKeepsTheOldBinaryWhenTheNewOneReportsAnotherVersion(t *testing.T) {
	d, target := releaseDeps(t, "1.3.0", func(string) string { return "bushi 1.3.9\n" })
	var out bytes.Buffer
	if o := Apply(context.Background(), d, &out); o.Code != ExitFailed || o.Replaced {
		t.Fatalf("outcome = %+v, output:\n%s", o, out.String())
	}
	if got, _ := os.ReadFile(target); string(got) != "old" {
		t.Errorf("target = %q, want old", got)
	}
}

func TestApplyDoesNotReplaceTheLatestRelease(t *testing.T) {
	d, target := releaseDeps(t, "1.4.0", func(string) string { return "bushi 1.4.0\n" })
	var out bytes.Buffer
	o := Apply(context.Background(), d, &out)
	if o.Code != ExitOK || o.Replaced || !strings.Contains(out.String(), "bushi 1.4.0 is the latest release") {
		t.Fatalf("outcome = %+v, output:\n%s", o, out.String())
	}
	if got, _ := os.ReadFile(target); string(got) != "old" {
		t.Errorf("target = %q, want untouched", got)
	}
}

func TestApplyPrintsTheCommandForAManualInstall(t *testing.T) {
	d, _ := releaseDeps(t, "dev", func(string) string { return "" })
	var out bytes.Buffer
	o := Apply(context.Background(), d, &out)
	if o.Code != ExitManual || o.Replaced {
		t.Fatalf("outcome = %+v, output:\n%s", o, out.String())
	}
	if !strings.Contains(o.Installed.Reason, "development build") || o.Installed.Command != installHint {
		t.Errorf("outcome %+v does not say why or how to upgrade by hand", o.Installed)
	}
}

func brewDeps(t *testing.T, after string, upgradeErr error) (Deps, *fakeRun) {
	srv := fakeGitHub(t, "v1.4.0", nil, http.StatusFound)
	f := &fakeRun{out: map[string]string{"version": after, "info --json=v2 " + Formula: `{"formulae":[{"versions":{"stable":"1.4.0"}}]}`},
		err: map[string]error{"upgrade " + Formula: upgradeErr}}
	return Deps{HTTP: srv.Client(), Run: f.run, Stream: f.stream, LookPath: func(string) (string, error) { return "/opt/homebrew/bin/brew", nil },
		Writable: writable, Repo: srv.URL, Version: "1.3.0", Resolved: "/opt/homebrew/Cellar/bushi/1.3.0/bin/bushi", Stable: "/opt/homebrew/bin/bushi"}, f
}

func TestApplyUpgradesWithBrewAndChecksTheVersionChanged(t *testing.T) {
	d, f := brewDeps(t, "bushi 1.4.0\n", nil)
	var out bytes.Buffer
	o := Apply(context.Background(), d, &out)
	if o.Code != ExitOK || !o.Replaced || o.To != "1.4.0" {
		t.Fatalf("outcome = %+v, output:\n%s", o, out.String())
	}
	var ran []string
	for _, c := range f.calls {
		ran = append(ran, strings.Join(c, " "))
	}
	if !strings.Contains(strings.Join(ran, "\n"), "/opt/homebrew/bin/brew upgrade "+Formula) || !strings.Contains(strings.Join(ran, "\n"), "/opt/homebrew/bin/bushi version") {
		t.Errorf("calls:\n%s", strings.Join(ran, "\n"))
	}
}

func TestApplyFailsWhenBrewLeavesTheSameVersion(t *testing.T) {
	d, _ := brewDeps(t, "bushi 1.3.0\n", nil)
	var out bytes.Buffer
	if o := Apply(context.Background(), d, &out); o.Code != ExitFailed || o.Replaced || !strings.Contains(out.String(), "still 1.3.0") {
		t.Fatalf("outcome = %+v, output:\n%s", o, out.String())
	}
	d, _ = brewDeps(t, "bushi 1.4.0\n", errors.New("brew upgrade: exit 1"))
	out.Reset()
	if o := Apply(context.Background(), d, &out); o.Code != ExitFailed || o.Replaced {
		t.Fatalf("brew failure: outcome = %+v, output:\n%s", o, out.String())
	}
}

func TestApplyDoesNotReplaceANewerRunningRelease(t *testing.T) {
	d, target := releaseDeps(t, "1.5.0", func(string) string { return "bushi 1.4.0\n" })
	var out bytes.Buffer
	o := Apply(context.Background(), d, &out)
	if o.Code != ExitOK || o.Replaced || !strings.Contains(out.String(), "bushi 1.5.0 is newer than the latest release 1.4.0") {
		t.Fatalf("outcome = %+v, output:\n%s", o, out.String())
	}
	if got, _ := os.ReadFile(target); string(got) != "old" {
		t.Errorf("target = %q, want untouched", got)
	}
}

func TestApplySkipsBrewWhenItsTargetIsNotNewer(t *testing.T) {
	d, f := brewDeps(t, "bushi 1.3.0\n", nil)
	f.out["info --json=v2 "+Formula] = `{"formulae":[{"versions":{"stable":"1.3.0"}}]}`
	var out bytes.Buffer
	o := Apply(context.Background(), d, &out)
	if o.Code != ExitOK || o.Replaced || !strings.Contains(out.String(), "brew offers 1.3.0, not newer than bushi 1.3.0; nothing to upgrade with brew yet") {
		t.Fatalf("outcome = %+v, output:\n%s", o, out.String())
	}
	for _, c := range f.calls {
		if strings.Join(c[1:], " ") == "upgrade "+Formula {
			t.Error("ran brew upgrade although brew offers nothing newer")
		}
	}
}

func staleTap(t *testing.T, afterUpdate string, updateErr error) (Deps, *fakeRun) {
	d, f := brewDeps(t, "bushi 1.4.0\n", nil)
	f.out["info --json=v2 "+Formula] = `{"formulae":[{"versions":{"stable":"1.3.0"}}]}`
	f.err["update"] = updateErr
	stream := d.Stream
	d.Stream = func(ctx context.Context, argv []string, to time.Duration, w io.Writer) (execrun.Result, error) {
		if strings.Join(argv[1:], " ") == "update" && updateErr == nil {
			f.out["info --json=v2 "+Formula] = `{"formulae":[{"versions":{"stable":"` + afterUpdate + `"}}]}`
		}
		return stream(ctx, argv, to, w)
	}
	return d, f
}

func ranBrew(f *fakeRun, args string) bool {
	for _, c := range f.calls {
		if strings.Join(c[1:], " ") == args {
			return true
		}
	}
	return false
}

func TestApplyUpdatesAStaleTapThenUpgrades(t *testing.T) {
	d, f := staleTap(t, "1.4.0", nil)
	var out bytes.Buffer
	o := Apply(context.Background(), d, &out)
	if o.Code != ExitOK || !o.Replaced || o.To != "1.4.0" || !ranBrew(f, "update") || !ranBrew(f, "upgrade "+Formula) {
		t.Fatalf("outcome = %+v, calls %v, output:\n%s", o, f.calls, out.String())
	}
	// The head line said the formula lags; the refresh that changed that must say so before the upgrade.
	if !strings.Contains(out.String(), "brew update refreshed the formula; brew now offers 1.4.0\n") {
		t.Errorf("output does not report the refresh:\n%s", out.String())
	}
}

func TestApplyStreamsBrewUpdateAndUpgradeButNotBrewInfo(t *testing.T) {
	d, f := staleTap(t, "1.4.0", nil)
	f.out["update"], f.out["upgrade "+Formula] = "Updated 1 tap (pavp/tap).\n", "==> Pouring bushi--1.4.0.bottle.tar.gz\n"
	var out bytes.Buffer
	if o := Apply(context.Background(), d, &out); !o.Replaced {
		t.Fatalf("outcome = %+v, output:\n%s", o, out.String())
	}
	if strings.Join(f.streamed, ",") != "update,upgrade "+Formula {
		t.Errorf("streamed %q, want brew update and brew upgrade only", f.streamed)
	}
	for _, w := range []string{"Updated 1 tap (pavp/tap).\n", "==> Pouring bushi--1.4.0.bottle.tar.gz\nreplaced bushi 1.3.0 with 1.4.0\n"} {
		if !strings.Contains(out.String(), w) {
			t.Errorf("output lacks %q:\n%s", w, out.String())
		}
	}
	if strings.Contains(out.String(), "formulae") {
		t.Errorf("brew info reached the output:\n%s", out.String())
	}
}

func TestApplyKeepsTheStaleMessageWhenTheTapStaysBehind(t *testing.T) {
	d, f := staleTap(t, "1.3.0", nil)
	var out bytes.Buffer
	o := Apply(context.Background(), d, &out)
	if o.Code != ExitOK || o.Replaced || ranBrew(f, "upgrade "+Formula) || !strings.Contains(out.String(), "nothing to upgrade with brew yet") {
		t.Fatalf("outcome = %+v, calls %v, output:\n%s", o, f.calls, out.String())
	}
}

func TestApplyFailsWhenTheTapUpdateFails(t *testing.T) {
	d, f := staleTap(t, "", errors.New("brew update: exit 1"))
	var out bytes.Buffer
	o := Apply(context.Background(), d, &out)
	if o.Code != ExitFailed || o.Replaced || ranBrew(f, "upgrade "+Formula) ||
		!strings.Contains(out.String(), "brew update failed") || strings.Contains(out.String(), "nothing to upgrade") {
		t.Fatalf("outcome = %+v, calls %v, output:\n%s", o, f.calls, out.String())
	}
}

func TestApplyDoesNotUpdateTheTapWhenBrewOffersTheRelease(t *testing.T) {
	d, f := brewDeps(t, "bushi 1.4.0\n", nil)
	Apply(context.Background(), d, &bytes.Buffer{})
	if ranBrew(f, "update") {
		t.Errorf("ran brew update although the tap was current; calls %v", f.calls)
	}
}

func TestApplyDoesNotUpdateTheTapWhenBushiIsTheLatest(t *testing.T) {
	d, f := brewDeps(t, "bushi 1.4.0\n", nil)
	d.Version, d.Resolved = "1.4.0", "/opt/homebrew/Cellar/bushi/1.4.0/bin/bushi"
	var out bytes.Buffer
	o := Apply(context.Background(), d, &out)
	if o.Code != ExitOK || o.Replaced || ranBrew(f, "update") || ranBrew(f, "upgrade "+Formula) {
		t.Fatalf("outcome = %+v, calls %v, output:\n%s", o, f.calls, out.String())
	}
}
