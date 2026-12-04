package threads

import (
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"testing"
)

func gitT(t *testing.T, dir string, args ...string) {
	t.Helper()
	if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
}

func put(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// envRepo is a repository with ignored files, a .worktreeinclude naming some, and a linked worktree.
func envRepo(t *testing.T) (root, wt string) {
	t.Helper()
	root = t.TempDir()
	gitT(t, root, "init", "-q")
	put(t, filepath.Join(root, ".gitignore"), ".env*\nCLAUDE.local.md\nconfig/local.json\nbuild/\n")
	put(t, filepath.Join(root, ".worktreeinclude"), ".env\nconfig/local.json\nnotes.txt\n")
	put(t, filepath.Join(root, "main.go"), "package main\n")
	gitT(t, root, "add", ".")
	gitT(t, root, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "init")
	put(t, filepath.Join(root, ".env"), "KEY=secret\n")
	put(t, filepath.Join(root, ".env.prod"), "KEY=prod\n")
	put(t, filepath.Join(root, "config", "local.json"), "{}\n")
	put(t, filepath.Join(root, "notes.txt"), "untracked, not ignored\n")
	put(t, filepath.Join(root, "build", "out.bin"), "x")
	put(t, filepath.Join(root, "CLAUDE.local.md"), "my notes\n")
	wt = filepath.Join(t.TempDir(), "wt")
	gitT(t, root, "worktree", "add", "-q", "-b", "feat/x-2-two", wt)
	return root, wt
}

func TestCopyEnvironmentCopiesIgnoredIncludedFilesAndLocalInstructions(t *testing.T) {
	root, wt := envRepo(t)
	got, err := CopyEnvironment(root, wt)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(got)
	if want := []string{".env", "CLAUDE.local.md", "config/local.json"}; !slices.Equal(got, want) {
		t.Fatalf("copied %v, want %v", got, want)
	}
	for _, p := range got {
		data, err := os.ReadFile(filepath.Join(wt, p))
		src, _ := os.ReadFile(filepath.Join(root, p))
		if err != nil || string(data) != string(src) {
			t.Fatalf("%s = %q, %v", p, data, err)
		}
		if fi, _ := os.Stat(filepath.Join(wt, p)); fi.Mode().Perm() != 0o600 {
			t.Errorf("%s mode %v, want the source's 0600", p, fi.Mode().Perm())
		}
	}
	for _, p := range []string{".env.prod", "notes.txt", "build/out.bin"} {
		if _, err := os.Stat(filepath.Join(wt, p)); !os.IsNotExist(err) {
			t.Errorf("%s copied though .worktreeinclude does not name it or git does not ignore it", p)
		}
	}
	if out, _ := exec.Command("git", "-C", wt, "status", "--porcelain").Output(); len(out) != 0 {
		t.Fatalf("the thread's tree is not clean after the copy:\n%s", out)
	}
}

func TestCopyEnvironmentNeverOverwritesAFile(t *testing.T) {
	root, wt := envRepo(t)
	put(t, filepath.Join(wt, ".env"), "KEY=thread\n")
	got, err := CopyEnvironment(root, wt)
	if err != nil {
		t.Fatal(err)
	}
	if slices.Contains(got, ".env") {
		t.Fatalf("reported .env as copied over the thread's own: %v", got)
	}
	if data, _ := os.ReadFile(filepath.Join(wt, ".env")); string(data) != "KEY=thread\n" {
		t.Fatalf(".env = %q, overwritten", data)
	}
}

func TestCopyEnvironmentWithoutIncludeOrLocalInstructionsCopiesNothing(t *testing.T) {
	root, wt := envRepo(t)
	for _, p := range []string{".worktreeinclude", "CLAUDE.local.md"} {
		if err := os.Remove(filepath.Join(root, p)); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := CopyEnvironment(root, wt); err != nil || len(got) != 0 {
		t.Fatalf("CopyEnvironment = %v, %v", got, err)
	}
}

func TestEnvNamesTheThreadItsPathsAndItsOwnPortsAndProject(t *testing.T) {
	env := Env("/src/My Repo", "/trees/my-repo/feat-x-2-two", 2, 41110)
	want := map[string]string{
		"BUSHI_THREAD":         "2",
		"BUSHI_ROOT_PATH":      "/src/My Repo",
		"BUSHI_WORKTREE_PATH":  "/trees/my-repo/feat-x-2-two",
		"BUSHI_PORT":           "41110",
		"BUSHI_DB_SUFFIX":      "_t2",
		"COMPOSE_PROJECT_NAME": "my-repo-2",
	}
	for k, v := range want {
		if env[k] != v {
			t.Errorf("%s = %q, want %q", k, env[k], v)
		}
	}
	if len(env) != len(want) {
		t.Errorf("env = %v", env)
	}
}

func TestFreePortBlockSkipsABlockWithAPortInUse(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	busy := l.Addr().(*net.TCPAddr).Port
	got, err := FreePortBlock(busy - 3)
	if err != nil {
		t.Fatal(err)
	}
	if got < busy-3 || got <= busy && busy < got+10 {
		t.Fatalf("block %d-%d starts before %d or holds the busy port %d", got, got+9, busy-3, busy)
	}
	for p := got; p < got+10; p++ {
		l, err := net.Listen("tcp", "127.0.0.1:"+strconv.Itoa(p))
		if err != nil {
			t.Fatalf("port %d of the block is not free: %v", p, err)
		}
		l.Close()
	}
}
