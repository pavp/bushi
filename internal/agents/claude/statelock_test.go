package claude

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
)

// TestStateWriterProcess is the child process of the concurrent-writer tests; it does nothing on its own.
func TestStateWriterProcess(t *testing.T) {
	cwd := os.Getenv("BUSHI_TEST_WRITER_CWD")
	switch os.Getenv("BUSHI_TEST_WRITER") {
	case "plan":
		if err := recordPlan(cwd, os.Getenv("BUSHI_TEST_WRITER_DOC")); err != nil {
			t.Fatal(err)
		}
	case "verifier":
		recordVerifierStart(cwd, os.Getenv("BUSHI_TEST_WRITER_ID"))
	case "verdict":
		recordVerdict(cwd, os.Getenv("BUSHI_TEST_WRITER_ID"), os.Getenv("BUSHI_TEST_WRITER_REPORT"))
	case "prompt":
		if err := answerPlan(cwd, os.Getenv("BUSHI_TEST_WRITER_PROMPT")); err != nil {
			t.Fatal(err)
		}
	default:
		t.Skip("child process only")
	}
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
	doc := filepath.Join(repo, ".bushi", "tasks", "x.md")
	if err := os.MkdirAll(filepath.Dir(doc), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(doc, []byte(strings.Replace(gateDoc, "DELIVERY", "Stacked", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := recordPlan(repo, doc); err != nil {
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
	if got := len(st[realPath(doc)].Prompts); got != n {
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
	doc := filepath.Join(repo, ".bushi", "tasks", "x.md")
	if err := os.MkdirAll(filepath.Dir(doc), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(doc, []byte(strings.Replace(gateDoc, "DELIVERY", "Stacked", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := recordPlan(repo, doc); err != nil {
		t.Fatal(err)
	}
	recordVerifierStart(repo, "agent-1")
	if st, err := loadPlanGate(gate); err != nil || len(st) != 1 {
		t.Fatalf("plan gate state holds %d plans (%v), want 1", len(st), err)
	}
	if got := len(loadVerifier(verifier).Started); got != 1 {
		t.Fatalf("verifier state holds %d starts, want 1", got)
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
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/base")
	thread := filepath.Join(t.TempDir(), "thread")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/thread", thread)
	kept := passOn(t, thread, "thread")
	for i := range verdictsKept + 5 {
		gitIn(t, repo, "switch", "-q", "-c", fmt.Sprintf("feat/other-%d", i), "feat/base")
		passOn(t, repo, fmt.Sprintf("other-%d", i))
	}
	heads := verdictHeads(t, repo)
	if !slices.Contains(heads, kept) {
		t.Fatal("the open thread's verdict was dropped by the overall cap")
	}
	if len(heads) != verdictsKept {
		t.Fatalf("kept %d verdicts, want %d", len(heads), verdictsKept)
	}
}
