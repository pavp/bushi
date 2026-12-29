package claude

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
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

// placeQuestions are the lookups of a repository's paths and HEAD that nearly every hook call makes.
var placeQuestions = [][]string{
	{"rev-parse", "--show-toplevel"},
	{"rev-parse", "--path-format=absolute", "--git-common-dir"},
	{"rev-parse", "--absolute-git-dir"},
	{"rev-parse", "--git-dir"},
	{"rev-parse", "HEAD"},
	{"rev-parse", "--verify", "--quiet", "HEAD"},
	{"rev-parse", "--abbrev-ref", "HEAD"},
}

// placeCombined is the one git command that answers all of placeQuestions.
const placeCombined = "git rev-parse --show-toplevel --absolute-git-dir --git-dir --path-format=absolute --git-common-dir HEAD --abbrev-ref HEAD\n"

// placeProcesses counts the processes in trace that answer placeQuestions, together or one by one.
func placeProcesses(trace string) int {
	n := strings.Count(trace, "built-in: "+placeCombined)
	for _, q := range placeQuestions {
		n += strings.Count(trace, "built-in: git "+strings.Join(q, " ")+"\n")
	}
	return n
}

func TestACommitCheckAsksGitForPathsAndHeadInOneProcess(t *testing.T) {
	withBushiConfig(t)
	repo, err := filepath.EvalSymlinks(repoOnBranch(t, "feat/x"))
	if err != nil {
		t.Fatal(err)
	}
	commitFile(t, repo, "sub/a.go", "package a\n", "feat: add a")
	linked := filepath.Join(filepath.Dir(repo), "linked")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/y", linked)
	for _, root := range []string{repo, linked} {
		stage(t, root, "b.go", "package a\n")
		// The top level a subdirectory's answer names is asked about too, and shares that answer.
		for _, cwd := range []string{root, filepath.Join(root, "sub")} {
			trace := hookTrace(t, cwd, `echo "Risk: none" && git commit -m "feat: add b"`)
			t.Logf("%s: %d git processes", cwd, strings.Count(trace, "trace: built-in: git"))
			if n := placeProcesses(trace); n != 1 {
				t.Errorf("%s: %d processes answered the path and HEAD questions, want 1", cwd, n)
			}
		}
	}
}

func TestMemoAnswersEqualTheSeparateGitCommands(t *testing.T) {
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	at := func(name string) string { return filepath.Join(base, name) }
	repo := func(name string) string {
		gitIn(t, base, "init", "-q", "-b", "main", at(name))
		commitFile(t, at(name), "sub/a", "a\n", "a")
		return at(name)
	}
	main := repo("main")
	gitIn(t, base, "init", "-q", at("unborn"))
	gitIn(t, repo("orphan"), "switch", "-q", "--orphan", "new")
	gitIn(t, repo("detached"), "switch", "-q", "--detach")
	gitIn(t, base, "clone", "-q", "--bare", main, at("bare"))
	gitIn(t, main, "worktree", "add", "-q", "-b", "feat/y", at("linked"))
	gitIn(t, repo("super"), "-c", "protocol.file.allow=always", "submodule", "--quiet", "add", main, "mod")
	gitIn(t, repo("tagged"), "tag", "main")
	repo("new\nline")
	// Here git prints one line more for the path and one less for the ambiguous HEAD.
	gitIn(t, repo("headref"), "worktree", "add", "-q", "-b", "feat/z", at("parent\nline/linked"))
	gitIn(t, at("headref"), "update-ref", "refs/heads/HEAD", "HEAD")
	// The top level this one names is another repository.
	gitIn(t, repo("outer"), "init", "-q", at("outer/inner"))
	commitFile(t, at("outer/inner"), "sub/a", "a\n", "inner")
	gitIn(t, at("outer/inner"), "config", "core.worktree", at("outer"))
	if err := os.Symlink(filepath.Join(main, "sub"), at("link")); err != nil {
		t.Fatal(err)
	}
	check := func(dir string) {
		t.Helper()
		dirs := []string{dir}
		if top, err := gitOutput(dir, "rev-parse", "--show-toplevel"); err == nil {
			dirs = append(dirs, top)
		}
		code := func(err error) int {
			var exit *exec.ExitError
			if errors.As(err, &exit) {
				return exit.ExitCode()
			}
			return 0
		}
		reversed := slices.Clone(placeQuestions)
		slices.Reverse(reversed)
		for _, questions := range [][][]string{placeQuestions, reversed} {
			end := memoGit()
			got := map[string]gitResult{}
			for _, d := range dirs {
				for _, q := range questions {
					out, err := gitOutput(d, q...)
					got[d+strings.Join(q, " ")] = gitResult{out, err}
				}
			}
			end()
			for _, d := range dirs {
				for _, q := range questions {
					out, err := gitOutput(d, q...)
					g := got[d+strings.Join(q, " ")]
					if g.out != out || (g.err == nil) != (err == nil) || code(g.err) != code(err) {
						t.Errorf("from %q, git %v in %q: memo %q, %v; alone %q, %v", dir, q, d, g.out, g.err, out, err)
					}
				}
			}
		}
	}
	for _, name := range []string{".", "missing", "main", "main/sub", "main/.git", "unborn", "orphan", "detached", "bare", "linked", "linked/sub",
		"super/mod", "super/mod/sub", "super/.git/modules/mod", "tagged", "headref", "new\nline", "new\nline/sub", "parent\nline/linked", "outer/inner/sub", "link"} {
		check(at(name))
	}
	t.Setenv("GIT_DIR", "../.git")
	t.Setenv("GIT_WORK_TREE", "..")
	check(filepath.Join(main, "sub"))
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
		if placeProcesses(trace) == 0 {
			t.Errorf("call %d never asked for the repository's paths:\n%s", call, trace)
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
	if n := placeProcesses(string(data)); n != 1 {
		t.Errorf("%d processes asked for the repository's paths, want 1", n)
	}
}
