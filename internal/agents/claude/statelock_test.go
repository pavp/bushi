package claude

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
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
