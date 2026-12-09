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
		{`echo -ne "Risk: item 2 (guard)\n" && ` + markedCommit, []int{2}},
		{`echo -en "Risk: item 5" && ` + markedCommit, []int{5}},
		{`echo "Risk: none" && echo -ne "Risk: item 2 (guard)" && ` + markedCommit, []int{2}},
		{`echo -e "Risk: item 5 (x)" && ` + markedCommit, []int{5}},
		{`bash -c "echo 'Risk: item 2 (g)' && git commit -m 'feat: a' -m 'Risk: item 2 (g)'"`, []int{2}},
		{`echo "Risk: none"; if true; then echo "Risk: item 2 (g)"; fi; ` + markedCommit, []int{2}},
		{`{ echo "Risk: item 3 (g)"; }; ` + markedCommit, []int{3}},
		{`builtin echo "Risk: item 4 (g)" && ` + markedCommit, []int{4}},
		{`/bin/echo "Risk: item 6 (g)" && ` + markedCommit, []int{6}},
		{`echo "Risk: none"; time -p echo "Risk: item 2 (g)"; ` + markedCommit, []int{2}},
		{`nohup echo "Risk: item 2 (g)" && ` + markedCommit, []int{2}},
		{`env -i echo "Risk: item 2 (g)"; ` + markedCommit, []int{2}},
		{`echo "Risk: none"; ! time echo "Risk: item 2 (g)"; ` + markedCommit, []int{2}},
		{`echo "Risk: none"; while ! echo "Risk: item 2 (g)"; do :; done; ` + markedCommit, []int{2}},
		{`echo "Risk: none"; if echo "Risk: item 2 (g)"; then :; fi; ` + markedCommit, []int{2}},
		{`echo "Risk: none"; if false; then :; elif echo "Risk: item 2 (g)"; then :; fi; ` + markedCommit, []int{2}},
		{`echo "Risk: none"; while echo "Risk: item 2 (g)"; do break; done; ` + markedCommit, []int{2}},
		{`echo "Risk: none"; until echo "Risk: item 2 (g)"; do :; done; ` + markedCommit, []int{2}},
		{`echo "Risk: none"; ! echo "Risk: item 2 (g)"; ` + markedCommit, []int{2}},
		{`echo "Risk: none"; time echo "Risk: item 2 (g)"; ` + markedCommit, []int{2}},
		{`echo "Risk: item 2" "Risk: item 6" && ` + markedCommit, []int{2, 6}},
		{`env FOO=1 echo "Risk: item 2 (g)" && ` + markedCommit, []int{2}},
		{`bash -c 'echo "Risk: item 2 (g)"' && ` + markedCommit, []int{2}},
		{`\echo "Risk: item 2 (g)" && ` + markedCommit, []int{2}},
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
		`echo "Risk: item 2 (guard)" && git status`,
		`echo "Risk: item 2 (guard)" && git commit -m "bad subject" -m "Risk: item 2 (guard)"`,
		`git commit -m "bad subject"`,
		`git status`,
	} {
		repo := identityRepo(t)
		runPreToolUseBash(t, repo, cmd, "")
		if _, err := os.Stat(risk.PendingPath(filepath.Join(repo, ".git"))); err == nil {
			t.Errorf("%s: a pending file was written", cmd)
		}
	}
}

func TestACommitWithoutAMarkerIsPendingUndeclared(t *testing.T) {
	for _, cmd := range []string{markedCommit, `echo "deploying" && ` + markedCommit} {
		repo := identityRepo(t)
		if got := runPreToolUseBash(t, repo, cmd, ""); got != "" {
			t.Fatalf("%s: %q", cmd, got)
		}
		p := pendingIn(t, repo)
		if len(p) != 1 || !p[0].Undeclared || len(p[0].Items) != 0 || p[0].Commits != 1 || p[0].Parent != headOf(t, repo) {
			t.Errorf("%s: pending %+v", cmd, p)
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
		`echo -ne "Risk: $X" && ` + markedCommit,
		`{ echo "Risk: $X"; }; ` + markedCommit,
		`while echo "Risk: $X"; do break; done; ` + markedCommit,
		`time echo "Risk: item 9"; ` + markedCommit,
		`echo "Risk: none"; sudo echo "Risk: item 2 (g)"; ` + markedCommit,
		`echo "Risk: none"; eval 'echo "Risk: item 2 (g)"'; ` + markedCommit,
		`echo "Risk: none"; nice echo "Risk: item 2 (g)"; ` + markedCommit,
		`echo "Risk: none"; timeout 5 echo "Risk: item 2 (g)"; ` + markedCommit,
		`echo "Risk: none"; stdbuf -o0 echo "Risk: item 2 (g)"; ` + markedCommit,
		`echo "Risk: none"; xargs echo "Risk: item 2 (g)" </dev/null; ` + markedCommit,
		`echo "Risk: none"; coproc echo "Risk: item 2 (g)"; ` + markedCommit,
		`echo "Risk: none"; time -- echo "Risk: item 2 (g)"; ` + markedCommit,
		`echo "Risk: none"; sudo printf 'Risk: item 2 (g)\n'; ` + markedCommit,
		`echo "Risk: none"; sudo -u x echo "Risk: item 2 (g)"; ` + markedCommit,
		`echo "Risk: none"; nohup sudo echo "Risk: item 2 (g)"; ` + markedCommit,
		`echo "Risk: none"; echo | xargs -I{} echo "Risk: item 2 (g)"; ` + markedCommit,
		`echo "Risk: none"; flock /tmp/l echo "Risk: item 2 (g)"; ` + markedCommit,
		`echo "Risk: none"; watch echo "Risk: item 2 (g)"; ` + markedCommit,
		`echo "Risk: none"; script -q /dev/null echo "Risk: item 2 (g)"; ` + markedCommit,
		`echo "Risk: none"; ! sudo echo "Risk: item 2 (g)"; ` + markedCommit,
		`echo $'Risk: item 2 (g)' && ` + markedCommit,
		`echo "Risk: none"; echo $'Risk: item 2 (g)' && ` + markedCommit,
		`echo $"Risk: item 2 (g)" && ` + markedCommit,
		`time -p echo "Risk: $X"; ` + markedCommit,
		`printf 'Risk: item 2 (g)\n' && ` + markedCommit,
		`echo "build: Risk: item 2" && ` + markedCommit,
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

func TestThePendingRiskOfAnotherWorktreeIsKeptInItsGitDir(t *testing.T) {
	repo := identityRepo(t)
	gitIn(t, repo, "commit", "-qm", "feat: base", "-m", "Risk: none")
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/wt", wt)
	gitIn(t, wt, "commit", "-q", "--allow-empty", "-m", "feat: moved", "-m", "Risk: none")
	stage(t, wt, "b.txt", "y\n")
	for _, c := range []struct{ cwd, cmd string }{
		{repo, "cd " + wt + ` && echo "Risk: item 1 (x)" && ` + markedCommit},
		{repo, `echo "Risk: item 3 (x)" && git -C ` + wt + " " + strings.TrimPrefix(markedCommit, "git ")},
	} {
		if got := runPreToolUseBash(t, c.cwd, c.cmd, ""); got != "" {
			t.Fatalf("%s: %q", c.cmd, got)
		}
	}
	p, err := risk.LoadPending(risk.PendingPath(filepath.Join(repo, ".git", "worktrees", "wt")))
	if err != nil || len(p) != 2 || p[0].Parent != headOf(t, wt) || p[1].Parent != headOf(t, wt) {
		t.Errorf("worktree pending %+v, %v", p, err)
	}
	if _, err := os.Stat(risk.PendingPath(filepath.Join(repo, ".git"))); err == nil {
		t.Error("the main worktree got the other worktree's pending risk")
	}
}

func TestAFirstCommitIsPendingOnAnUnbornHead(t *testing.T) {
	repo := t.TempDir()
	gitIn(t, repo, "init", "-q", "-b", "feat/x")
	gitIn(t, repo, "config", "user.email", "me@example.com")
	stage(t, repo, "a.txt", "x\n")
	if got := runPreToolUseBash(t, repo, `echo "Risk: none" && git commit -m "feat: a" -m "Risk: none"`, ""); got != "" {
		t.Fatalf("%q", got)
	}
	if p := pendingIn(t, repo); len(p) != 1 || p[0].Parent != unbornHead {
		t.Errorf("pending %+v", p)
	}
}

func TestACommitMessageHoldingARiskLineIsNotAMarker(t *testing.T) {
	for _, cmd := range []string{
		"git commit -F - <<'EOF'\nfeat: a\n\nRisk: item 2 (guard)\nEOF",
		"git commit -m \"$(cat <<'EOF'\nfeat: a\n\nRisk: item 2 (guard)\nEOF\n)\"",
		"git log --grep 'Risk: item' && " + markedCommit,
		`grep -rn "Risk:" . ; ` + markedCommit,
		`git show HEAD | grep "Risk:"; ` + markedCommit,
		`grep -c "Risk:" f | tee out; ` + markedCommit,
		`rg "Risk: item" docs; ` + markedCommit,
		`sed -i '' '/Risk:/d' msg.txt; ` + markedCommit,
		markedCommit + ` && gh pr create --title x --body "Risk: none"`,
	} {
		repo := identityRepo(t)
		if got := runPreToolUseBash(t, repo, cmd, ""); strings.Contains(got, "risk marker") || strings.Contains(got, "Risk line") {
			t.Errorf("%s: %q", cmd, got)
		}
	}
}

func TestAnUnreadRiskLineIsReportedOnce(t *testing.T) {
	repo := identityRepo(t)
	got := runPreToolUseBash(t, repo, "printf 'Risk: a\\n'; printf 'Risk: b\\n'; "+markedCommit, "")
	if n := strings.Count(got, "cannot read as a risk marker"); n != 1 {
		t.Errorf("reported %d times: %q", n, got)
	}
}

func TestEveryItemErrorOfACommandIsAProblem(t *testing.T) {
	_, _, problems := riskMarkers(`echo "Risk: item 9"; echo "Risk: item 8"; `+markedCommit, t.TempDir())
	if len(problems) != 2 {
		t.Errorf("problems = %+v", problems)
	}
}

func TestOneCommandCommittingInTwoWorktreesIsPendingInEachGitDir(t *testing.T) {
	repo := identityRepo(t)
	gitIn(t, repo, "commit", "-qm", "feat: base", "-m", "Risk: none")
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/wt", wt)
	stage(t, repo, "b.txt", "y\n")
	stage(t, wt, "c.txt", "z\n")
	cmd := `echo "Risk: item 2 (x)" && ` + markedCommit + ` && git -C ` + wt + " " + strings.TrimPrefix(markedCommit, "git ")
	if got := runPreToolUseBash(t, repo, cmd, ""); got != "" {
		t.Fatalf("%q", got)
	}
	for dir, gitDir := range map[string]string{repo: filepath.Join(repo, ".git"), wt: filepath.Join(repo, ".git", "worktrees", "wt")} {
		p, err := risk.LoadPending(risk.PendingPath(gitDir))
		if err != nil || len(p) != 1 || p[0].Parent != headOf(t, dir) || p[0].Commits != 1 || p[0].Since < 1 || p[0].Since != len(headReflog(gitDir)) || !slices.Equal(p[0].Items, []int{2}) {
			t.Errorf("%s: pending %+v, %v", gitDir, p, err)
		}
	}
}
