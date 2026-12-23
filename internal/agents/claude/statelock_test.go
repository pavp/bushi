package claude

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
)

// TestStateWriterProcess is the child process of the concurrent-writer tests; it does nothing on its own.
func TestStateWriterProcess(t *testing.T) {
	cwd := os.Getenv("BUSHI_TEST_WRITER_CWD")
	switch os.Getenv("BUSHI_TEST_WRITER") {
	case "plan":
		if err := recordPlan(cwd, os.Getenv("BUSHI_TEST_WRITER_DOC"), "s1", "test"); err != nil {
			t.Fatal(err)
		}
	case "verifier":
		recordVerifierStart(cwd, os.Getenv("BUSHI_TEST_WRITER_ID"))
	case "verdict":
		recordVerdict(cwd, os.Getenv("BUSHI_TEST_WRITER_ID"), os.Getenv("BUSHI_TEST_WRITER_REPORT"))
	case "prompt":
		if err := answerPlan(cwd, "s1", os.Getenv("BUSHI_TEST_WRITER_PROMPT")); err != nil {
			t.Fatal(err)
		}
	case "gate":
		stateDir, _ := configDir()
		if _, err := planWaits(cwd, stateDir, "s1", "edit", "pre-tool-use-edit"); err != nil {
			t.Fatal(err)
		}
	case "session":
		addSessionLines(os.Getenv("BUSHI_TEST_WRITER_DIR"), sessionEdits, "s1", strconv.Itoa(os.Getpid()))
	default:
		t.Skip("child process only")
	}
}

// planDoc writes the gate test plan, its first substack finished, as task name under dir and returns its path.
func planDoc(t *testing.T, dir, name string) string {
	t.Helper()
	doc := filepath.Join(dir, ".bushi", "tasks", name+".md")
	if err := os.MkdirAll(filepath.Dir(doc), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(doc, []byte(strings.Replace(substackGateDoc(true), "task: x", "task: "+name, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	return doc
}

// writeConcurrently runs one child process per env set, all at once, the way hooks of several worktrees do.
func writeConcurrently(t *testing.T, envs [][]string) {
	t.Helper()
	var wg sync.WaitGroup
	errs := make(chan string, len(envs))
	for _, env := range envs {
		wg.Add(1)
		go func(env []string) {
			defer wg.Done()
			c := exec.Command(os.Args[0], "-test.run=^TestStateWriterProcess$")
			c.Env = append(os.Environ(), env...)
			if out, err := c.CombinedOutput(); err != nil {
				errs <- fmt.Sprintf("%v: %s", err, out)
			}
		}(env)
	}
	wg.Wait()
	close(errs)
	for e := range errs {
		t.Error(e)
	}
}

func TestConcurrentPlanWritesKeepEveryPlan(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	const n = 30
	var envs [][]string
	for i := range n {
		doc := filepath.Join(repo, ".bushi", "tasks", fmt.Sprintf("x%d.md", i))
		src := strings.Replace(strings.Replace(gateDoc, "DELIVERY", "Stacked", 1), "task: x", fmt.Sprintf("task: x%d", i), 1)
		if err := os.MkdirAll(filepath.Dir(doc), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(doc, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
		envs = append(envs, []string{"BUSHI_TEST_WRITER=plan", "BUSHI_TEST_WRITER_CWD=" + repo, "BUSHI_TEST_WRITER_DOC=" + doc})
	}
	writeConcurrently(t, envs)
	file, _ := planGateFile(repo)
	st, err := loadPlanGate(file)
	if err != nil {
		t.Fatal(err)
	}
	if len(st) != n {
		t.Fatalf("plan gate state holds %d plans after %d concurrent writes, want %d", len(st), n, n)
	}
}

func TestConcurrentVerifierStartsAreAllKept(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	const n = 30
	var envs [][]string
	for i := range n {
		envs = append(envs, []string{"BUSHI_TEST_WRITER=verifier", "BUSHI_TEST_WRITER_CWD=" + repo, fmt.Sprintf("BUSHI_TEST_WRITER_ID=agent-%d", i)})
	}
	writeConcurrently(t, envs)
	file, _ := verifierFile(repo)
	if got := len(loadVerifier(file).Started); got != n {
		t.Fatalf("verifier state holds %d starts after %d concurrent launches, want %d", got, n, n)
	}
}

func TestConcurrentVerdictsAreAllKept(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	head, _ := gitOutput(repo, "rev-parse", "HEAD")
	const n = 15
	var envs [][]string
	for i := range n {
		id := fmt.Sprintf("agent-%d", i)
		recordVerifierStart(repo, id)
		envs = append(envs, []string{"BUSHI_TEST_WRITER=verdict", "BUSHI_TEST_WRITER_CWD=" + repo, "BUSHI_TEST_WRITER_ID=" + id, "BUSHI_TEST_WRITER_REPORT=Verified: " + head + "\nVerdict: pass\n"})
	}
	writeConcurrently(t, envs)
	file, _ := verifierFile(repo)
	st := loadVerifier(file)
	if len(st.Verdicts) != n || len(st.Started) != 0 {
		t.Fatalf("verifier state holds %d verdicts and %d starts after %d concurrent verdicts, want %d and 0", len(st.Verdicts), len(st.Started), n, n)
	}
}

func TestConcurrentPromptsAreAllKept(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	doc := planDoc(t, repo, "x")
	if err := recordPlan(repo, doc, "s1", "test"); err != nil {
		t.Fatal(err)
	}
	const n = 15
	var envs [][]string
	for i := range n {
		envs = append(envs, []string{"BUSHI_TEST_WRITER=prompt", "BUSHI_TEST_WRITER_CWD=" + repo, fmt.Sprintf("BUSHI_TEST_WRITER_PROMPT=prompt number %d", i)})
	}
	writeConcurrently(t, envs)
	file, _ := planGateFile(repo)
	st, err := loadPlanGate(file)
	if err != nil {
		t.Fatal(err)
	}
	if got := len(st[realPath(doc)].SubstackPrompts); got != n {
		t.Fatalf("plan gate state keeps %d prompts after %d concurrent prompts, want %d", got, n, n)
	}
}

func TestALockThatCannotBeTakenStillWrites(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	gate, _ := planGateFile(repo)
	verifier, _ := verifierFile(repo)
	for _, f := range []string{gate, verifier} {
		if err := os.MkdirAll(f+".lock", 0o755); err != nil {
			t.Fatal(err)
		}
	}
	doc := planDoc(t, repo, "x")
	if err := recordPlan(repo, doc, "s1", "test"); err != nil {
		t.Fatal(err)
	}
	if err := answerPlan(repo, "s1", "hello there"); err != nil {
		t.Fatal(err)
	}
	stateDir, _ := configDir()
	if _, err := planWaits(repo, stateDir, "s1", "edit", "pre-tool-use-edit"); err != nil {
		t.Fatal(err)
	}
	recordVerifierStart(repo, "running")
	head := passOn(t, repo, "a")
	if st, err := loadPlanGate(gate); err != nil || len(st) != 1 || len(st[realPath(doc)].SubstackPrompts) != 1 {
		t.Fatalf("plan gate state %v (%v), want one plan keeping one prompt", st, err)
	}
	if !slices.Contains(verdictHeads(t, repo), head) {
		t.Fatal("the verdict was not recorded")
	}
	if got := len(loadVerifier(verifier).Started); got != 1 {
		t.Fatalf("verifier state holds %d running verifiers, want 1", got)
	}
}

func TestEveryWriterInTwoWorktreesAtOnceKeepsEveryEntry(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/a")
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/b", wt)
	main := planDoc(t, repo, "main")
	if err := recordPlan(repo, main, "s1", "test"); err != nil {
		t.Fatal(err)
	}
	heads := map[string]string{repo: passOn(t, repo, "a"), wt: passOn(t, wt, "b")}
	var envs [][]string
	for i := range 8 {
		for j, d := range []string{repo, wt} {
			envs = append(envs,
				[]string{"BUSHI_TEST_WRITER=plan", "BUSHI_TEST_WRITER_CWD=" + d, "BUSHI_TEST_WRITER_DOC=" + planDoc(t, d, fmt.Sprintf("p%d-%d", i, j))},
				[]string{"BUSHI_TEST_WRITER=gate", "BUSHI_TEST_WRITER_CWD=" + d},
				[]string{"BUSHI_TEST_WRITER=session", "BUSHI_TEST_WRITER_CWD=" + d, "BUSHI_TEST_WRITER_DIR=" + os.Getenv("CLAUDE_CONFIG_DIR")})
			id := fmt.Sprintf("v-%d-%d", i, j)
			recordVerifierStart(d, id)
			envs = append(envs, []string{"BUSHI_TEST_WRITER=verdict", "BUSHI_TEST_WRITER_CWD=" + d, "BUSHI_TEST_WRITER_ID=" + id, "BUSHI_TEST_WRITER_REPORT=Verified: " + heads[d] + "\nVerdict: pass\n"})
		}
		envs = append(envs,
			[]string{"BUSHI_TEST_WRITER=prompt", "BUSHI_TEST_WRITER_CWD=" + repo, fmt.Sprintf("BUSHI_TEST_WRITER_PROMPT=prompt %d", i)},
			[]string{"BUSHI_TEST_WRITER=verifier", "BUSHI_TEST_WRITER_CWD=" + repo, fmt.Sprintf("BUSHI_TEST_WRITER_ID=s-%d", i)})
	}
	done := make(chan struct{})
	go func() { writeConcurrently(t, envs); close(done) }()
	select {
	case <-done:
	case <-time.After(90 * time.Second):
		t.Fatal("the writers did not finish within 90s; a lock is held twice")
	}
	gate, _ := planGateFile(repo)
	st, err := loadPlanGate(gate)
	if err != nil {
		t.Fatal(err)
	}
	if len(st) != 17 || len(st[realPath(main)].SubstackPrompts) != 8 {
		t.Fatalf("plan gate state holds %d plans and %d prompts, want 17 and 8", len(st), len(st[realPath(main)].SubstackPrompts))
	}
	dir, _ := configDir()
	if got := len(sessionLines(dir, sessionEdits, "s1")); got != 16 {
		t.Fatalf("the session keeps %d edits, want 16", got)
	}
	verifier, _ := verifierFile(repo)
	if vs := loadVerifier(verifier); len(vs.Verdicts) != 18 || len(vs.Started) != 8 {
		t.Fatalf("verifier state holds %d verdicts and %d running verifiers, want 18 and 8", len(vs.Verdicts), len(vs.Started))
	}
}

// passOn records a passing verdict on HEAD of dir after committing on its branch.
func passOn(t *testing.T, dir, id string) string {
	t.Helper()
	if out, err := exec.Command("git", "-C", dir, "-c", "user.email=t@example.invalid", "-c", "user.name=t", "commit", "-q", "--allow-empty", "-m", id).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	head, _ := gitOutput(dir, "rev-parse", "HEAD")
	recordVerifierStart(dir, id)
	recordVerdict(dir, id, "Verified: "+head+"\nVerdict: pass\n")
	return head
}

func verdictHeads(t *testing.T, repo string) []string {
	t.Helper()
	file, _ := verifierFile(repo)
	var heads []string
	for _, v := range loadVerifier(file).Verdicts {
		heads = append(heads, v.Head)
	}
	return heads
}

func TestEachBranchKeepsItsLatestTwentyVerdicts(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/a")
	a := passOn(t, repo, "a")
	gitIn(t, repo, "switch", "-q", "-c", "feat/b")
	var b []string
	for i := range 25 {
		b = append(b, passOn(t, repo, fmt.Sprintf("b%d", i)))
	}
	heads := verdictHeads(t, repo)
	if !slices.Contains(heads, a) {
		t.Fatal("feat/a's verdict was dropped by feat/b's")
	}
	if len(heads) != 21 || !slices.Equal(heads[1:], b[5:]) {
		t.Fatalf("kept %d verdicts, want feat/a's and feat/b's latest 20", len(heads))
	}
}

func TestAVerdictOfABranchOpenInAWorktreeOutlivesTheOverallCap(t *testing.T) {
	vs := []verdict{{Branch: "feat/open", Head: "open"}}
	for i := range verdictsKept + 5 {
		vs = append(vs, verdict{Branch: fmt.Sprintf("feat/other-%d", i), Head: fmt.Sprintf("other-%d", i)})
	}
	kept := keepVerdicts(vs, map[string]bool{"feat/open": true})
	if len(kept) != verdictsKept {
		t.Fatalf("kept %d verdicts, want %d", len(kept), verdictsKept)
	}
	if kept[0].Head != "open" {
		t.Fatalf("the verdict of the branch open in a worktree was dropped by the overall cap; oldest kept is %q", kept[0].Head)
	}
	if want := fmt.Sprintf("other-%d", 6); kept[1].Head != want {
		t.Fatalf("oldest kept closed verdict is %q, want %q: the cap drops the oldest closed ones", kept[1].Head, want)
	}
}

func TestRecordingAVerdictPastTheOverallCapKeepsTheVerdictOfABranchOpenInAWorktree(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/base")
	linked := filepath.Join(t.TempDir(), "linked")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/open", linked)
	kept := passOn(t, linked, "open")
	file, _ := verifierFile(repo)
	st := loadVerifier(file)
	for i := range verdictsKept {
		st.Verdicts = append(st.Verdicts, verdict{Head: fmt.Sprintf("%040d", i), Pass: true, Branch: fmt.Sprintf("feat/gone-%d", i)})
	}
	saveVerifier(file, st)
	passOn(t, repo, "base")
	heads := verdictHeads(t, repo)
	if !slices.Contains(heads, kept) {
		t.Fatal("recording a verdict past the overall cap dropped the verdict of the branch open in a worktree")
	}
	if len(heads) != verdictsKept {
		t.Fatalf("kept %d verdicts, want %d", len(heads), verdictsKept)
	}
	verifier, _ := verifierFile(linked)
	if _, commits, _ := unverified(linked, loadVerifier(verifier), "HEAD"); len(commits) != 0 {
		t.Fatalf("the linked worktree has %d unverified commits after a pass on its HEAD", len(commits))
	}
}
