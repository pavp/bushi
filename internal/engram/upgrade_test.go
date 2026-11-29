package engram

import (
	"context"
	"errors"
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
	fresh      string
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

func upgradeDeps(link string, w *brewWorld) Deps {
	return Deps{Run: w.run, LookPath: func(string) (string, error) { return link, nil }, PathEnv: filepath.Dir(link)}
}

func TestUpgradeBrewEngramToBrewsTarget(t *testing.T) {
	link, _ := brewEngram(t)
	w := &brewWorld{version: "1.0.0", target: "1.2.0", after: "1.2.0"}
	u := Upgrade(context.Background(), upgradeDeps(link, w), "")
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
	if u := Upgrade(context.Background(), upgradeDeps(link, w), ""); w.upgraded || u.To != "1.2.0" || !u.Current {
		t.Errorf("Upgrade = %+v, upgraded %v", u, w.upgraded)
	}
}

func TestUpgradeWarnsWhenBrewLeavesEngramBelowItsTarget(t *testing.T) {
	link, _ := brewEngram(t)
	w := &brewWorld{version: "1.0.0", target: "1.2.0", after: "1.0.0"}
	u := Upgrade(context.Background(), upgradeDeps(link, w), "")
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
	u := Upgrade(context.Background(), upgradeDeps(path, w), "")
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
	d := upgradeDeps(link, w)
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

func TestUpgradeUpdatesAStaleTapBeforeJudgingEngramCurrent(t *testing.T) {
	link, _ := brewEngram(t)
	w := &brewWorld{version: "1.2.0", target: "1.2.0", fresh: "1.3.0", after: "1.3.0"}
	u := Upgrade(context.Background(), upgradeDeps(link, w), "")
	if !w.upgraded || u.To != "1.3.0" || !u.Current || len(u.Notes) != 0 {
		t.Errorf("Upgrade = %+v, calls %v", u, w.calls)
	}
}

func TestUpgradeKeepsEngramCurrentWhenTheTapHasNothingNewer(t *testing.T) {
	link, _ := brewEngram(t)
	w := &brewWorld{version: "1.2.0", target: "1.2.0"}
	if u := Upgrade(context.Background(), upgradeDeps(link, w), ""); w.upgraded || !u.Current || len(u.Notes) != 0 {
		t.Errorf("Upgrade = %+v, calls %v", u, w.calls)
	}
}

func TestUpgradeWarnsWhenTheTapUpdateFails(t *testing.T) {
	link, _ := brewEngram(t)
	w := &brewWorld{version: "1.2.0", target: "1.2.0", updateFail: true}
	u := Upgrade(context.Background(), upgradeDeps(link, w), "")
	if w.upgraded || len(u.Notes) != 1 || !strings.Contains(u.Notes[0], "brew update failed") {
		t.Errorf("Upgrade = %+v, calls %v", u, w.calls)
	}
}
