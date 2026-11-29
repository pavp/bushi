package engram

import (
	"context"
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
)

// brewEngram lays out <prefix>/Cellar/engram/<v>/bin/engram linked from <prefix>/bin/engram, with brew beside it.
func brewEngram(t *testing.T) (link, prefix string) {
	t.Helper()
	prefix = t.TempDir()
	real := filepath.Join(prefix, "Cellar", "engram", "1.0.0", "bin", "engram")
	link = filepath.Join(prefix, "bin", "engram")
	os.MkdirAll(filepath.Dir(real), 0o755)
	os.MkdirAll(filepath.Dir(link), 0o755)
	os.WriteFile(real, []byte("#!/bin/sh\n"), 0o755)
	os.WriteFile(filepath.Join(prefix, "bin", "brew"), []byte("#!/bin/sh\n"), 0o755)
	os.Symlink(real, link)
	return link, prefix
}

// brewWorld answers engram version, brew info and brew upgrade; upgrade moves engram to after.
type brewWorld struct {
	version, target, after string
	// fresh is the target once brew update has run; empty keeps target.
	fresh string
	// release is the tag GitHub reports as engram's latest; empty answers 404.
	release    string
	updateFail bool
	upgraded   bool
	calls      []string
}

func (w *brewWorld) run(_ context.Context, argv []string, _ time.Duration) (execrun.Result, error) {
	w.calls = append(w.calls, strings.Join(argv[1:], " "))
	switch {
	case len(argv) == 2 && argv[1] == "version":
		return execrun.Result{Stdout: []byte("engram " + w.version + "\n")}, nil
	case len(argv) > 2 && argv[1] == "info":
		return execrun.Result{Stdout: []byte(`{"formulae":[{"versions":{"stable":"` + w.target + `"}}]}`)}, nil
	case len(argv) == 2 && argv[1] == "update":
		if w.updateFail {
			return execrun.Result{}, errors.New("brew update: exit 1")
		}
		if w.fresh != "" {
			w.target = w.fresh
		}
	case len(argv) > 2 && argv[1] == "upgrade":
		w.upgraded, w.version = true, w.after
	}
	return execrun.Result{}, nil
}

func upgradeDeps(t *testing.T, link string, w *brewWorld) Deps {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		if w.release == "" {
			http.NotFound(rw, nil)
			return
		}
		fmt.Fprintf(rw, `{"tag_name":%q,"assets":[]}`, w.release)
	}))
	t.Cleanup(srv.Close)
	return Deps{Run: w.run, LookPath: func(string) (string, error) { return link, nil }, PathEnv: filepath.Dir(link),
		HTTP: srv.Client(), ReleaseURL: srv.URL, GOOS: "darwin", GOARCH: "arm64"}
}

func ranUpdate(w *brewWorld) bool {
	for _, c := range w.calls {
		if c == "update" {
			return true
		}
	}
	return false
}

func TestUpgradeBrewEngramToBrewsTarget(t *testing.T) {
	link, _ := brewEngram(t)
	w := &brewWorld{version: "1.0.0", target: "1.2.0", after: "1.2.0"}
	u := Upgrade(context.Background(), upgradeDeps(t, link, w), "")
	if !w.upgraded || u.From != "1.0.0" || u.To != "1.2.0" || len(u.Notes) != 0 {
		t.Errorf("Upgrade = %+v, calls %v", u, w.calls)
	}
	if !strings.Contains(strings.Join(w.calls, "\n"), "upgrade "+Formula) {
		t.Errorf("calls = %v", w.calls)
	}
}

func TestUpgradeSkipsBrewWhenEngramIsAtTheTarget(t *testing.T) {
	link, _ := brewEngram(t)
	w := &brewWorld{version: "1.2.0", target: "1.2.0"}
	if u := Upgrade(context.Background(), upgradeDeps(t, link, w), ""); w.upgraded || u.To != "1.2.0" || !u.Current {
		t.Errorf("Upgrade = %+v, upgraded %v", u, w.upgraded)
	}
}

func TestUpgradeWarnsWhenBrewLeavesEngramBelowItsTarget(t *testing.T) {
	link, _ := brewEngram(t)
	w := &brewWorld{version: "1.0.0", target: "1.2.0", after: "1.0.0"}
	u := Upgrade(context.Background(), upgradeDeps(t, link, w), "")
	if len(u.Notes) != 1 || !strings.Contains(u.Notes[0], "still 1.0.0") || !strings.Contains(u.Notes[0], "pinned") {
		t.Errorf("Upgrade = %+v", u)
	}
}

func TestUpgradePrintsTheCommandForAnEngramBushiCannotUpgrade(t *testing.T) {
	path := filepath.Join(t.TempDir(), "engram")
	if err := os.Symlink("/bin/sh", path); err != nil {
		t.Fatal(err)
	}
	w := &brewWorld{version: "1.0.0"}
	u := Upgrade(context.Background(), upgradeDeps(t, path, w), "")
	shim, _ := filepath.EvalSymlinks("/bin/sh")
	if w.upgraded || len(u.Notes) != 1 || !strings.Contains(u.Notes[0], shim) {
		t.Errorf("Upgrade = %+v", u)
	}
}

func TestUpgradeWarnsAboutShadowedEngrams(t *testing.T) {
	link, _ := brewEngram(t)
	other := t.TempDir()
	os.WriteFile(filepath.Join(other, "engram"), []byte("#!/bin/sh\n"), 0o755)
	w := &brewWorld{version: "1.2.0", target: "1.2.0"}
	d := upgradeDeps(t, link, w)
	d.PathEnv = filepath.Dir(link) + string(os.PathListSeparator) + other
	u := Upgrade(context.Background(), d, "")
	if len(u.Notes) != 1 || !strings.Contains(u.Notes[0], filepath.Join(other, "engram")) || !strings.Contains(u.Notes[0], "shadowed") {
		t.Errorf("Upgrade = %+v", u)
	}
}

func TestUpgradeDoesNothingWithoutEngram(t *testing.T) {
	w := &brewWorld{}
	d := Deps{Run: w.run, LookPath: func(string) (string, error) { return "", os.ErrNotExist }}
	if u := Upgrade(context.Background(), d, ""); u.From != "" || len(u.Notes) != 0 || len(w.calls) != 0 {
		t.Errorf("Upgrade = %+v, calls %v", u, w.calls)
	}
}

func TestUpgradeUpdatesAStaleTapWhenGitHubHasANewerEngram(t *testing.T) {
	link, _ := brewEngram(t)
	w := &brewWorld{version: "1.2.0", target: "1.2.0", fresh: "1.3.0", after: "1.3.0", release: "v1.3.0"}
	u := Upgrade(context.Background(), upgradeDeps(t, link, w), "")
	if !ranUpdate(w) || !w.upgraded || u.To != "1.3.0" || !u.Current || len(u.Notes) != 0 {
		t.Errorf("Upgrade = %+v, calls %v", u, w.calls)
	}
}

func TestUpgradeNotesATapThatStillLagsGitHub(t *testing.T) {
	link, _ := brewEngram(t)
	w := &brewWorld{version: "1.2.0", target: "1.2.0", release: "v1.3.0"}
	u := Upgrade(context.Background(), upgradeDeps(t, link, w), "")
	if !ranUpdate(w) || w.upgraded || !u.Current || u.To != "1.2.0" || len(u.Notes) != 1 ||
		!strings.Contains(u.Notes[0], "GitHub has engram 1.3.0") || !strings.Contains(u.Notes[0], "brew still offers 1.2.0") {
		t.Errorf("Upgrade = %+v, calls %v", u, w.calls)
	}
}

func TestUpgradeSkipsBrewUpdateWhenGitHubHasNothingNewer(t *testing.T) {
	link, _ := brewEngram(t)
	w := &brewWorld{version: "1.2.0", target: "1.2.0", fresh: "1.3.0", release: "v1.2.0"}
	u := Upgrade(context.Background(), upgradeDeps(t, link, w), "")
	if ranUpdate(w) || w.upgraded || !u.Current || u.To != "1.2.0" || len(u.Notes) != 0 {
		t.Errorf("Upgrade = %+v, calls %v", u, w.calls)
	}
}

func TestUpgradeReportsEngramCurrentWithoutAReleaseSignal(t *testing.T) {
	for name, tweak := range map[string]func(*brewWorld, *Deps){
		"GitHub unreachable": func(w *brewWorld, _ *Deps) { w.release = "" },
		"unparseable tag":    func(w *brewWorld, _ *Deps) { w.release = "nightly" },
		"unsupported GOOS":   func(_ *brewWorld, d *Deps) { d.GOOS = "windows" },
	} {
		t.Run(name, func(t *testing.T) {
			link, _ := brewEngram(t)
			w := &brewWorld{version: "1.2.0", target: "1.2.0", fresh: "1.3.0", updateFail: true, release: "v1.3.0"}
			d := upgradeDeps(t, link, w)
			tweak(w, &d)
			u := Upgrade(context.Background(), d, "")
			if ranUpdate(w) || w.upgraded || !u.Current || u.To != "1.2.0" || len(u.Notes) != 0 {
				t.Errorf("Upgrade = %+v, calls %v", u, w.calls)
			}
		})
	}
}

func TestUpgradeWarnsWhenTheTapUpdateFails(t *testing.T) {
	link, _ := brewEngram(t)
	w := &brewWorld{version: "1.2.0", target: "1.2.0", updateFail: true, release: "v1.3.0"}
	u := Upgrade(context.Background(), upgradeDeps(t, link, w), "")
	if w.upgraded || u.Current || len(u.Notes) != 1 || !strings.Contains(u.Notes[0], "brew update failed") {
		t.Errorf("Upgrade = %+v, calls %v", u, w.calls)
	}
}

func TestUpgradeTreatsASlowGitHubAnswerAsNoSignal(t *testing.T) {
	old := releaseCheckTimeout
	releaseCheckTimeout = 50 * time.Millisecond
	t.Cleanup(func() { releaseCheckTimeout = old })
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(time.Second):
			fmt.Fprint(rw, `{"tag_name":"v1.3.0","assets":[]}`)
		}
	}))
	t.Cleanup(srv.Close)
	link, _ := brewEngram(t)
	w := &brewWorld{version: "1.2.0", target: "1.2.0", fresh: "1.3.0", after: "1.3.0"}
	d := upgradeDeps(t, link, w)
	d.HTTP, d.ReleaseURL = srv.Client(), srv.URL
	u := Upgrade(context.Background(), d, "")
	if ranUpdate(w) || w.upgraded || !u.Current || u.To != "1.2.0" || len(u.Notes) != 0 {
		t.Errorf("Upgrade = %+v, calls %v", u, w.calls)
	}
}

func TestUpgradeDoesNotUpdateTheTapWhenEngramIsBehindBrew(t *testing.T) {
	link, _ := brewEngram(t)
	w := &brewWorld{version: "1.0.0", target: "1.2.0", after: "1.2.0", release: "v9.0.0"}
	u := Upgrade(context.Background(), upgradeDeps(t, link, w), "")
	if ranUpdate(w) || !w.upgraded || u.To != "1.2.0" {
		t.Errorf("Upgrade = %+v, calls %v", u, w.calls)
	}
}
