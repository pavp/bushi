package claude

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

const (
	noDeclaration     = "no risk declaration"
	riskLineInMessage = "message carries a Risk line"
	echoForm          = `echo "Risk: none"`
)

func TestACommitWithoutAnEchoDeclarationIsRefused(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	stage(t, repo, "a.go", "package x\n")
	msg := filepath.Join(t.TempDir(), "msg.txt")
	if err := os.WriteFile(msg, []byte("feat: a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{
		`git commit -m "feat: a"`,
		`git commit -m "feat: a" -m "Lowers the risk: none of it."`,
		"git commit -F " + msg,
		"git commit",
		"cat <<EOF\nRisk: none\nEOF\ngit commit -m \"feat: a\"",
	} {
		got := runPreToolUseBash(t, repo, cmd, "bushi-writer")
		if !strings.Contains(got, noDeclaration) || !strings.Contains(got, echoForm) || !strings.Contains(got, "that is item 3") {
			t.Errorf("%s: %q", cmd, got)
		}
	}
	for _, cmd := range []string{
		`echo "Risk: none" && git commit -m "feat: a"`,
		`git commit -m "feat: a" -m "Lowers the risk: none of it."; echo "Risk: none"`,
		`echo "Risk: none" && git commit -F ` + msg,
	} {
		if got := runPreToolUseBash(t, repo, cmd, "bushi-writer"); got != "" {
			t.Errorf("%s: %q", cmd, got)
		}
	}
}

func TestTheStagedFirstDenialNamesTheEchoDeclarationToRunWithTheCommit(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	for _, name := range []string{"calc.go", "calc_test.go"} {
		if err := os.WriteFile(filepath.Join(repo, name), []byte("package calc\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, cmd := range []string{
		"git add calc.go calc_test.go && git status --short | echo \"Risk: none\" && git commit -F - <<'EOF'\nfeat: add calc\n\nBody.\nEOF",
		"git add calc.go calc_test.go && echo \"Risk: none\" && git commit -m \"feat: add calc\"",
	} {
		got := runPreToolUseBash(t, repo, cmd, "bushi-writer")
		if !strings.Contains(got, "run the git add (or other staging command) as its own Bash command, then run only the echo declaration and git commit") || !strings.Contains(got, echoForm) || strings.Contains(got, noDeclaration) {
			t.Errorf("%s: %q", cmd, got)
		}
	}
}

func TestThePushDenialNamesTheEchoDeclarationToRunWithTheCommit(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	stage(t, repo, "a.go", "package x\n")
	for _, cmd := range []string{
		`echo "Risk: item 2 (guard)" && git commit -m "feat: a" && git push`,
		`git commit -m "feat: a"; echo "Risk: item 5 (deps)"; git push origin HEAD`,
	} {
		if got := runPreToolUseBash(t, repo, cmd, ""); !strings.Contains(got, "run the commit with its echo declaration alone, then the push as its own command") {
			t.Errorf("%s: %q", cmd, got)
		}
	}
}

func TestAMessageRiskLineOrRiskTrailerOptionIsRefused(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	stage(t, repo, "a.go", "package x\n")
	heredoc := "echo \"Risk: item 2 (guard)\" && git commit -m \"$(cat <<'EOF'\nfeat: a\n\nRisk: item 2 (guard)\nEOF\n)\""
	for _, cmd := range []string{
		`echo "Risk: none" && git commit -m "feat: a" -m "Risk: none"`,
		`git commit -m "feat: a" -m "Risk: item 2 (guard)"`,
		heredoc,
		`echo "Risk: none" && git commit -m "feat: a" --trailer "Risk: none"`,
		`echo "Risk: none" && git commit -m "feat: a" --trailer="risk: item 2"`,
		`echo "Risk: none" && git commit -m "feat: a" --trailer "Risk=none"`,
		`echo "Risk: none" && git commit -m "feat: a" --trail "Risk: none"`,
	} {
		got := runPreToolUseBash(t, repo, cmd, "")
		if !strings.Contains(got, riskLineInMessage) || !strings.Contains(got, echoForm) || strings.Contains(got, noDeclaration) {
			t.Errorf("%s: %q", cmd, got)
		}
	}
	if got := runPreToolUseBash(t, repo, `echo "Risk: none" && git commit -m "feat: a" --trailer "Signed-off-by: t <t@e>"`, ""); got != "" {
		t.Errorf("another trailer: %q", got)
	}
	root := newRepo(t)
	stage(t, root, "README.md", "# demo\n")
	if got := runPreToolUseBash(t, root, `git commit -m "chore: initial commit" -m "Risk: none"`, ""); !strings.Contains(got, riskLineInMessage) {
		t.Errorf("a root commit with a Risk line: %q", got)
	}
}

func TestACommitConcludingAMergeNeedsNoDeclaration(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	gitIn(t, repo, "switch", "-q", "-c", "side")
	stage(t, repo, "b.go", "package x\n")
	gitIn(t, repo, "commit", "-q", "-m", "feat: b")
	gitIn(t, repo, "switch", "-q", "feat/demo")
	stage(t, repo, "a.go", "package x\n")
	gitIn(t, repo, "commit", "-q", "-m", "feat: a")
	gitIn(t, repo, "merge", "-q", "--no-ff", "--no-commit", "side")
	cmd := `git commit -m "chore: merge side"`
	if got := runPreToolUseBash(t, repo, cmd, ""); got != "" {
		t.Fatalf("merge conclusion: %q", got)
	}
	gitIn(t, repo, "commit", "-q", "-m", "chore: merge side")
	if got := runSizeHook(t, map[string]any{"cwd": repo, "tool_input": map[string]any{"command": cmd}}); strings.Contains(got, "Risk") || strings.Contains(got, "risk declaration") {
		t.Errorf("post-check of a merge conclusion: %q", got)
	}
}

func TestAPostCheckReportsAnUnreadRiskLineOnceWithTheAmendThatRemovesIt(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	msg := filepath.Join(t.TempDir(), "msg.txt")
	if err := os.WriteFile(msg, []byte("feat: add the module\n\nBody.\n\nRisk: none\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stage(t, repo, "go.mod", "module x\n")
	cmd := `echo "Risk: none" && git commit -F ` + msg
	if decision, reason := preBash(t, repo, cmd, "toolu_f", nil); decision != "" {
		t.Fatalf("pre-check denied: %q", reason)
	}
	gitIn(t, repo, "commit", "-q", "-F", msg)
	post := map[string]any{"cwd": repo, "tool_use_id": "toolu_f", "tool_name": "Bash", "tool_input": map[string]any{"command": cmd}}
	got := runSizeHook(t, post)
	amend := `echo "Risk: item 5" && git log -1 --format=%B | grep -iv '^[[:space:]]*risk:' | git commit --amend -F -`
	if !strings.Contains(got, riskLineInMessage) || !strings.Contains(got, amend) {
		t.Fatalf("report: %q", got)
	}
	if again := runSizeHook(t, post); again != "" {
		t.Errorf("reported twice: %q", again)
	}
	if decision, reason := preBash(t, repo, amend, "toolu_a", nil); decision != "" {
		t.Fatalf("the amend the report names is refused: %q", reason)
	}
	run := exec.Command("sh", "-c", amend)
	run.Dir = repo
	if out, err := run.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v %s", amend, err, out)
	}
	if message, _ := gitOutput(repo, "log", "-1", "--format=%B"); strings.Contains(message, "Risk") || !strings.Contains(message, "Body.") {
		t.Errorf("amended message: %q", message)
	}
	if got := runSizeHook(t, map[string]any{"cwd": repo, "tool_use_id": "toolu_a", "tool_name": "Bash", "tool_input": map[string]any{"command": amend}}); got != "" {
		t.Errorf("after the amend: %q", got)
	}
}

func TestAPostCheckReportsACommitThatLandedWithoutADeclaration(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	stage(t, repo, "a.go", "package x\n")
	gitIn(t, repo, "commit", "-q", "-m", "feat: a")
	got := runSizeHook(t, map[string]any{"cwd": repo, "tool_input": map[string]any{"command": "git ci -m x"}})
	if !strings.Contains(got, noDeclaration) || !strings.Contains(got, `echo "Risk: ..." && git commit --amend --no-edit`) {
		t.Errorf("report: %q", got)
	}
}

// shellIn runs cmd in repo as the Bash tool would, failing the test when it exits non-zero.
func shellIn(t *testing.T, repo, cmd string) {
	t.Helper()
	run := exec.Command("sh", "-c", cmd)
	run.Dir = repo
	if out, err := run.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v %s", cmd, err, out)
	}
}

// postReport runs the post-check of the Bash call id that ran cmd and returns what it reports.
func postReport(t *testing.T, repo, cmd, id string) string {
	t.Helper()
	return runSizeHook(t, map[string]any{"cwd": repo, "tool_use_id": id, "tool_name": "Bash", "tool_input": map[string]any{"command": cmd}})
}

// allowedRun runs cmd through the pre-check, which must allow it, and then in repo.
func allowedRun(t *testing.T, repo, cmd, id string) {
	t.Helper()
	if decision, reason := preBash(t, repo, cmd, id, nil); decision != "" {
		t.Fatalf("%s: pre-check %s: %q", cmd, decision, reason)
	}
	shellIn(t, repo, cmd)
}

// commitAMinuteAgo commits in repo dated a minute back, recent enough for the post-check to take it as landed,
// so an amend that changes nothing else still gets a new committer second and a new sha.
func commitAMinuteAgo(t *testing.T, repo string, args ...string) {
	t.Helper()
	date := strconv.FormatInt(time.Now().Add(-time.Minute).Unix(), 10) + " +0000"
	cmd := exec.Command("git", append([]string{"-C", repo, "-c", "user.email=t@e", "-c", "user.name=t", "commit", "-q"}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_DATE=@"+date, "GIT_COMMITTER_DATE=@"+date)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git commit %v: %v %s", args, err, out)
	}
}

// amendRemovingRiskLine is the amend a report of an unread Risk line names, declaring declaration.
func amendRemovingRiskLine(declaration string) string {
	return "echo \"" + declaration + "\" && git log -1 --format=%B | grep -iv '^[[:space:]]*risk:' | git commit --amend -F -"
}

func TestAnUnreadRiskLineOnAnAuthCommitIsReportedWithAnAmendThatStoresItem2(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	msg := filepath.Join(t.TempDir(), "msg.txt")
	if err := os.WriteFile(msg, []byte("feat: auth\n\nBody line.\nRiskless words stay.\n\nRisk: none\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(repo, "auth"), 0o755); err != nil {
		t.Fatal(err)
	}
	stage(t, repo, "auth/a.go", "package a\n")
	cmd := echoForm + " && git commit -F " + msg
	allowedRun(t, repo, cmd, "toolu_u1")
	amend := amendRemovingRiskLine("Risk: item 2")
	if got := postReport(t, repo, cmd, "toolu_u1"); !strings.Contains(got, riskLineInMessage) || !strings.Contains(got, amend) {
		t.Fatalf("report: %q", got)
	}
	if again := postReport(t, repo, cmd, "toolu_u1"); again != "" {
		t.Errorf("reported twice: %q", again)
	}
	allowedRun(t, repo, amend, "toolu_u2")
	if message, _ := gitOutput(repo, "log", "-1", "--format=%B"); strings.Contains(message, "Risk:") || !strings.Contains(message, "Riskless words stay.") {
		t.Errorf("amended message: %q", message)
	}
	if got := postReport(t, repo, amend, "toolu_u2"); strings.Contains(got, riskLineInMessage) || strings.Contains(got, noDeclaration) {
		t.Errorf("after the amend: %q", got)
	}
	if d, found := declOf(t, storeOf(t, repo), headOf(t, repo)); !found || !slices.Equal(d.Items, []int{2}) {
		t.Errorf("stored for the amended commit: %+v, %v", d, found)
	}
	if again := postReport(t, repo, amend, "toolu_u2"); again != "" {
		t.Errorf("a further post-check: %q", again)
	}
}

func TestARiskLineInAHeredocMessageOnStdinIsReportedOnceWithTheAmend(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	stage(t, repo, "a.go", "package a\n")
	cmd := echoForm + " && git commit -F - <<'EOF'\nfeat: a\n\nRisk: none\nEOF"
	allowedRun(t, repo, cmd, "toolu_h1")
	if got := postReport(t, repo, cmd, "toolu_h1"); !strings.Contains(got, riskLineInMessage) || !strings.Contains(got, amendRemovingRiskLine("Risk: none")) {
		t.Errorf("report: %q", got)
	}
	if again := postReport(t, repo, cmd, "toolu_h1"); again != "" {
		t.Errorf("reported twice: %q", again)
	}
}

func TestARiskLineCarriedFromATrailerCommitIsAllowedAndReportedOnceAfterItLands(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	stage(t, repo, "a.go", "package a\n")
	commitAMinuteAgo(t, repo, "-m", "feat: a", "-m", "Risk: none")
	postReport(t, repo, "git status", "toolu_n0")
	for i, c := range []struct{ file, cmd string }{
		{"", echoForm + " && git commit --amend --no-edit"},
		{"b.go", echoForm + " && git commit -C HEAD"},
	} {
		if c.file != "" {
			stage(t, repo, c.file, "package b\n")
		}
		id := fmt.Sprintf("toolu_n%d", i+1)
		before := headOf(t, repo)
		allowedRun(t, repo, c.cmd, id)
		if headOf(t, repo) == before {
			t.Fatalf("%s: HEAD did not move", c.cmd)
		}
		if got := postReport(t, repo, c.cmd, id); !strings.Contains(got, riskLineInMessage) || !strings.Contains(got, amendRemovingRiskLine("Risk: none")) {
			t.Errorf("%s: report: %q", c.cmd, got)
		}
		if again := postReport(t, repo, c.cmd, id); again != "" {
			t.Errorf("%s: reported twice: %q", c.cmd, again)
		}
	}
}

func TestTheEchoAmendTheReportNamesDeclaresACommitThatLandedWithoutOne(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	stage(t, repo, "a.go", "package a\n")
	commitAMinuteAgo(t, repo, "-m", "feat: a")
	fix := echoForm + " && git commit --amend --no-edit"
	if got := postReport(t, repo, "git ci -m x", "toolu_l0"); !strings.Contains(got, noDeclaration) || !strings.Contains(got, `echo "Risk: ..." && git commit --amend --no-edit`) {
		t.Fatalf("report: %q", got)
	}
	before := headOf(t, repo)
	allowedRun(t, repo, fix, "toolu_l1")
	if headOf(t, repo) == before {
		t.Fatalf("%s: HEAD did not move", fix)
	}
	if got := postReport(t, repo, fix, "toolu_l1"); got != "" {
		t.Errorf("after the fix: %q", got)
	}
	if d, found := declOf(t, storeOf(t, repo), headOf(t, repo)); !found || len(d.Items) != 0 {
		t.Errorf("stored for the amended commit: %+v, %v", d, found)
	}
}

func TestALandedRootCommitIsReportedOnlyWithAHighRiskPathAndAMergeNever(t *testing.T) {
	readme := newRepo(t)
	stage(t, readme, "README.md", "# d\n")
	gitIn(t, readme, "commit", "-q", "-m", "chore: init")
	if got := postReport(t, readme, "git ci", "toolu_r1"); strings.Contains(got, noDeclaration) {
		t.Errorf("root README commit: %q", got)
	}
	auth := newRepo(t)
	if err := os.MkdirAll(filepath.Join(auth, "auth"), 0o755); err != nil {
		t.Fatal(err)
	}
	stage(t, auth, "auth/a.go", "package a\n")
	gitIn(t, auth, "commit", "-q", "-m", "feat: init")
	if got := postReport(t, auth, "git ci", "toolu_r2"); !strings.Contains(got, noDeclaration) {
		t.Errorf("root auth commit: %q", got)
	}
	merged := repoOnBranch(t, "feat/demo")
	gitIn(t, merged, "switch", "-q", "-c", "side")
	stage(t, merged, "b.go", "package b\n")
	gitIn(t, merged, "commit", "-q", "-m", "feat: b")
	gitIn(t, merged, "switch", "-q", "feat/demo")
	stage(t, merged, "a.go", "package a\n")
	gitIn(t, merged, "commit", "-q", "-m", "feat: a")
	gitIn(t, merged, "merge", "-q", "--no-ff", "-m", "chore: merge side", "side")
	if got := postReport(t, merged, "git merge side", "toolu_m1"); strings.Contains(got, noDeclaration) {
		t.Errorf("merge commit: %q", got)
	}
}

func TestRiskLineFormsAndAWrappedCommitAreRefusedAndAMergeConclusionIsNot(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	stage(t, repo, "a.go", "package a\n")
	for _, cmd := range []string{
		echoForm + ` && git commit -m "feat: a" --trailer "risk : none"`,
		echoForm + ` && git commit -m "feat: a" --trailer "Risk:"`,
		echoForm + ` && git commit -m "feat: a" -m "  risk: none"`,
		echoForm + ` && git -c x=y commit -m "feat: a" --trailer "Risk: none"`,
	} {
		if got := runPreToolUseBash(t, repo, cmd, ""); !strings.Contains(got, riskLineInMessage) || !strings.Contains(got, echoForm) {
			t.Errorf("%s: %q", cmd, got)
		}
	}
	wrapped := `bash -c 'git commit -m "feat: a"'`
	if got := runPreToolUseBash(t, repo, wrapped, ""); !strings.Contains(got, noDeclaration) || !strings.Contains(got, echoForm) {
		t.Errorf("%s: %q", wrapped, got)
	}
	gitIn(t, repo, "commit", "-q", "-m", "feat: a")
	gitIn(t, repo, "switch", "-q", "-c", "side")
	stage(t, repo, "b.go", "package b\n")
	gitIn(t, repo, "commit", "-q", "-m", "feat: b")
	gitIn(t, repo, "switch", "-q", "feat/demo")
	stage(t, repo, "c.go", "package c\n")
	gitIn(t, repo, "commit", "-q", "-m", "feat: c")
	gitIn(t, repo, "merge", "-q", "--no-ff", "--no-commit", "side")
	if got := runPreToolUseBash(t, repo, "git commit --no-edit", ""); got != "" {
		t.Errorf("merge conclusion with --no-edit: %q", got)
	}
}
