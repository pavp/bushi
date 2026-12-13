package claude

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// hookTrace runs one pre-tool-use-bash call on command and returns git's trace of the processes it started.
func hookTrace(t *testing.T, repo, command string) string {
	t.Helper()
	trace := filepath.Join(t.TempDir(), "trace")
	t.Setenv("GIT_TRACE", trace)
	runPreToolUseBash(t, repo, command, "")
	os.Unsetenv("GIT_TRACE")
	data, err := os.ReadFile(trace)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

// pathQueries are the repository path lookups one hook call needs once per directory.
var pathQueries = []string{
	"git rev-parse --show-toplevel\n",
	"git rev-parse --path-format=absolute --git-common-dir\n",
	"git rev-parse --absolute-git-dir\n",
}

func TestOneHookCallAsksGitForEachRepositoryPathOnce(t *testing.T) {
	withBushiConfig(t)
	// The memo is per directory: a cwd through a symlink (macOS's /var) and the top level git resolves
	// it to are two, so the test works in the resolved path, as Claude Code's own cwd is.
	repo, err := filepath.EvalSymlinks(repoOnBranch(t, "feat/x"))
	if err != nil {
		t.Fatal(err)
	}
	commitFile(t, repo, "a.go", "package a\n", "feat: add a")
	if err := os.WriteFile(filepath.Join(repo, "b.go"), []byte("package a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "add", "b.go")
	command := `echo "Risk: none" && git commit -m "feat: add b"`
	for call := 1; call <= 2; call++ {
		trace := hookTrace(t, repo, command)
		for _, q := range pathQueries {
			if n := strings.Count(trace, "built-in: "+q); n > 1 {
				t.Errorf("call %d: %q ran %d times", call, strings.TrimSpace(q), n)
			}
		}
		// A later call asks again: what one call learned never reaches the next.
		if !strings.Contains(trace, "built-in: "+pathQueries[0]) {
			t.Errorf("call %d never asked for the top level:\n%s", call, trace)
		}
	}
}

// headQueries are the lookups of HEAD, the branch, refs and worktrees one hook call needs once per directory.
var headQueries = []string{
	"git rev-parse --verify --quiet HEAD\n",
	"git rev-parse HEAD\n",
	"git rev-parse --abbrev-ref HEAD\n",
	"git symbolic-ref --quiet --short HEAD\n",
	"git rev-parse --verify --quiet refs/heads/feat/x\n",
	"git worktree list --porcelain\n",
}

func TestOneHookCallAsksGitForHeadBranchRefsAndWorktreesOnce(t *testing.T) {
	withBushiConfig(t)
	repo, err := filepath.EvalSymlinks(repoOnBranch(t, "feat/x"))
	if err != nil {
		t.Fatal(err)
	}
	commitFile(t, repo, "a.go", "package a\n", "feat: add a")
	if err := os.WriteFile(filepath.Join(repo, "b.go"), []byte("package a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "add", "b.go")
	trace := hookTrace(t, repo, `echo "Risk: none" && git commit -m "feat: add b"`)
	asked := false
	for _, q := range headQueries {
		n := strings.Count(trace, "built-in: "+q)
		if n > 1 {
			t.Errorf("%q ran %d times", strings.TrimSpace(q), n)
		}
		asked = asked || n > 0
	}
	if !asked {
		t.Errorf("the call asked none of the HEAD queries:\n%s", trace)
	}
}

func TestAHookCallSeesTheBranchSwitchedSinceTheLastCall(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	stage(t, repo, "a.txt", "a\n")
	putDoc(t, repo, "demo", hookDoc)
	command := `echo "Risk: none" && git commit -m "feat: a"`
	for _, step := range []struct {
		branch string
		denied bool
	}{{"feat/demo", false}, {"main", true}, {"feat/demo", false}} {
		if out, err := exec.Command("git", "-C", repo, "switch", "-q", step.branch).CombinedOutput(); err != nil {
			t.Fatalf("git switch: %v %s", err, out)
		}
		got := runPreToolUseBash(t, repo, command, "")
		if denied := strings.Contains(got, "default branch main"); denied != step.denied {
			t.Errorf("on %s: denied %v, want %v: %q", step.branch, denied, step.denied, got)
		}
	}
}

func TestASubagentStartCallAsksGitForTheCommonDirOnce(t *testing.T) {
	withBushiConfig(t)
	repo, err := filepath.EvalSymlinks(repoOnBranch(t, "feat/x"))
	if err != nil {
		t.Fatal(err)
	}
	trace := filepath.Join(t.TempDir(), "trace")
	t.Setenv("GIT_TRACE", trace)
	raw, _ := json.Marshal(map[string]any{"cwd": repo, "session_id": "s1", "agent_id": "a1", "agent_type": "bushi-verifier"})
	if err := SubagentStart(bytes.NewReader(raw), io.Discard); err != nil {
		t.Fatal(err)
	}
	os.Unsetenv("GIT_TRACE")
	data, err := os.ReadFile(trace)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(data), "built-in: "+pathQueries[1]); n != 1 {
		t.Errorf("%q ran %d times, want 1", strings.TrimSpace(pathQueries[1]), n)
	}
}
