package doctor

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/pavp/bushi/internal/check"
	"github.com/pavp/bushi/internal/taskdoc"
)

func TestDoctorComparesTheDefaultBranchWithOrigins(t *testing.T) {
	repo := pendingRepo(t)
	saved := taskdoc.RemoteDefaultBranch
	t.Cleanup(func() { taskdoc.RemoteDefaultBranch = saved })
	calls, answer, fails := 0, "", error(nil)
	taskdoc.RemoteDefaultBranch = func(string, time.Duration) (string, error) { calls++; return answer, fails }
	found := func(ask bool) []check.Finding {
		t.Helper()
		r, err := Run(Options{Adapter: claudeAdapter(t.TempDir()), BushiPath: "/opt/bin/bushi", Dir: repo, AskOrigin: ask})
		if err != nil {
			t.Fatal(err)
		}
		var fs []check.Finding
		for _, f := range r.Findings {
			if f.ID == "default-branch" {
				fs = append(fs, f)
			}
		}
		return fs
	}
	if fs := found(true); len(fs) != 0 || calls != 0 {
		t.Errorf("without origin: %+v after %d calls", fs, calls)
	}
	gitRun(t, repo, "remote", "add", "origin", t.TempDir())
	if fs := found(false); len(fs) != 0 || calls != 0 {
		t.Errorf("offline: %+v after %d calls", fs, calls)
	}
	for _, c := range []struct {
		answer string
		err    error
		level  check.Level
		says   string
	}{
		{"trunk", nil, check.Warn, "trunk"},
		{"main", nil, check.OK, "main"},
		{"", errors.New("no route"), check.OK, "not checked"},
	} {
		answer, fails = c.answer, c.err
		fs := found(true)
		if len(fs) != 1 || fs[0].Level != c.level || !strings.Contains(fs[0].Message, c.says) || (c.level == check.Warn) != strings.Contains(fs[0].Remedy, "git remote set-head origin -a") {
			t.Errorf("origin answers %q, %v: %+v", c.answer, c.err, fs)
		}
	}
}
