package size

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestObserveSaysWhenACommitLandedAndWhenHeadMovedOtherwise(t *testing.T) {
	dir, git := repo(t)
	base := git("rev-parse", "--short", "HEAD")
	d := []byte(strings.ReplaceAll(string(doc("400", "1 a T1 BASE 10-20")), "BASE", base))
	commit := func(name string, n int) {
		writeFile(t, dir, name, lines(n))
		git("add", "-A")
		git("commit", "-q", "-m", name)
	}
	observe := func() (Report, bool) {
		t.Helper()
		r, ok, err := Observe(dir, d, "feat/x")
		if err != nil {
			t.Fatal(err)
		}
		return r, ok
	}
	commit("a.go", 5)
	if _, ok := observe(); ok {
		t.Error("the first observation has no previous HEAD, so no commit is seen landing")
	}
	commit("b.go", 30)
	r, ok := observe()
	if !ok || !r.Landed || r.New || r.Slice != 1 || r.Name != "a" || r.Lines != 35 || r.Forecast != "10-20" || r.Budget != 400 {
		t.Errorf("after a commit: %+v, %v", r, ok)
	}
	if f, over := r.OverForecast(); !over || f < 1.74 || f > 1.76 {
		t.Errorf("OverForecast = %v, %v; want 1.75", f, over)
	}
	git("commit", "-q", "--amend", "-m", "again")
	if r, ok := observe(); ok {
		t.Errorf("an amend reported: %+v", r)
	}
	commit("c.go", 1)
	observe()
	git("reset", "-q", "--hard", "HEAD~1")
	if r, ok := observe(); ok {
		t.Errorf("a reset reported: %+v", r)
	}
	git("switch", "-q", "main")
	if r, ok := observe(); ok {
		t.Errorf("a checkout reported: %+v", r)
	}
}

func TestObserveReportsTheFirstCommitOnABranchCreatedAtTheSameTip(t *testing.T) {
	dir, git := repo(t)
	base := git("rev-parse", "--short", "HEAD")
	d := []byte(strings.ReplaceAll(string(doc("400", "1 a T1 BASE")), "BASE", base))
	observe := func(branch string) bool {
		t.Helper()
		_, ok, err := Observe(dir, d, branch)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	observe("feat/x")
	git("switch", "-q", "-c", "feat/y")
	if observe("feat/y") {
		t.Error("creating a branch at the same tip reported")
	}
	writeFile(t, dir, "a.go", lines(5))
	git("add", "-A")
	git("commit", "-q", "-m", "a")
	if !observe("feat/y") {
		t.Error("the first commit on the new branch was not reported")
	}
}

func TestOverForecastNeedsAForecastAndMeasuresPastItsHighEnd(t *testing.T) {
	for _, tt := range []struct {
		forecast string
		lines    int
		want     bool
	}{{"", 99, false}, {"10-20", 20, false}, {"10-20", 21, true}, {"bad", 99, false}} {
		if _, got := (Report{Forecast: tt.forecast, Lines: tt.lines}).OverForecast(); got != tt.want {
			t.Errorf("OverForecast(%q, %d) = %v, want %v", tt.forecast, tt.lines, got, tt.want)
		}
	}
}

func TestObserveReportsACherryPickAndNothingWithoutAReflog(t *testing.T) {
	dir, git := repo(t)
	base := git("rev-parse", "--short", "HEAD")
	d := []byte(strings.ReplaceAll(string(doc("400", "1 a T1 BASE")), "BASE", base))
	observe := func() bool {
		t.Helper()
		_, ok, err := Observe(dir, d, "feat/x")
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	git("switch", "-q", "-c", "side")
	writeFile(t, dir, "s.go", lines(4))
	git("add", "-A")
	git("commit", "-q", "-m", "s")
	git("switch", "-q", "main")
	observe()
	git("cherry-pick", "side")
	if !observe() {
		t.Error("a cherry-pick was not reported")
	}
	git("reset", "-q", "--hard", "HEAD~1")
	observe()
	git("config", "core.logAllRefUpdates", "false")
	if err := os.RemoveAll(filepath.Join(dir, ".git", "logs")); err != nil {
		t.Fatal(err)
	}
	git("reset", "-q", "--hard", "ORIG_HEAD")
	if observe() {
		t.Error("a move with no reflog was reported")
	}
}
