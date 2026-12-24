package claude

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func runSizeHook(t *testing.T, input map[string]any) string {
	t.Helper()
	raw, _ := json.Marshal(input)
	var out bytes.Buffer
	if err := PostToolUseBash(bytes.NewReader(raw), &out); err != nil {
		t.Fatal(err)
	}
	if out.Len() == 0 {
		return ""
	}
	var got hookOutput
	dec := json.NewDecoder(&out)
	if err := dec.Decode(&got); err != nil || dec.More() || got.HookSpecificOutput == nil {
		t.Fatalf("output is not one JSON object with hookSpecificOutput: %v", err)
	}
	if got.HookSpecificOutput.HookEventName != "PostToolUse" || got.Decision != "" {
		t.Fatalf("output = %+v", got)
	}
	return got.HookSpecificOutput.AdditionalContext
}

func TestSizeHookReportsAnOverBudgetSliceOnce(t *testing.T) {
	repo := repoOnBranch(t, "feat/x")
	git := func(args ...string) string {
		out, err := exec.Command("git", append([]string{"-C", repo, "-c", "user.email=t@e", "-c", "user.name=t"}, args...)...).Output()
		if err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
		return strings.TrimSpace(string(out))
	}
	base := git("rev-parse", "HEAD")
	doc := putDoc(t, repo, "x", "---\ntask: x\nbranch: feat/x\nbase: main\nbase-commit: "+base+"\nbudget: 5\nslices:\n---\n")
	commit := func() {
		if err := os.WriteFile(filepath.Join(repo, "a.go"), []byte(strings.Repeat("x\n", 10)), 0o644); err != nil {
			t.Fatal(err)
		}
		git("add", "a.go")
		git("commit", "-q", "-m", "a")
	}
	in := func(command, agent string) map[string]any {
		return map[string]any{"cwd": repo, "agent_type": agent, "tool_name": "Bash", "tool_input": map[string]any{"command": command}}
	}
	if got := runSizeHook(t, in("go test ./...", "")); got != "" {
		t.Errorf("a non-git command reported: %q", got)
	}
	recordPreCheck(repo, false)
	commit()
	if got := runSizeHook(t, in("git commit -m a", "bushi-writer")); got != "" {
		t.Errorf("a subagent's git command reported: %q", got)
	}
	got := runSizeHook(t, in("git commit -m a", ""))
	for _, want := range []string{"bushi dev: The current slice", doc, "10 changed lines", "budget of 5", base, "bushi-slice-diff"} {
		if !strings.Contains(got, want) {
			t.Errorf("report lacks %q: %q", want, got)
		}
	}
	if got := runSizeHook(t, in("git status", "")); got != "" {
		t.Errorf("reported twice for the same HEAD: %q", got)
	}
}

func TestSizeHookWithoutATaskDocumentIsSilent(t *testing.T) {
	repo := repoOnBranch(t, "feat/x")
	if got := runSizeHook(t, map[string]any{"cwd": repo, "tool_input": map[string]any{"command": "git commit"}}); got != "" {
		t.Errorf("reported without a task document: %q", got)
	}
	if got := runSizeHook(t, map[string]any{"cwd": t.TempDir(), "tool_input": map[string]any{"command": "git commit"}}); got != "" {
		t.Errorf("reported outside a repository: %q", got)
	}
}

// sizeFixture is a repository on feat/x with a task document and a helper that commits sources and tests.
type sizeFixture struct {
	t          *testing.T
	n          int
	repo, base string
	git        func(args ...string) string
}

func newSizeFixture(t *testing.T, frontmatter func(base string) string) *sizeFixture {
	t.Helper()
	repo := repoOnBranch(t, "feat/x")
	f := &sizeFixture{t: t, repo: repo}
	f.git = func(args ...string) string {
		out, err := exec.Command("git", append([]string{"-C", repo, "-c", "user.email=t@e", "-c", "user.name=t"}, args...)...).Output()
		if err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
		return strings.TrimSpace(string(out))
	}
	f.base = f.git("rev-parse", "--short", "HEAD")
	putDoc(t, repo, "x", "---\ntask: x\nbranch: feat/x\nbase: main\nbase-commit: "+f.base+"\n"+frontmatter(f.base)+"---\n")
	// The first observation records HEAD, so the commit that follows is seen landing.
	f.hook("git status", "")
	return f
}

func (f *sizeFixture) commit(src, tests int) {
	f.t.Helper()
	f.n++
	for name, n := range map[string]int{fmt.Sprintf("a%d.go", f.n): src, fmt.Sprintf("a%d_test.go", f.n): tests} {
		if n > 0 {
			if err := os.WriteFile(filepath.Join(f.repo, name), []byte(strings.Repeat("x\n", n)), 0o644); err != nil {
				f.t.Fatal(err)
			}
		}
	}
	f.git("add", "-A")
	recordPreCheck(f.repo, false)
	f.git("commit", "-q", "-m", "feat: a")
}

func (f *sizeFixture) hook(command, agent string) string {
	f.t.Helper()
	return runSizeHook(f.t, map[string]any{"cwd": f.repo, "agent_type": agent, "tool_name": "Bash", "tool_input": map[string]any{"command": command}})
}

func TestSizeHookReportsEachLandedCommitAgainstTheBudget(t *testing.T) {
	f := newSizeFixture(t, func(base string) string { return "budget: 400\nslices:\n  - 1 first T1 " + base + "\n" })
	f.commit(20, 10)
	got := f.hook("git commit -m a", "")
	for _, want := range []string{"bushi dev: Slice 1 (first)", "30 changed lines (10 of them tests)", "since " + f.base, "budget 400, 370 lines left"} {
		if !strings.Contains(got, want) {
			t.Errorf("line lacks %q: %q", want, got)
		}
	}
	for _, not := range []string{"forecast", "bushi-slice-diff"} {
		if strings.Contains(got, not) {
			t.Errorf("line without a forecast under budget holds %q: %q", not, got)
		}
	}
	f.commit(25, 10)
	if got := f.hook("git commit -m b", ""); !strings.Contains(got, "65 changed lines (20 of them tests)") || !strings.Contains(got, "335 lines left") {
		t.Errorf("a second commit under budget was not reported: %q", got)
	}
}

func TestSizeHookLineCarriesTheRowForecast(t *testing.T) {
	f := newSizeFixture(t, func(base string) string { return "budget: 400\nslices:\n  - 1 first T1 " + base + " 20-100\n" })
	f.commit(20, 10)
	got := f.hook("git commit -m a", "")
	if !strings.Contains(got, "30 changed lines (10 of them tests) since "+f.base+", forecast 20-100, budget 400, 370 lines left") {
		t.Errorf("line = %q", got)
	}
	if strings.Contains(got, "re-forecast") {
		t.Errorf("a slice inside its forecast asks to re-forecast: %q", got)
	}
}

func TestSizeHookPastItsForecastAsksNoReforecast(t *testing.T) {
	f := newSizeFixture(t, func(base string) string { return "budget: 400\nslices:\n  - 1 first T1 " + base + " 10-20\n" })
	f.commit(20, 10)
	got := f.hook("git commit -m a", "")
	want := "30 changed lines (10 of them tests) since " + f.base + ", forecast 10-20, budget 400, 370 lines left."
	if !strings.Contains(got, want) || strings.Contains(got, "over its forecast") || strings.Contains(got, "re-forecast") {
		t.Errorf("line = %q, want it to end at %q", got, want)
	}
}

func TestSizeHookOverBudgetIsOneMessageWithTheForecast(t *testing.T) {
	f := newSizeFixture(t, func(base string) string { return "budget: 25\nslices:\n  - 1 first T1 " + base + " 10-20\n" })
	f.commit(20, 10)
	got := f.hook("git commit -m a", "")
	if n := strings.Count(got, "changed lines"); n != 1 {
		t.Errorf("%d measurements in one report, want 1: %q", n, got)
	}
	for _, want := range []string{"30 changed lines (10 of them tests)", "forecast 10-20", "over its budget of 25", "bushi-slice-diff plans the split."} {
		if !strings.Contains(got, want) {
			t.Errorf("report lacks %q: %q", want, got)
		}
	}
	if strings.Contains(got, "over its forecast") {
		t.Errorf("the over-budget report carries an over-forecast ending: %q", got)
	}
	f.commit(21, 10)
	got = f.hook("git commit -m b", "")
	if !strings.Contains(got, "61 changed lines") || !strings.Contains(got, "budget 25, over it by 36") || strings.Contains(got, "bushi-slice-diff") {
		t.Errorf("the next commit over the same budget repeats the split hint or hides the overrun: %q", got)
	}
}

func TestSizeHookUnderBudgetExceptionPastItsForecastEndsAtTheException(t *testing.T) {
	f := newSizeFixture(t, func(base string) string {
		return "budget: 400\nslices:\n  - 1 first T1 " + base + " 10-20 budget=exception\n"
	})
	f.commit(20, 10)
	got := f.hook("git commit -m a", "")
	if !strings.Contains(got, "forecast 10-20, budget exception.") || strings.Contains(got, "over its forecast") {
		t.Errorf("line = %q", got)
	}
}

func TestSizeHookUnderBudgetExceptionShowsNoLinesLeft(t *testing.T) {
	f := newSizeFixture(t, func(base string) string { return "budget: 5\nslices:\n  - 1 first T1 " + base + " budget=exception\n" })
	f.commit(20, 10)
	got := f.hook("git commit -m a", "")
	if !strings.Contains(got, "30 changed lines") || !strings.Contains(got, "budget exception") || strings.Contains(got, "lines left") || strings.Contains(got, "bushi-slice-diff") {
		t.Errorf("line = %q", got)
	}
}

func TestSizeHookWithoutSliceRowsReportsTheTaskLines(t *testing.T) {
	f := newSizeFixture(t, func(string) string { return "budget: 400\nslices:\n" })
	f.commit(20, 10)
	got := f.hook("git commit -m a", "")
	if !strings.Contains(got, "The task of task document") || strings.Contains(got, "Slice ") || !strings.Contains(got, "30 changed lines (10 of them tests) since "+f.base) || !strings.Contains(got, "370 lines left") {
		t.Errorf("line = %q", got)
	}
}

func TestSizeHookSaysAStartOutsideTheBranchIsNotMeasured(t *testing.T) {
	f := newSizeFixture(t, func(string) string { return "budget: 400\nslices:\n" })
	putDoc(t, f.repo, "x", "---\ntask: x\nbranch: feat/x\nbase: main\nbase-commit: "+f.base+"\nbudget: 400\nslices:\n  - 1 first T1 abc1234\n---\n")
	f.commit(20, 10)
	got := f.hook("git commit -m a", "")
	if !strings.Contains(got, "abc1234") || !strings.Contains(got, "not in this branch's history") || strings.Contains(got, "measures") {
		t.Errorf("line = %q", got)
	}
}

func TestSizeHookOnAChainTrackerMeasuresAsSliceDoes(t *testing.T) {
	f := newSizeFixture(t, func(base string) string {
		return "budget: 400\ndelivery: chain\nslices:\n  - 1 first T1 " + base + "\n"
	})
	f.git("switch", "-q", "-c", "feat/x-1-first")
	f.commit(300, 0)
	f.git("switch", "-q", "feat/x")
	f.git("merge", "-q", "--no-ff", "-m", "merge slice 1", "feat/x-1-first")
	if got := f.hook("git merge feat/x-1-first", ""); got != "" {
		t.Errorf("the tracker reported its merged chain: %q", got)
	}
	f.commit(7, 3)
	if got := f.hook("git commit -m direct", ""); !strings.Contains(got, "10 changed lines (3 of them tests)") {
		t.Errorf("the tracker did not report its own commit: %q", got)
	}
}

func TestSizeHookStaysSilentWhenHeadMovedWithoutACommit(t *testing.T) {
	f := newSizeFixture(t, func(base string) string { return "budget: 400\nslices:\n  - 1 first T1 " + base + "\n" })
	f.commit(20, 10)
	if got := f.hook("git commit -m a", ""); got == "" {
		t.Fatal("the commit was not reported")
	}
	recordPreCheck(f.repo, false)
	f.git("commit", "-q", "--amend", "-m", "feat: a again")
	if got := f.hook("git commit --amend", ""); got != "" {
		t.Errorf("an amend reported: %q", got)
	}
	f.commit(5, 0)
	if got := f.hook("git commit -m b", ""); got == "" {
		t.Fatal("the commit after the amend was not reported")
	}
	f.git("reset", "-q", "--hard", "HEAD~1")
	if got := f.hook("git reset --hard HEAD~1", ""); got != "" {
		t.Errorf("a reset reported: %q", got)
	}
	f.git("switch", "-q", "main")
	f.git("switch", "-q", "feat/x")
	if got := f.hook("git switch feat/x", ""); got != "" {
		t.Errorf("a checkout reported: %q", got)
	}
}

func TestSizeHookReportsTheFirstCommitOnANewSliceBranch(t *testing.T) {
	f := newSizeFixture(t, func(base string) string { return "budget: 400\nslices:\n  - 1 first T1 " + base + "\n" })
	f.commit(20, 10)
	if got := f.hook("git commit -m a", ""); got == "" {
		t.Fatal("the commit on the first branch was not reported")
	}
	f.git("switch", "-q", "-c", "feat/x-2")
	if got := f.hook("git switch -c feat/x-2", ""); got != "" {
		t.Errorf("creating a branch at the same tip reported: %q", got)
	}
	f.commit(5, 0)
	if got := f.hook("git commit -m b", ""); !strings.Contains(got, "35 changed lines (10 of them tests)") {
		t.Errorf("the first commit on the new branch was not reported: %q", got)
	}
}

func TestSizeHookSubagentCommitsAreNotReportedUnderBudget(t *testing.T) {
	f := newSizeFixture(t, func(base string) string { return "budget: 400\nslices:\n  - 1 first T1 " + base + "\n" })
	f.commit(20, 10)
	if got := f.hook("git commit -m a", "bushi-writer"); got != "" {
		t.Errorf("a subagent's git command reported: %q", got)
	}
}

func TestSizeHookIsSilentWhenHEADMovesForwardWithoutACommit(t *testing.T) {
	f := newSizeFixture(t, func(base string) string { return "budget: 400\nslices:\n  - 1 first T1 " + base + "\n" })
	f.commit(5, 0)
	f.hook("git commit -m a", "")
	f.commit(5, 0)
	if got := f.hook("git commit -m b", ""); got == "" {
		t.Fatal("the second commit was not reported")
	}
	f.git("reset", "-q", "--hard", "HEAD~1")
	f.hook("git reset --hard HEAD~1", "")
	f.git("reset", "-q", "--hard", "ORIG_HEAD")
	if got := f.hook("git reset --hard ORIG_HEAD", ""); got != "" {
		t.Errorf("a forward reset reported: %q", got)
	}
	f.git("switch", "-q", "-c", "side")
	f.commit(5, 0)
	f.git("switch", "-q", "feat/x")
	f.hook("git switch feat/x", "")
	f.git("merge", "-q", "--ff-only", "side")
	if got := f.hook("git merge --ff-only side", ""); got != "" {
		t.Errorf("a fast-forward merge reported: %q", got)
	}
}

func TestSizeHookAmendAndMergeCommitPrintNoLine(t *testing.T) {
	f := newSizeFixture(t, func(base string) string { return "budget: 400\nslices:\n  - 1 first T1 " + base + " 1-2\n" })
	f.commit(5, 0)
	f.hook("git commit", "")
	recordPreCheck(f.repo, false)
	f.git("commit", "-q", "--amend", "-m", "feat: b", "-m", "Risk: none")
	if got := f.hook("git commit --amend", ""); strings.Contains(got, "changed lines") {
		t.Errorf("amend printed: %q", got)
	}
	f.git("checkout", "-q", "-b", "side")
	f.commit(3, 0)
	f.git("checkout", "-q", "feat/x")
	f.hook("git checkout feat/x", "")
	recordPreCheck(f.repo, false)
	f.git("merge", "-q", "--no-ff", "-m", "feat: m", "-m", "Risk: none", "side")
	if got := f.hook("git merge --no-ff side", ""); strings.Contains(got, "changed lines") {
		t.Errorf("merge commit printed: %q", got)
	}
	f.commit(1, 1)
	if got := f.hook("git commit -m c", ""); !strings.Contains(got, "measures 10 changed lines") || strings.Count(got, "changed lines") != 1 {
		t.Errorf("landed commit after merge: %q", got)
	}
}

func TestSizeHookPlainMergeThatFastForwardsPrintsNoLine(t *testing.T) {
	f := newSizeFixture(t, func(base string) string { return "budget: 400\nslices:\n  - 1 first T1 " + base + " 1-2\n" })
	f.git("switch", "-q", "-c", "side")
	f.commit(5, 0)
	f.git("switch", "-q", "feat/x")
	f.hook("git switch feat/x", "")
	f.git("merge", "-q", "side")
	if got := f.hook("git merge side", ""); got != "" {
		t.Errorf("a plain merge that fast-forwards reported: %q", got)
	}
}

func TestSizeHookReportsARevertOfHEADOnce(t *testing.T) {
	f := newSizeFixture(t, func(base string) string { return "budget: 400\nslices:\n  - 1 first T1 " + base + " 1-2\n" })
	// The first commit also adds the task document, so the reverted one must be a later commit.
	f.commit(3, 0)
	f.hook("git commit -m a", "")
	f.commit(4, 2)
	f.hook("git commit -m b", "")
	recordPreCheck(f.repo, false)
	f.git("revert", "--no-edit", "HEAD")
	got := f.hook("git revert HEAD", "")
	if n := strings.Count(got, "changed lines"); n != 1 {
		t.Errorf("%d measurements after a revert, want 1: %q", n, got)
	}
}

func TestSizeHookWithReflogsOffStaysSilentUnderBudgetAndReportsOverBudget(t *testing.T) {
	f := newSizeFixture(t, func(base string) string { return "budget: 400\nslices:\n  - 1 first T1 " + base + " 1-2\n" })
	f.git("config", "core.logAllRefUpdates", "false")
	if err := os.RemoveAll(filepath.Join(f.repo, ".git", "logs")); err != nil {
		t.Fatal(err)
	}
	f.commit(4, 2)
	if got := f.hook("git commit -m a", ""); got != "" {
		t.Errorf("a commit under budget reported with reflogs off: %q", got)
	}
	f.commit(420, 0)
	if got := f.hook("git commit -m b", ""); !strings.Contains(got, "over its budget of 400") || !strings.Contains(got, "bushi-slice-diff") {
		t.Errorf("a commit over budget lacks the over-budget report: %q", got)
	}
}

func TestSizeHookReportsAnOverrunWithinFivePercentWithoutTheSplitHint(t *testing.T) {
	f := newSizeFixture(t, func(base string) string {
		return "budget: 400\nbudget-source: default\nslices:\n  - 1 first T1 " + base + "\n"
	})
	f.commit(410, 0)
	got := f.hook("git commit -m a", "")
	if !strings.Contains(got, "410 changed lines") || !strings.Contains(got, "budget 400, over it by 10.") || strings.Contains(got, "bushi-slice-diff") {
		t.Errorf("410 lines against a default budget of 400: %q", got)
	}
	f.commit(11, 0)
	got = f.hook("git commit -m b", "")
	if !strings.Contains(got, "421 changed lines") || !strings.Contains(got, "over its budget of 400") || !strings.Contains(got, "bushi-slice-diff") {
		t.Errorf("421 lines against a default budget of 400: %q", got)
	}
}

func TestSizeHookNamesSliceOneBeforeAnyRowHasAStartSha(t *testing.T) {
	f := newSizeFixture(t, func(string) string {
		return "budget: 400\nslices:\n  - 1 first T1 10-20\n  - 2 second T2\n"
	})
	f.commit(20, 10)
	got := f.hook("git commit -m a", "")
	want := "Slice 1 (first) of task document"
	if !strings.Contains(got, want) || strings.Contains(got, "The task of") {
		t.Errorf("line lacks %q: %q", want, got)
	}
	want = "30 changed lines (10 of them tests) since " + f.base + ", forecast 10-20, budget 400, 370 lines left."
	if !strings.Contains(got, want) {
		t.Errorf("line lacks %q: %q", want, got)
	}
}

func TestSizeHookBeforeAnyStartShaUsesTheRowBudget(t *testing.T) {
	f := newSizeFixture(t, func(string) string { return "budget: 400\nslices:\n  - 1 first T1 budget=25\n" })
	f.commit(20, 10)
	got := f.hook("git commit -m a", "")
	if !strings.Contains(got, "30 changed lines") || !strings.Contains(got, "over its budget of 25") || strings.Contains(got, "budget of 400") {
		t.Errorf("line = %q", got)
	}
}

func TestSizeHookOnASliceTwoBranchBeforeAnyStartShaIsNotSliceOne(t *testing.T) {
	f := newSizeFixture(t, func(string) string {
		return "budget: 400\nslices:\n  - 1 first T1 5-8 budget=10\n  - 2 second T2 100-200\n"
	})
	f.commit(6, 0)
	f.hook("git commit -m a", "")
	f.git("switch", "-q", "-c", "feat/x-2-second")
	f.hook("git status", "")
	f.commit(15, 0)
	got := f.hook("git commit -m b", "")
	for _, bad := range []string{"budget of 10", "Slice 1", "over its forecast", "forecast 5-8"} {
		if strings.Contains(got, bad) {
			t.Errorf("line holds %q: %q", bad, got)
		}
	}
	if want := "21 changed lines"; !strings.Contains(got, want) {
		t.Errorf("line lacks %q: %q", want, got)
	}
}
