package claude

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/taskdoc"
)

// Regression tests for branches bound to or born from a task branch, precedence and detached HEAD.

func bindBranchByHand(t *testing.T, repo, doc, branch string) {
	t.Helper()
	file, ok := planGateFile(repo)
	if !ok {
		t.Fatal("no plan gate file")
	}
	var st map[string]map[string]any
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &st); err != nil {
		t.Fatal(err)
	}
	key := realPath(doc)
	a, ok := st[key]
	if !ok {
		t.Fatalf("gate state lacks %s: %s", key, data)
	}
	a["branches"] = []string{branch}
	out, _ := json.Marshal(st)
	if err := os.WriteFile(file, out, 0o644); err != nil {
		t.Fatal(err)
	}
}

func moveBaseCommitPastCI(t *testing.T, repo, doc string) string {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(repo, ".github", "workflows"), 0o755); err != nil {
		t.Fatal(err)
	}
	stage(t, repo, ".github/workflows/ci.yml", "on: push\n")
	gitIn(t, repo, "commit", "-q", "-m", "ci: add workflow")
	base := shortRef(t, repo, "HEAD")
	src, err := os.ReadFile(doc)
	if err != nil {
		t.Fatal(err)
	}
	moved := regexp.MustCompile("(?m)^base-commit: .*$").ReplaceAllString(string(src), "base-commit: "+base)
	if err := os.WriteFile(doc, []byte(moved), 0o644); err != nil {
		t.Fatal(err)
	}
	return base
}

func stopAfterCleanWork(t *testing.T, cwd, session string) hookOutput {
	t.Helper()
	runSessionStart(t, map[string]any{"session_id": session, "cwd": cwd, "source": "startup"})
	if err := os.WriteFile(filepath.Join(cwd, "a.go"), []byte("package a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return runStop(t, map[string]any{"session_id": session, "cwd": cwd, "last_assistant_message": "Fixed it; Risk: none, nothing shared.", "stop_hook_active": false})
}

// a branch born from the task branch gets the document's budget at commit time.
func TestBornBranchCommitOverBudgetIsRefused(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", approvedReply)
	gitIn(t, repo, "switch", "-q", "-c", "other")
	stage(t, repo, "a.go", strings.Repeat("x\n", 421))
	got := runPreToolUseBash(t, repo, "echo \"Risk: none\" && git commit -m \"feat: a\"", "")
	if !strings.Contains(got, "budget of 400") || !strings.Contains(got, realPath(doc)) {
		t.Errorf("born branch over budget: %q", got)
	}
}

// a branch bound in plan-gate.json gets the document's size report.
func TestBoundBranchSizeReport(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", approvedReply)
	gitIn(t, repo, "switch", "-q", "--detach", "main")
	gitIn(t, repo, "switch", "-q", "-c", "free")
	bindBranchByHand(t, repo, doc, "free")
	if gd := gateDocument(repo); gd != realPath(doc) {
		t.Fatalf("fixture: gate document %q", gd)
	}
	stage(t, repo, "a.go", strings.Repeat("x\n", 421))
	recordPreCheck(repo, false)
	gitIn(t, repo, "commit", "-q", "-m", "feat: a")
	got := runSizeHook(t, map[string]any{"cwd": repo, "tool_name": "Bash", "tool_input": map[string]any{"command": "git commit -m a"}})
	if !strings.Contains(got, "budget of 400") || !strings.Contains(got, realPath(doc)) {
		t.Errorf("bound branch size report: %q", got)
	}
}

// a linked worktree's own copy (budget: exception) wins over the main checkout's budget.
func TestOwnCopyBudgetWinsInALinkedWorktree(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", approvedReply)
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/x-2-two", wt, "feat/x")
	src, err := os.ReadFile(doc)
	if err != nil {
		t.Fatal(err)
	}
	wdoc := filepath.Join(wt, ".bushi", "tasks", "x.md")
	if err := os.MkdirAll(filepath.Dir(wdoc), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(wdoc, []byte(strings.Replace(string(src), "budget: 400", "budget: exception", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	stage(t, wt, "a.go", strings.Repeat("x\n", 421))
	if got := runPreToolUseBash(t, wt, "echo \"Risk: none\" && git commit -m \"feat: a\"", ""); strings.Contains(got, "budget of") {
		t.Errorf("main checkout's budget applied over the worktree's own exception: %q", got)
	}
}

// detached HEAD in a linked worktree without a document gets no budget refusal.
func TestDetachedLinkedWorktreeGetsNoBudget(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", approvedReply)
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", "--detach", wt, "feat/x")
	stage(t, wt, "a.go", strings.Repeat("x\n", 421))
	if got := runPreToolUseBash(t, wt, "echo \"Risk: none\" && git commit -m \"feat: a\"", ""); strings.Contains(got, "budget of") {
		t.Errorf("detached HEAD resolved a budget: %q", got)
	}
}

// Stop on a born branch measures from the document's base-commit.
func TestStopOnABornBranchUsesTheDocumentsBaseCommit(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", approvedReply)
	moveBaseCommitPastCI(t, repo, doc)
	gitIn(t, repo, "switch", "-q", "-c", "other")
	if got := stopAfterCleanWork(t, repo, "s9"); got.Decision != "" || got.SystemMessage != "" {
		t.Errorf("born branch Stop checked work before base-commit: %+v", got)
	}
}

// the worktree's own copy's base-commit wins over the main checkout's.
func TestStopInALinkedWorktreeUsesItsOwnCopysBaseCommit(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", approvedReply)
	src, err := os.ReadFile(doc)
	if err != nil {
		t.Fatal(err)
	}
	moveBaseCommitPastCI(t, repo, doc)
	// The main checkout's document keeps the old base-commit.
	if err := os.WriteFile(doc, src, 0o644); err != nil {
		t.Fatal(err)
	}
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/x-2-two", wt, "feat/x")
	wdoc := filepath.Join(wt, ".bushi", "tasks", "x.md")
	if err := os.MkdirAll(filepath.Dir(wdoc), 0o755); err != nil {
		t.Fatal(err)
	}
	moved := regexp.MustCompile("(?m)^base-commit: .*$").ReplaceAllString(string(src), "base-commit: "+shortRef(t, repo, "feat/x"))
	if err := os.WriteFile(wdoc, []byte(moved), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := stopAfterCleanWork(t, wt, "s8"); got.Decision != "" || got.SystemMessage != "" {
		t.Errorf("own copy's base-commit lost to the main checkout's: %+v", got)
	}
}

// Detached HEAD in a linked worktree: Stop sees the CI change (merge-base fallback), as before.
func TestStopDetachedLinkedWorktreeFallsBack(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", approvedReply)
	moveBaseCommitPastCI(t, repo, doc)
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", "--detach", wt, "feat/x")
	if got := stopAfterCleanWork(t, wt, "s7"); got.Decision != "block" || !strings.Contains(got.Reason, ".github/workflows/ci.yml") {
		t.Errorf("detached HEAD did not fall back to the merge-base: %+v", got)
	}
}

// verifier coverage on a born branch starts at the document's base-commit.
func TestVerifierBoundaryOnABornBranch(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", approvedReply)
	base := moveBaseCommitPastCI(t, repo, doc)
	gitIn(t, repo, "switch", "-q", "-c", "other")
	if b, _, _ := unverified(repo, verifierState{}, "HEAD"); b != base {
		t.Errorf("boundary %q want %q", b, base)
	}
	gitIn(t, repo, "switch", "-q", "--detach", "HEAD")
	if b, _, _ := unverified(repo, verifierState{}, "HEAD"); b == base {
		t.Errorf("detached HEAD used the document's base-commit %q", b)
	}
}

// PreCompact on a born branch keeps the document.
func TestPreCompactOnABornBranch(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", approvedReply)
	gitIn(t, repo, "switch", "-q", "-c", "other")
	if got := runPreCompact(t, map[string]any{"cwd": repo, "session_id": "s2", "trigger": "auto"}); !strings.Contains(got, "the task document "+realPath(doc)) {
		t.Errorf("PreCompact on a born branch: %q", got)
	}
}

// the missing notice still fires in the checkout that lost its own document.
func TestMissingNoticeStillFiresForTheOwnDocument(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", approvedReply)
	src, err := os.ReadFile(doc)
	if err != nil {
		t.Fatal(err)
	}
	if err := taskdoc.Backup(repo, doc, src); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(repo, ".bushi")); err != nil {
		t.Fatal(err)
	}
	got := runSessionStart(t, map[string]any{"cwd": repo, "session_id": "s2", "source": "startup"})
	if !strings.Contains(got, "is missing") || !strings.Contains(got, "cp ") {
		t.Errorf("missing notice lost: %q", got)
	}
}

// a bound branch gets the announcement.
func TestSessionStartOnABoundBranch(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", approvedReply)
	gitIn(t, repo, "switch", "-q", "--detach", "main")
	gitIn(t, repo, "switch", "-q", "-c", "free")
	bindBranchByHand(t, repo, doc, "free")
	if got := runSessionStart(t, map[string]any{"cwd": repo, "session_id": "s2", "source": "startup"}); !strings.Contains(got, "Active task document for branch free: "+realPath(doc)) {
		t.Errorf("bound branch: %q", got)
	}
}

func TestNewConsumersAreReadOnly(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", approvedReply)
	gitIn(t, repo, "switch", "-q", "-c", "other")
	file, _ := planGateFile(repo)
	before, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	runSessionStart(t, map[string]any{"cwd": repo, "session_id": "s2", "source": "startup"})
	runPreCompact(t, map[string]any{"cwd": repo, "session_id": "s2", "trigger": "auto"})
	runStop(t, map[string]any{"session_id": "s2", "cwd": repo, "last_assistant_message": "ok; Risk: none, nothing shared.", "stop_hook_active": false})
	stateDir, _ := configDir()
	_ = sizeProblem(repo, stateDir, commitCall{})
	unverified(repo, verifierState{}, "HEAD")
	after, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Errorf("gate state changed:\n%s\n---\n%s", before, after)
	}
}
