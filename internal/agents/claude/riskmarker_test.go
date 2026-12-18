package claude

import (
	"bytes"
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/risk"
)

const markedCommit = `git commit -m "feat: a"`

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
		{`bash -c "echo 'Risk: item 2 (g)' && git commit -m 'feat: a'"`, []int{2}},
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
		if decision, got := preBash(t, repo, c.cmd, "toolu_1", nil); decision != "" {
			t.Fatalf("%s: %q", c.cmd, got)
		}
		p := pendingIn(t, repo)
		if len(p) != 1 || p[0].ID != "toolu_1" || p[0].Since != len(headReflog(filepath.Join(repo, ".git"))) || p[0].Until != 0 || !slices.Equal(p[0].Items, c.items) {
			t.Errorf("%s: pending %+v", c.cmd, p)
		}
	}
}

func TestACommandWithTwoCommitsIsOnePendingEntryPerGitDir(t *testing.T) {
	repo := identityRepo(t)
	cmd := `echo "Risk: item 2 (guard)" && ` + markedCommit + ` && ` + markedCommit
	if got := runPreToolUseBash(t, repo, cmd, ""); got != "" {
		t.Fatalf("%q", got)
	}
	if p := pendingIn(t, repo); len(p) != 1 || !slices.Equal(p[0].Items, []int{2}) {
		t.Errorf("pending %+v", p)
	}
}

func TestNothingIsPendingWithoutAMarkerOrACommitThatRuns(t *testing.T) {
	for _, cmd := range []string{
		`echo "Risk: item 2 (guard)" && git status`,
		`echo "Risk: item 2 (guard)" && git commit -m "bad subject"`,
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

// Only a commit that needs no declaration, a parentless one or one concluding a merge, runs without a marker.
func TestACommitWithoutAMarkerIsPendingUndeclared(t *testing.T) {
	for _, cmd := range []string{markedCommit, `echo "deploying" && ` + markedCommit} {
		repo := t.TempDir()
		gitIn(t, repo, "init", "-q", "-b", "feat/x")
		stage(t, repo, "a.txt", "x\n")
		if got := runPreToolUseBash(t, repo, cmd, ""); got != "" {
			t.Fatalf("%s: %q", cmd, got)
		}
		p := pendingIn(t, repo)
		if len(p) != 1 || !p[0].Undeclared || len(p[0].Items) != 0 || p[0].Until != 0 {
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

// A commit in a repository the same command creates never lands in the enclosing one, whose post hook would
// never close an entry kept there.
func TestACommitInARepositoryTheCommandCreatesLeavesNothingPending(t *testing.T) {
	for _, cmd := range []string{
		`git init -q -b main sub && cd sub && ` + markedCommit + ` --allow-empty`,
		`mkdir -p a/b && cd a/b && git init -q -b main && ` + markedCommit + ` --allow-empty`,
	} {
		repo := identityRepo(t)
		if got := runPreToolUseBash(t, repo, cmd, ""); got != "" {
			t.Fatalf("%s: %q", cmd, got)
		}
		if _, err := os.Stat(risk.PendingPath(filepath.Join(repo, ".git"))); err == nil {
			t.Errorf("%s: the enclosing repository got a pending file", cmd)
		}
	}
}

// When the step creating the repository can fail and the command carries on, the commit may land in the
// enclosing repository, so its entry is kept there.
func TestACommitAfterACreateStepThatCanFailStaysPending(t *testing.T) {
	for _, cmd := range []string{
		`git clone -q /nonexistent cl; cd cl; ` + markedCommit,
		`git init -q sub || true && cd sub && ` + markedCommit,
		`git init -q sub | cat && cd sub && ` + markedCommit,
		"git init -q sub\ncd sub\n" + markedCommit,
	} {
		repo := identityRepo(t)
		if got := runPreToolUseBash(t, repo, cmd, ""); got != "" {
			t.Fatalf("%q: %q", cmd, got)
		}
		if p := pendingIn(t, repo); len(p) != 1 || !p[0].Undeclared || p[0].Until != 0 {
			t.Errorf("%q: pending %+v", cmd, p)
		}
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
	wtGitDir := filepath.Join(repo, ".git", "worktrees", "wt")
	if err != nil || len(p) != 2 || p[0].Since != len(headReflog(wtGitDir)) || p[1].Since != len(headReflog(wtGitDir)) {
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
	if got := runPreToolUseBash(t, repo, `echo "Risk: none" && git commit -m "feat: a"`, ""); got != "" {
		t.Fatalf("%q", got)
	}
	if p := pendingIn(t, repo); len(p) != 1 || p[0].Since != 0 {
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
		if got := runPreToolUseBash(t, repo, cmd, ""); strings.Contains(got, "risk marker") || strings.Contains(got, "with echo or printf") {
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
	for _, gitDir := range []string{filepath.Join(repo, ".git"), filepath.Join(repo, ".git", "worktrees", "wt")} {
		p, err := risk.LoadPending(risk.PendingPath(gitDir))
		if err != nil || len(p) != 1 || p[0].Since < 1 || p[0].Since != len(headReflog(gitDir)) || !slices.Equal(p[0].Items, []int{2}) {
			t.Errorf("%s: pending %+v, %v", gitDir, p, err)
		}
	}
}

// preBash runs PreToolUseBash as Claude Code does, with the call's tool_use_id and any extra tool_input
// fields, and returns its decision and reason.
func preBash(t *testing.T, cwd, command, id string, extra map[string]any) (string, string) {
	t.Helper()
	toolInput := map[string]any{"command": command}
	maps.Copy(toolInput, extra)
	raw, err := json.Marshal(map[string]any{"cwd": cwd, "tool_use_id": id, "tool_name": "Bash", "tool_input": toolInput})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := PreToolUseBash(bytes.NewReader(raw), &out); err != nil {
		t.Fatal(err)
	}
	if out.Len() == 0 {
		return "", ""
	}
	var o hookOutput
	if err := json.Unmarshal(out.Bytes(), &o); err != nil || o.HookSpecificOutput == nil {
		t.Fatalf("output %s", out.String())
	}
	return o.HookSpecificOutput.PermissionDecision, o.HookSpecificOutput.PermissionDecisionReason
}

// postBash runs PostToolUseBash for a command that finished.
func postBash(t *testing.T, cwd, command, id string) {
	t.Helper()
	runSizeHook(t, map[string]any{"cwd": cwd, "tool_use_id": id, "tool_name": "Bash", "tool_input": map[string]any{"command": command}})
}

func TestACommitRunInTheBackgroundIsDenied(t *testing.T) {
	for _, c := range []struct {
		cmd   string
		extra map[string]any
	}{
		{markedCommit, map[string]any{"run_in_background": true}},
		{markedCommit + " &", nil},
		{markedCommit + "&", nil},
		{`echo "Risk: none" && ` + markedCommit + " &", nil},
		{markedCommit + " && echo done &", nil},
		{markedCommit + " & wait", nil},
		{`bash -c '` + markedCommit + `' &`, nil},
		{"{ " + markedCommit + "; } &", nil},
		{"{ " + markedCommit + "; }&", nil},
		{"{\n" + markedCommit + "\n} &", nil},
		{"if true; then " + markedCommit + "; fi &", nil},
		{"for i in 1; do " + markedCommit + "; done &", nil},
		{"while true; do " + markedCommit + "; done &", nil},
		{"{ { " + markedCommit + "; }; } &", nil},
	} {
		repo := identityRepo(t)
		decision, reason := preBash(t, repo, c.cmd, "toolu_bg", c.extra)
		if decision != "deny" || !strings.Contains(reason, "in the background") {
			t.Errorf("%s %v: %q %q", c.cmd, c.extra, decision, reason)
		}
		if _, err := os.Stat(risk.PendingPath(filepath.Join(repo, ".git"))); err == nil {
			t.Errorf("%s: a denied commit left a pending entry", c.cmd)
		}
	}
}

func TestACommitInTheForegroundIsNotTakenForOneInTheBackground(t *testing.T) {
	for _, c := range []struct {
		cmd   string
		extra map[string]any
	}{
		{markedCommit, map[string]any{"run_in_background": false}},
		{markedCommit + " && echo done", nil},
		{markedCommit + " ; echo done &", nil},
		{"echo started &\n" + markedCommit, nil},
		{"sleep 1 & " + markedCommit, nil},
		{markedCommit + " 2>&1", nil},
		{markedCommit + " &> /dev/null", nil},
		{markedCommit + " |& cat", nil},
		{"{ sleep 1; } & " + markedCommit, nil},
		{"{ " + markedCommit + "; } ; echo done &", nil},
		{"{ echo a; } &\n" + markedCommit, nil},
		{"if true; then echo a; fi & " + markedCommit, nil},
		{"{ echo a & " + markedCommit + "; }", nil},
	} {
		repo := identityRepo(t)
		if decision, reason := preBash(t, repo, `echo "Risk: none"; `+c.cmd, "toolu_fg", c.extra); decision != "" {
			t.Errorf("%q %v: %q %q", c.cmd, c.extra, decision, reason)
		}
	}
}

func TestACommitWithoutAHEADReflogIsDenied(t *testing.T) {
	repo := identityRepo(t)
	gitIn(t, repo, "config", "core.logAllRefUpdates", "false")
	// Git keeps appending to a reflog that exists, so only a repository without one cannot bind.
	if err := os.Remove(filepath.Join(repo, ".git", "logs", "HEAD")); err != nil {
		t.Fatal(err)
	}
	decision, reason := preBash(t, repo, markedCommit, "toolu_nolog", nil)
	if decision != "deny" || !strings.Contains(reason, "HEAD reflog") || !strings.Contains(reason, "git config core.logAllRefUpdates true") {
		t.Errorf("%q %q", decision, reason)
	}
	if _, err := os.Stat(risk.PendingPath(filepath.Join(repo, ".git"))); err == nil {
		t.Error("a denied commit left a pending entry")
	}
	if decision, reason := preBash(t, repo, "git status", "toolu_status", nil); decision != "" {
		t.Errorf("a command without a commit: %q %q", decision, reason)
	}
}

func TestACommitIsDeniedWhenItsPendingEntryCannotBeRecorded(t *testing.T) {
	repo := identityRepo(t)
	if err := os.MkdirAll(risk.PendingPath(filepath.Join(repo, ".git")), 0o755); err != nil {
		t.Fatal(err)
	}
	decision, reason := preBash(t, repo, `echo "Risk: none" && `+markedCommit, "toolu_x", nil)
	if decision != "deny" || !strings.Contains(reason, "could not be recorded") {
		t.Errorf("%q %q", decision, reason)
	}
}

func TestAFailureToRecordLeavesACommandWithoutCommitsAlone(t *testing.T) {
	repo := identityRepo(t)
	if err := os.MkdirAll(risk.PendingPath(filepath.Join(repo, ".git")), 0o755); err != nil {
		t.Fatal(err)
	}
	if decision, reason := preBash(t, repo, "git status", "toolu_x", nil); decision != "" {
		t.Errorf("%q %q", decision, reason)
	}
}

func TestThePostHookClosesItsEntryAndBindsTheCommit(t *testing.T) {
	repo := identityRepo(t)
	cmd := `echo "Risk: item 2 (guard)" && ` + markedCommit
	if decision, reason := preBash(t, repo, cmd, "toolu_e2e", nil); decision != "" {
		t.Fatalf("%q", reason)
	}
	gitIn(t, repo, "commit", "-q", "-m", "feat: a")
	if p := pendingIn(t, repo); len(p) != 1 || p[0].Until != 0 {
		t.Fatalf("before the post hook: %+v", p)
	}
	postBash(t, repo, cmd, "toolu_e2e")
	decls := storeOf(t, repo)
	if d, ok := declOf(t, decls, headOf(t, repo)); !ok || !slices.Equal(d.Items, []int{2}) || len(decls) != 1 {
		t.Errorf("store = %+v", decls)
	}
	if p := pendingIn(t, repo); len(p) != 0 {
		t.Errorf("pending = %+v", p)
	}
}

func TestACommandWhosePostHookNeverRunsStaysOpenAndIsBoundByTheNextOne(t *testing.T) {
	repo := identityRepo(t)
	cmd := `echo "Risk: item 3 (guard)" && ` + markedCommit + " && false"
	if decision, reason := preBash(t, repo, cmd, "toolu_failed", nil); decision != "" {
		t.Fatalf("%q", reason)
	}
	gitIn(t, repo, "commit", "-q", "-m", "feat: a")
	committed := headOf(t, repo)
	postBash(t, repo, "git status", "toolu_other")
	decls := storeOf(t, repo)
	if d, ok := declOf(t, decls, committed); !ok || !slices.Equal(d.Items, []int{3}) {
		t.Errorf("store = %+v", decls)
	}
	if p := pendingIn(t, repo); len(p) != 1 || p[0].ID != "toolu_failed" || p[0].Until != 0 {
		t.Errorf("pending = %+v", p)
	}
}

func TestAPostHookWithoutAnIDClosesNothing(t *testing.T) {
	repo := identityRepo(t)
	cmd := `echo "Risk: none" && ` + markedCommit
	if decision, reason := preBash(t, repo, cmd, "", nil); decision != "" {
		t.Fatalf("%q", reason)
	}
	postBash(t, repo, cmd, "")
	if p := pendingIn(t, repo); len(p) != 1 || p[0].Until != 0 {
		t.Errorf("pending = %+v", p)
	}
}

func TestCreatedDirNamesWhatGitInitCloneAndWorktreeAddCreate(t *testing.T) {
	for _, c := range []struct {
		sub  string
		args []string
		want string
	}{
		{"init", nil, "/w"},
		{"init", []string{"new"}, "/w/new"},
		{"init", []string{"-b", "main", "--template", "t", "new"}, "/w/new"},
		{"init", []string{"/abs/new"}, "/abs/new"},
		{"clone", []string{"https://h/o/r.git"}, "/w/r"},
		{"clone", []string{"git@h:o/r.git/"}, "/w/r"},
		{"clone", []string{"--depth", "1", "-b", "x", "/p/r", "dest"}, "/w/dest"},
		{"worktree", []string{"add", "-b", "nb", "wt"}, "/w/wt"},
		{"worktree", []string{"add", "wt", "HEAD"}, "/w/wt"},
		{"worktree", []string{"list"}, ""},
		{"status", nil, ""},
	} {
		if got := createdDir(c.sub, c.args, "/w"); got != c.want {
			t.Errorf("git %s %v = %q, want %q", c.sub, c.args, got, c.want)
		}
	}
}
