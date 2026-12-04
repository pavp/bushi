package claude

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/taskdoc"
	"github.com/pavp/bushi/internal/threads"
)

func gitC(t *testing.T, dir string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@e", "-c", "user.name=t"}, args...)...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func gateEntries(t *testing.T, repo string) map[string]planApproval {
	file, ok := planGateFile(repo)
	if !ok {
		t.Fatal("no gate file")
	}
	st, err := loadPlanGate(file)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

// P1: a task name with ../ in the coordinator's front matter.
func TestStartTaskNameCannotWriteOutsideTheWorktree(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	doc := filepath.Join(repo, ".bushi", "tasks", "x.md")
	writeGateDoc(t, repo, doc, strings.Replace(startDoc, "task: x", "task: ../../../escaped", 1))
	f := &fakeAdapter{root: t.TempDir()}
	_, err := StartThread(repo, 2, f)
	t.Logf("StartThread err: %v", err)
	esc := filepath.Join(f.root, "escaped.md")
	if _, serr := os.Stat(esc); serr == nil {
		t.Errorf("wrote %s outside the worktree", esc)
	}
	entries, _ := os.ReadDir(f.root)
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	t.Logf("left in worktree root: %v", names)
}

// P2: the feature branch commits .bushi as a symlink (git's .bushi/ exclude does not match a link).
func TestStartSymlinkedBushiDirNeverOverwritesTheCoordinatorsDocument(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	shared := t.TempDir()
	if err := os.Symlink(shared, filepath.Join(repo, ".bushi")); err != nil {
		t.Fatal(err)
	}
	gitC(t, repo, "add", ".bushi")
	gitC(t, repo, "commit", "-q", "-m", "link")
	doc := filepath.Join(repo, ".bushi", "tasks", "x.md")
	writeGateDoc(t, repo, doc, startDoc)
	userSays(t, repo, "yes, approved, chain")
	writeGateDoc(t, repo, doc, startDoc+approval(2, "yes, approved, chain")+"\n")
	before, _ := os.ReadFile(doc)
	f := &fakeAdapter{root: t.TempDir()}
	_, err := StartThread(repo, 2, f)
	t.Logf("StartThread err: %v", err)
	after, _ := os.ReadFile(doc)
	if string(before) != string(after) {
		t.Errorf("coordinator's document changed:\n%s", after)
	}
}

// P2b: relative .bushi link resolves outside the thread's worktree.
func TestStartRelativeSymlinkedBushiDirStaysInside(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	if err := os.Mkdir(filepath.Join(repo, "..", filepath.Base(repo)+"-shared"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("../"+filepath.Base(repo)+"-shared", filepath.Join(repo, ".bushi")); err != nil {
		t.Fatal(err)
	}
	gitC(t, repo, "add", ".bushi")
	gitC(t, repo, "commit", "-q", "-m", "link")
	doc := filepath.Join(repo, ".bushi", "tasks", "x.md")
	writeGateDoc(t, repo, doc, startDoc)
	userSays(t, repo, "yes, approved, chain")
	writeGateDoc(t, repo, doc, startDoc+approval(2, "yes, approved, chain")+"\n")
	f := &fakeAdapter{root: t.TempDir()}
	res, err := StartThread(repo, 2, f)
	t.Logf("StartThread err: %v doc %s", err, res.Document)
	outside := filepath.Join(f.root, "feat-x-2-two-shared", "tasks", "x.md")
	if _, serr := os.Stat(outside); serr == nil {
		t.Errorf("wrote %s outside the worktree", outside)
	}
}

// P3: a failure after the approval (an unreadable ignored file) leaves no worktree, branch, state or approval.
func TestStartFailureAfterApprovalLeavesNothing(t *testing.T) {
	repo, f := startRepo(t, true)
	os.WriteFile(filepath.Join(repo, ".gitignore"), []byte(".env\n"), 0o644)
	os.WriteFile(filepath.Join(repo, ".worktreeinclude"), []byte(".env\n"), 0o644)
	gitC(t, repo, "add", ".gitignore", ".worktreeinclude")
	gitC(t, repo, "commit", "-q", "-m", "ign")
	env := filepath.Join(repo, ".env")
	os.WriteFile(env, []byte("SECRET=1\n"), 0o000)
	defer os.Chmod(env, 0o600)
	before := gateEntries(t, repo)
	_, err := StartThread(repo, 2, f)
	if err == nil {
		t.Fatal("started")
	}
	t.Logf("err: %v", err)
	if e, _ := os.ReadDir(f.root); len(e) != 0 {
		t.Errorf("left %v", e)
	}
	if out := gitC(t, repo, "branch", "--list", "feat/x-*"); out != "" {
		t.Errorf("left branch %q", out)
	}
	if _, err := recorded(t, repo, 2); err == nil {
		t.Errorf("recorded")
	}
	after := gateEntries(t, repo)
	for k := range after {
		if _, ok := before[k]; !ok {
			t.Errorf("approval entry left: %s", k)
		}
	}
}

const sixDoc = `---
task: x
branch: feat/x
base: main
base-commit: BASE
test: go test ./...
created: 2026-12-04
budget: 400
budget-source: default
forecast: 500-700
delivery: chain
publish: substack
substacks: 2,4
slices:
  - 1 one T1
  - 2 two T2
  - 3 three T3
  - 4 four T4,T5
  - 5 five T6
  - 6 six T7
---

Goal.

## Specs

- S1 [test]: "x"

## Scope

- In: x.

## Tasks

- [ ] T1 S1 one: a. Route: inline.
- [ ] T2 S1 two: b. Route: inline.
- [ ] T3 S1 three: c. Route: inline.
- [ ] T4 S1 four: d. Route: inline.
- [?] T5 S1 four-b: e. Route: inline.
- [ ] T6 S1 five: f. Route: inline.
- [ ] T7 S1 six: g. Route: inline.

## Notes

## Log

- L1 2026-12-02 user: "x"
`

// sixThreads is sixDoc with one thread set per substack, each large enough to start beside the others.
func sixThreads() string {
	s := strings.Replace(sixDoc, "substacks: 2,4\n", "substacks: 2,4\nthreads: 1,2 3,4 5,6\n", 1)
	return strings.Replace(s, "## Notes\n", "## Slices\n\n- 1 200-300: a/**\n- 2 200-300: b/**\n- 3 200-300: c/**\n- 4 200-300: d/**\n- 5 200-300: e/**\n- 6 200-300: f/**\n\n## Notes\n", 1)
}

// P4: set 2 of three, approved through the coordinator; S2/S4 env.
func TestStartMiddleSetDocumentApprovalAndEnv(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	os.WriteFile(filepath.Join(repo, ".gitignore"), []byte("CLAUDE.local.md\n.env\nlocal.txt\n"), 0o644)
	os.WriteFile(filepath.Join(repo, ".worktreeinclude"), []byte(".env\nshared.txt\n"), 0o644)
	gitC(t, repo, "add", ".gitignore", ".worktreeinclude")
	gitC(t, repo, "commit", "-q", "-m", "ign")
	os.WriteFile(filepath.Join(repo, ".env"), []byte("S=1\n"), 0o640)
	os.WriteFile(filepath.Join(repo, "CLAUDE.local.md"), []byte("local\n"), 0o644)
	os.WriteFile(filepath.Join(repo, "local.txt"), []byte("no\n"), 0o644)
	os.WriteFile(filepath.Join(repo, "shared.txt"), []byte("untracked not ignored\n"), 0o644)
	doc := filepath.Join(repo, ".bushi", "tasks", "x.md")
	writeGateDoc(t, repo, doc, sixThreads())
	userSays(t, repo, "yes, approved, chain")
	writeGateDoc(t, repo, doc, sixThreads()+approval(2, "yes, approved, chain")+"\n")
	f := &fakeAdapter{root: t.TempDir()}
	res, err := StartThread(repo, 2, f)
	if err != nil {
		t.Fatal(err)
	}
	src, _ := os.ReadFile(res.Document)
	s := string(src)
	start := gitC(t, repo, "rev-parse", "--short", "feat/x")
	if !strings.Contains(s, "thread: 2\nslices:\n  - 3 three T3 "+start+"\n  - 4 four T4,T5\n---") {
		t.Errorf("rows:\n%s", s)
	}
	for _, bad := range []string{"T1 S1", "T2 S1", "T6 S1", "T7 S1", "substacks:", "publish:"} {
		if strings.Contains(s, bad) {
			t.Errorf("document holds %q", bad)
		}
	}
	for _, good := range []string{"- [ ] T3 S1", "- [ ] T4 S1", "- [?] T5 S1"} {
		if !strings.Contains(s, good) {
			t.Errorf("document lacks %q", good)
		}
	}
	if r := taskdoc.Check("x", src); len(r.Errors) > 0 {
		t.Errorf("does not validate: %v", r.Errors)
	}
	if res.Branch != "feat/x-3-three" {
		t.Errorf("branch %s", res.Branch)
	}
	if r := editRefusal(t, res.Worktree, "Edit", filepath.Join(res.Worktree, "c", "main.go")); r != "" {
		t.Errorf("refused: %s", r)
	}
	sp := f.launched[0]
	for _, k := range []string{"BUSHI_THREAD", "BUSHI_ROOT_PATH", "BUSHI_WORKTREE_PATH", "BUSHI_PORT", "BUSHI_DB_SUFFIX", "COMPOSE_PROJECT_NAME", "CLAUDE_CONFIG_DIR"} {
		if sp.Env[k] == "" {
			t.Errorf("env lacks %s", k)
		}
	}
	t.Logf("env %v copied %v", sp.Env, res.Copied)
	if strings.Join(res.Copied, ",") != ".env,CLAUDE.local.md" && strings.Join(res.Copied, ",") != "CLAUDE.local.md,.env" {
		t.Errorf("copied %v", res.Copied)
	}
	if fi, err := os.Stat(filepath.Join(res.Worktree, ".env")); err != nil || fi.Mode().Perm() != 0o640 {
		t.Errorf(".env copy %v %v", fi, err)
	}
	if st := gitC(t, res.Worktree, "status", "--porcelain"); st != "" {
		t.Errorf("thread tree dirty: %q", st)
	}
	// a thread document cannot start threads
	if _, err := StartThread(res.Worktree, 3, f); err == nil {
		t.Errorf("a thread started a thread")
	} else {
		t.Logf("thread-in-thread: %v", err)
	}
}

// P5: the coordinator's plan edited after approval: refused, nothing left, no gate entry.
func TestStartEditedPlanRefusedLeavesNothing(t *testing.T) {
	repo, f := startRepo(t, true)
	doc := filepath.Join(repo, ".bushi", "tasks", "x.md")
	src, _ := os.ReadFile(doc)
	os.WriteFile(doc, []byte(strings.Replace(string(src), "  - 2 two T2", "  - 2 two T1,T2", 1)), 0o644)
	before := gateEntries(t, repo)
	_, err := StartThread(repo, 2, f)
	t.Logf("err %v", err)
	if err == nil {
		t.Fatal("started")
	}
	if e, _ := os.ReadDir(f.root); len(e) != 0 {
		t.Errorf("left %v", e)
	}
	if out := gitC(t, repo, "branch", "--list", "feat/x-*"); out != "" {
		t.Errorf("left branch %q", out)
	}
	if len(f.launched) != 0 {
		t.Errorf("launched")
	}
	if _, err := recorded(t, repo, 2); err == nil {
		t.Errorf("recorded")
	}
	if len(gateEntries(t, repo)) != len(before) {
		t.Errorf("gate entries changed")
	}
}

// P6: ApproveThread refuses a hand-made thread document that adds a task from another substack.
func TestStartApproveThreadRefusesAForeignTask(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	doc := filepath.Join(repo, ".bushi", "tasks", "x.md")
	writeGateDoc(t, repo, doc, sixThreads())
	userSays(t, repo, "yes, approved, chain")
	writeGateDoc(t, repo, doc, sixThreads()+approval(2, "yes, approved, chain")+"\n")
	w := filepath.Join(t.TempDir(), "x.md")
	good, _, err := threadsWorker(t, doc)
	if err != nil {
		t.Fatal(err)
	}
	bad := strings.Replace(string(good), "- [ ] T3 S1", "- [ ] T6 S1 five: f. Route: inline.\n- [ ] T3 S1", 1)
	os.WriteFile(w, []byte(bad), 0o644)
	if err := ApproveThread(repo, doc, w); err == nil {
		t.Errorf("approved a foreign task")
	}
	bad2 := strings.Replace(string(good), "  - 3 three T3", "  - 3 three T3,T6", 1)
	os.WriteFile(w, []byte(bad2), 0o644)
	if err := ApproveThread(repo, doc, w); err == nil {
		t.Errorf("approved a widened row")
	}
}

func threadsWorker(t *testing.T, doc string) ([]byte, []taskdoc.SliceRow, error) {
	src, err := os.ReadFile(doc)
	if err != nil {
		return nil, nil, err
	}
	return threads.WorkerDocument(src, 2, "abc1234")
}

func vApproved(t *testing.T, repo, doc string) bool {
	e, ok := gateEntries(t, repo)[realPath(doc)]
	return ok && e.Approved
}

// V1: absolute .bushi link: the coordinator's approval must survive a refused start.
func TestStartVLinkedBushiKeepsCoordinatorApproval(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	shared := t.TempDir()
	os.Symlink(shared, filepath.Join(repo, ".bushi"))
	gitC(t, repo, "add", ".bushi")
	gitC(t, repo, "commit", "-q", "-m", "link")
	doc := filepath.Join(repo, ".bushi", "tasks", "x.md")
	writeGateDoc(t, repo, doc, startDoc)
	userSays(t, repo, "yes, approved, chain")
	writeGateDoc(t, repo, doc, startDoc+approval(2, "yes, approved, chain")+"\n")
	if !vApproved(t, repo, doc) {
		t.Fatal("setup: coordinator not approved")
	}
	f := &fakeAdapter{root: t.TempDir()}
	_, err := StartThread(repo, 2, f)
	t.Logf("err %v", err)
	if !vApproved(t, repo, doc) {
		t.Errorf("coordinator's plan approval was dropped by a refused start; coordinator edit refusal now: %q", editRefusal(t, repo, "Edit", filepath.Join(repo, "main.go")))
	}
}

// V2: task name valid but not the file name.
func TestStartVTaskNameDiffersFromFile(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	doc := filepath.Join(repo, ".bushi", "tasks", "x.md")
	writeGateDoc(t, repo, doc, strings.Replace(startDoc, "task: x", "task: y", 1))
	f := &fakeAdapter{root: t.TempDir()}
	_, err := StartThread(repo, 2, f)
	t.Logf("err %v", err)
	if err == nil {
		t.Errorf("started")
	}
	if e, _ := os.ReadDir(f.root); len(e) != 0 {
		t.Errorf("left %v", e)
	}
}

// V3: .bushi real, .bushi/tasks committed as an absolute link to an outside dir (coordinator on main-like layout).
func TestStartVTasksDirLinkWritesNothingOutside(t *testing.T) {
	repo, f := startRepo(t, true)
	out := t.TempDir()
	// commit the link on feat/x from a temporary worktree, so the coordinator keeps its real .bushi/tasks
	tmp := filepath.Join(t.TempDir(), "w")
	gitC(t, repo, "worktree", "add", "-q", "--detach", tmp, "feat/x")
	os.MkdirAll(filepath.Join(tmp, ".bushi"), 0o755)
	os.Symlink(out, filepath.Join(tmp, ".bushi", "tasks"))
	gitC(t, tmp, "add", "-f", ".bushi/tasks")
	gitC(t, tmp, "commit", "-q", "-m", "link")
	sha := gitC(t, tmp, "rev-parse", "HEAD")
	gitC(t, repo, "worktree", "remove", "--force", tmp)
	gitC(t, repo, "update-ref", "refs/heads/feat/x", sha)
	doc := filepath.Join(repo, ".bushi", "tasks", "x.md")
	before, _ := os.ReadFile(doc)
	_, err := StartThread(repo, 2, f)
	t.Logf("err %v", err)
	if e, _ := os.ReadDir(out); len(e) != 0 {
		t.Errorf("wrote outside: %v", e)
	}
	if after, _ := os.ReadFile(doc); string(after) != string(before) {
		t.Errorf("coordinator doc changed")
	}
	if !vApproved(t, repo, doc) {
		t.Errorf("coordinator approval dropped")
	}
}

// V4: .bushi/tasks/x.md committed as a link to an outside file (existing and dangling).
func TestStartVDocFileLinkWritesNothingOutside(t *testing.T) {
	for _, dangling := range []bool{false, true} {
		repo, f := startRepo(t, true)
		outDir := t.TempDir()
		target := filepath.Join(outDir, "victim.md")
		if !dangling {
			os.WriteFile(target, []byte("victim\n"), 0o644)
		}
		tmp := filepath.Join(t.TempDir(), "w")
		gitC(t, repo, "worktree", "add", "-q", "--detach", tmp, "feat/x")
		os.MkdirAll(filepath.Join(tmp, ".bushi", "tasks"), 0o755)
		os.Symlink(target, filepath.Join(tmp, ".bushi", "tasks", "x.md"))
		gitC(t, tmp, "add", "-f", ".bushi/tasks/x.md")
		gitC(t, tmp, "commit", "-q", "-m", "link")
		sha := gitC(t, tmp, "rev-parse", "HEAD")
		gitC(t, repo, "worktree", "remove", "--force", tmp)
		gitC(t, repo, "update-ref", "refs/heads/feat/x", sha)
		_, err := StartThread(repo, 2, f)
		t.Logf("dangling=%v err %v", dangling, err)
		got, rerr := os.ReadFile(target)
		if dangling && rerr == nil {
			t.Errorf("created %s outside", target)
		}
		if !dangling && string(got) != "victim\n" {
			t.Errorf("overwrote victim: %q", got)
		}
	}
}

// V5: a task document committed on the feature branch (regular file).
func TestStartVCommittedTaskDocument(t *testing.T) {
	repo, f := startRepo(t, true)
	gitC(t, repo, "add", "-f", ".bushi/tasks/x.md")
	gitC(t, repo, "commit", "-q", "-m", "doc")
	doc := filepath.Join(repo, ".bushi", "tasks", "x.md")
	_, err := StartThread(repo, 2, f)
	if err == nil || !strings.Contains(err.Error(), "already holds .bushi/tasks/x.md") {
		t.Fatalf("err = %v, want a refusal naming the committed task document", err)
	}
	if !vApproved(t, repo, doc) {
		t.Error("the coordinator's approval was dropped")
	}
	if e, _ := os.ReadDir(f.root); len(e) != 0 {
		t.Errorf("left %v", e)
	}
}

// V6: failure after approval through FreePortBlock-independent path: state already present for another task? use Create failure by a file where the threads dir goes.
func TestStartVCreateFailureDropsApproval(t *testing.T) {
	repo, f := startRepo(t, true)
	common := gitC(t, repo, "rev-parse", "--git-common-dir")
	if !filepath.IsAbs(common) {
		common = filepath.Join(repo, common)
	}
	entries, _ := os.ReadDir(filepath.Join(common, "bushi"))
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	t.Logf("bushi dir: %v", names)
	before := len(gateEntries(t, repo))
	// block the threads directory with a file
	os.WriteFile(filepath.Join(common, "bushi", "threads"), []byte("x"), 0o644)
	_, err := StartThread(repo, 2, f)
	t.Logf("err %v", err)
	if err == nil {
		t.Skip("Create did not fail")
	}
	if got := len(gateEntries(t, repo)); got != before {
		t.Errorf("gate entries %d -> %d", before, got)
	}
	if e, _ := os.ReadDir(f.root); len(e) != 0 {
		t.Errorf("left %v", e)
	}
}

func TestStartBVDocLinkToCoordinatorKeepsApproval(t *testing.T) {
	repo, f := startRepo(t, true)
	doc := filepath.Join(repo, ".bushi", "tasks", "x.md")
	before, _ := os.ReadFile(doc)
	tmp := filepath.Join(t.TempDir(), "w")
	gitC(t, repo, "worktree", "add", "-q", "--detach", tmp, "feat/x")
	os.MkdirAll(filepath.Join(tmp, ".bushi", "tasks"), 0o755)
	os.Symlink(doc, filepath.Join(tmp, ".bushi", "tasks", "x.md"))
	gitC(t, tmp, "add", "-f", ".bushi/tasks/x.md")
	gitC(t, tmp, "commit", "-q", "-m", "link")
	sha := gitC(t, tmp, "rev-parse", "HEAD")
	gitC(t, repo, "worktree", "remove", "--force", tmp)
	gitC(t, repo, "update-ref", "refs/heads/feat/x", sha)
	n := len(gateEntries(t, repo))
	_, err := StartThread(repo, 2, f)
	t.Logf("err %v", err)
	if err == nil {
		t.Fatal("started")
	}
	if !strings.Contains(err.Error(), ".bushi/tasks/x.md") {
		t.Errorf("message does not name the document: %v", err)
	}
	if !vApproved(t, repo, doc) {
		t.Error("coordinator approval dropped")
	}
	if got := len(gateEntries(t, repo)); got != n {
		t.Errorf("gate entries %d -> %d", n, got)
	}
	if after, _ := os.ReadFile(doc); string(after) != string(before) {
		t.Error("coordinator doc changed")
	}
	if e, _ := os.ReadDir(f.root); len(e) != 0 {
		t.Errorf("left %v", e)
	}
}

// P2: successful start then a second refused start (already recorded) keeps both approvals.
func TestStartBVRecordedRefusalKeepsApprovals(t *testing.T) {
	repo, f := startRepo(t, true)
	res, err := StartThread(repo, 2, f)
	if err != nil {
		t.Fatal(err)
	}
	doc := filepath.Join(repo, ".bushi", "tasks", "x.md")
	_, err = StartThread(repo, 2, f)
	t.Logf("second err %v", err)
	if err == nil {
		t.Fatal("second start accepted")
	}
	if !vApproved(t, repo, doc) || !vApproved(t, repo, res.Document) {
		t.Error("an approval was dropped")
	}
}
