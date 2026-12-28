package worktree

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/testgit"
)

func TestMain(m *testing.M) {
	testgit.PreferReal()
	os.Exit(m.Run())
}

func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	args = append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.invalid"}, args...)
	out, err := exec.Command("git", args...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
	return string(out)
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

// checkouts is a main checkout with local files, and a linked worktree made from it.
func checkouts(t *testing.T) (root, wt string) {
	t.Helper()
	root = filepath.Join(t.TempDir(), "main")
	put(t, filepath.Join(root, ".gitignore"), ".env*\n!.env.example\nconfig/local.json\nnode_modules/\n")
	put(t, filepath.Join(root, ".env.example"), "KEY=\n")
	put(t, filepath.Join(root, "api", "main.go"), "package main\n")
	runGit(t, root, "init", "-q", "-b", "main")
	runGit(t, root, "add", ".")
	runGit(t, root, "commit", "-q", "-m", "init")
	put(t, filepath.Join(root, ".env.local"), "KEY=root\n")
	put(t, filepath.Join(root, "api", ".env"), "KEY=api\n")
	put(t, filepath.Join(root, "config", "local.json"), "{}\n")
	put(t, filepath.Join(root, "node_modules", "pkg", ".env"), "KEY=package\n")
	put(t, filepath.Join(root, "notes.txt"), "untracked, not ignored\n")
	wt = filepath.Join(t.TempDir(), "wt")
	runGit(t, root, "worktree", "add", "-q", "-b", "feat/x", wt)
	return root, wt
}

func copies(t *testing.T, dir string, want ...string) {
	t.Helper()
	got, err := CopyIgnored(dir)
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(got)
	if !slices.Equal(got, want) {
		t.Fatalf("copied %q, want %q", got, want)
	}
}

func content(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func TestCopiesIgnoredEnvFilesToTheSamePath(t *testing.T) {
	root, wt := checkouts(t)
	if err := os.Chmod(filepath.Join(root, "api", ".env"), 0o640); err != nil {
		t.Fatal(err)
	}
	copies(t, filepath.Join(wt, "api"), ".env.local", "api/.env")
	for path, want := range map[string]struct {
		body string
		mode os.FileMode
	}{".env.local": {"KEY=root\n", 0o600}, "api/.env": {"KEY=api\n", 0o640}} {
		if got := content(t, filepath.Join(wt, path)); got != want.body {
			t.Errorf("%s = %q, want %q", path, got, want.body)
		}
		if fi, err := os.Stat(filepath.Join(wt, path)); err != nil || fi.Mode().Perm() != want.mode {
			t.Errorf("%s: mode %v, %v, want %v", path, fi.Mode().Perm(), err, want.mode)
		}
	}
	if out := runGit(t, wt, "status", "--porcelain"); out != "" {
		t.Errorf("the worktree is not clean:\n%s", out)
	}
	copies(t, wt)
}

func TestNeverOverwritesAFile(t *testing.T) {
	_, wt := checkouts(t)
	put(t, filepath.Join(wt, ".env.local"), "KEY=own\n")
	copies(t, wt, "api/.env")
	if got := content(t, filepath.Join(wt, ".env.local")); got != "KEY=own\n" {
		t.Errorf("overwritten: %q", got)
	}
}

func TestTheIncludeFileDecidesInstead(t *testing.T) {
	root, wt := checkouts(t)
	put(t, filepath.Join(root, ".worktreeinclude"), "config/*.json\nnotes.txt\n.env.example\n")
	copies(t, wt, "config/local.json")
	put(t, filepath.Join(root, ".worktreeinclude"), "")
	if err := os.Remove(filepath.Join(wt, "config", "local.json")); err != nil {
		t.Fatal(err)
	}
	copies(t, wt)
}

func TestLeavesOutWhatTheWorktreesBranchDoesNotIgnore(t *testing.T) {
	_, wt := checkouts(t)
	put(t, filepath.Join(wt, ".gitignore"), ".env\n")
	copies(t, wt, "api/.env")
}

func TestLeavesOutWhatOnlyTheWorktreesBranchIgnores(t *testing.T) {
	root, wt := checkouts(t)
	put(t, filepath.Join(root, ".worktreeinclude"), "notes.txt\n.env.local\n")
	put(t, filepath.Join(wt, ".gitignore"), ".env*\nnotes.txt\n")
	copies(t, wt, ".env.local")
}

func TestMakesADirectoryAsClosedAsItsSource(t *testing.T) {
	root, wt := checkouts(t)
	put(t, filepath.Join(root, "keys", "dev", ".env"), "KEY=dev\n")
	if err := os.Chmod(filepath.Join(root, "keys"), 0o700); err != nil {
		t.Fatal(err)
	}
	copies(t, wt, ".env.local", "api/.env", "keys/dev/.env")
	if fi, err := os.Stat(filepath.Join(wt, "keys")); err != nil || fi.Mode().Perm() != 0o700 {
		t.Errorf("mode %v, %v, want 0700", fi.Mode().Perm(), err)
	}
}

func TestAFileItCannotReadStopsNoOther(t *testing.T) {
	root, wt := checkouts(t)
	if err := os.Chmod(filepath.Join(root, ".env.local"), 0); err != nil {
		t.Fatal(err)
	}
	got, err := CopyIgnored(wt)
	if !slices.Equal(got, []string{"api/.env"}) || err == nil || !strings.Contains(err.Error(), ".env.local") {
		t.Errorf("copied %q, error %v", got, err)
	}
}

func TestFollowsNoSymlink(t *testing.T) {
	root, wt := checkouts(t)
	outside := t.TempDir()
	put(t, filepath.Join(outside, "vault"), "KEY=vault\n")
	if err := os.Symlink(filepath.Join(outside, "vault"), filepath.Join(root, ".env.link")); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(filepath.Join(wt, "api")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(wt, "api")); err != nil {
		t.Fatal(err)
	}
	copies(t, wt, ".env.local")
	if _, err := os.Lstat(filepath.Join(outside, ".env")); !os.IsNotExist(err) {
		t.Errorf("wrote outside the worktree: %v", err)
	}
}

func TestCopiesNothingOutsideALinkedWorktree(t *testing.T) {
	root, wt := checkouts(t)
	bare := filepath.Join(t.TempDir(), "bare.git")
	runGit(t, root, "clone", "-q", "--bare", root, bare)
	linked := filepath.Join(t.TempDir(), "linked")
	runGit(t, bare, "worktree", "add", "-q", linked, "main")
	// Git lists the git directory of this one where the main checkout goes.
	apart := filepath.Join(t.TempDir(), "apart")
	runGit(t, root, "clone", "-q", "--separate-git-dir", filepath.Join(t.TempDir(), "apart.git"), root, apart)
	for _, dir := range []string{root, t.TempDir(), linked, apart, filepath.Join(wt, "gone")} {
		copies(t, dir)
	}
}

func TestAnIncludeFileThatMatchesTooMuchCopiesNothing(t *testing.T) {
	root, wt := checkouts(t)
	for i := range maxFiles + 1 {
		put(t, filepath.Join(root, "node_modules", "pkg", fmt.Sprint(i)), "x")
	}
	put(t, filepath.Join(root, ".worktreeinclude"), "node_modules/\n.env.local\n")
	got, err := CopyIgnored(wt)
	if err == nil || !strings.Contains(err.Error(), ".worktreeinclude") || len(got) != 0 {
		t.Fatalf("copied %d files, error %v", len(got), err)
	}
	if _, err := os.Stat(filepath.Join(wt, ".env.local")); !os.IsNotExist(err) {
		t.Errorf("copied a part: %v", err)
	}
}

func TestLeavesOutTheFilesOfWorktreesInsideTheCheckout(t *testing.T) {
	root, wt := checkouts(t)
	inside := filepath.Join(root, ".claude", "worktrees", "demo")
	runGit(t, root, "worktree", "add", "-q", "-b", "demo", inside)
	put(t, filepath.Join(inside, ".env.local"), "KEY=demo\n")
	copies(t, inside, "api/.env")
	for _, include := range []string{"", ".env*\n"} {
		if include != "" {
			put(t, filepath.Join(root, ".worktreeinclude"), include)
		}
		for _, p := range []string{".env.local", "api/.env"} {
			if err := os.RemoveAll(filepath.Join(wt, p)); err != nil {
				t.Fatal(err)
			}
		}
		if include == "" {
			copies(t, wt, ".env.local", "api/.env")
		} else {
			copies(t, wt, ".env.local", "api/.env", "node_modules/pkg/.env")
		}
	}
}
