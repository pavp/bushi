package claude

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/risk"
)

const markedCommit = `git commit -m "feat: a" -m "Risk: item 2 (guard)"`

func pendingIn(t *testing.T, repo string) []risk.Pending {
	t.Helper()
	p, err := risk.LoadPending(risk.PendingPath(filepath.Join(repo, ".git")))
	if err != nil {
		t.Fatal(err)
	}
	return p
}

func headOf(t *testing.T, repo string) string {
	t.Helper()
	h, err := gitOutput(repo, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func TestTheEchoedRiskOfACommitIsKeptPending(t *testing.T) {
	for _, c := range []struct {
		cmd   string
		items []int
	}{
		{`echo "Risk: item 2 (guard)" && ` + markedCommit, []int{2}},
		{markedCommit + `; echo "Risk: none"`, nil},
		{`echo "Risk: item 2 (guard)"; echo "Risk: item 6 (no test)"; ` + markedCommit, []int{2, 6}},
		{`echo -n Risk: item 5 && ` + markedCommit, []int{5}},
	} {
		repo := identityRepo(t)
		if got := runPreToolUseBash(t, repo, c.cmd, ""); got != "" {
			t.Fatalf("%s: %q", c.cmd, got)
		}
		p := pendingIn(t, repo)
		if len(p) != 1 || p[0].Parent != headOf(t, repo) || p[0].Commits != 1 || !slices.Equal(p[0].Items, c.items) {
			t.Errorf("%s: pending %+v", c.cmd, p)
		}
	}
}

func TestEveryCommitOfACommandCountsTowardsItsPendingRisk(t *testing.T) {
	repo := identityRepo(t)
	cmd := `echo "Risk: item 2 (guard)" && ` + markedCommit + ` && ` + markedCommit
	if got := runPreToolUseBash(t, repo, cmd, ""); got != "" {
		t.Fatalf("%q", got)
	}
	if p := pendingIn(t, repo); len(p) != 1 || p[0].Commits != 2 {
		t.Errorf("pending %+v", p)
	}
}

func TestNothingIsPendingWithoutAMarkerOrACommitThatRuns(t *testing.T) {
	for _, cmd := range []string{
		markedCommit,
		`echo "Risk: item 2 (guard)" && git status`,
		`echo "Risk: item 2 (guard)" && git commit -m "bad subject" -m "Risk: item 2 (guard)"`,
		`echo "deploying" && ` + markedCommit,
	} {
		repo := identityRepo(t)
		runPreToolUseBash(t, repo, cmd, "")
		if _, err := os.Stat(risk.PendingPath(filepath.Join(repo, ".git"))); err == nil {
			t.Errorf("%s: a pending file was written", cmd)
		}
	}
}

func TestAScratchCommitLeavesNothingPending(t *testing.T) {
	session, scratch := scratchPair(t)
	runPreToolUseBash(t, session, "cd "+scratch+` && echo "Risk: none" && git commit -qm 1`, "")
	if _, err := os.Stat(risk.PendingPath(filepath.Join(scratch, ".git"))); err == nil {
		t.Error("a scratch commit left a pending file")
	}
}

func TestARiskMarkerTheHookCannotReadIsRefused(t *testing.T) {
	for _, cmd := range []string{
		`echo "Risk: item $N (guard)" && ` + markedCommit,
		`echo "Risk: item 9" && ` + markedCommit,
		`echo "Risk: none, item 2" && ` + markedCommit,
	} {
		repo := identityRepo(t)
		got := runPreToolUseBash(t, repo, cmd, "")
		if !strings.Contains(got, "risk marker") || !strings.Contains(got, `Risk: item N (reason)`) {
			t.Errorf("%s: %q", cmd, got)
		}
		if len(pendingIn(t, repo)) != 0 {
			t.Errorf("%s: a refused command left a pending declaration", cmd)
		}
	}
}
