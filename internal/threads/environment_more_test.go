package threads

import (
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"syscall"
	"testing"
)

// includeRepo is a repository with one commit, the given .gitignore and .worktreeinclude, a linked worktree
// and a directory outside both.
func includeRepo(t *testing.T, ignore, include string) (root, wt, outside string) {
	t.Helper()
	root, outside = t.TempDir(), t.TempDir()
	gitT(t, root, "init", "-q")
	put(t, filepath.Join(root, ".gitignore"), ignore)
	put(t, filepath.Join(root, ".worktreeinclude"), include)
	put(t, filepath.Join(root, "main.go"), "package main\n")
	gitT(t, root, "add", ".")
	gitT(t, root, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "init")
	wt = filepath.Join(t.TempDir(), "wt")
	gitT(t, root, "worktree", "add", "-q", "-b", "feat/p", wt)
	return root, wt, outside
}

func TestACopyNeverWritesThroughASymlinkedDirectoryOfTheThreadsBranch(t *testing.T) {
	root, wt, outside := includeRepo(t, "config/local.json\n", "config/local.json\n")
	if err := os.Symlink(outside, filepath.Join(wt, "config")); err != nil {
		t.Fatal(err)
	}
	gitT(t, wt, "add", "config")
	gitT(t, wt, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "link")
	put(t, filepath.Join(root, "config", "local.json"), "SECRET")
	got, err := CopyEnvironment(root, wt)
	if err != nil || len(got) != 0 {
		t.Fatalf("CopyEnvironment = %v, %v; want nothing copied", got, err)
	}
	if _, err := os.Stat(filepath.Join(outside, "local.json")); err == nil {
		t.Fatal("wrote a secret outside the worktree")
	}
}

func TestACopyNeverFollowsASymlink(t *testing.T) {
	root, wt, outside := includeRepo(t, ".env\nCLAUDE.local.md\nsecrets\nsecrets/\n", ".env\nsecrets\nsecrets/\nsecrets/**\n")
	put(t, filepath.Join(outside, "s"), "OUTSIDE")
	put(t, filepath.Join(outside, "d", "k"), "OUTSIDE")
	for link, target := range map[string]string{".env": "s", "CLAUDE.local.md": "s", "secrets": "d"} {
		if err := os.Symlink(filepath.Join(outside, target), filepath.Join(root, link)); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := CopyEnvironment(root, wt); err != nil || len(got) != 0 {
		t.Fatalf("copied through a symlinked source: %v, %v", got, err)
	}
	root2, wt2, outside2 := includeRepo(t, ".env\n", ".env\n")
	put(t, filepath.Join(root2, ".env"), "SECRET")
	if err := os.Symlink(filepath.Join(outside2, "target"), filepath.Join(wt2, ".env")); err != nil {
		t.Fatal(err)
	}
	if _, err := CopyEnvironment(root2, wt2); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(outside2, "target")); err == nil {
		t.Fatal("wrote through a dangling symlink in the worktree")
	}
}

func TestACopyKeepsTheSourcesModeWhateverTheUmask(t *testing.T) {
	old := syscall.Umask(0o022)
	defer syscall.Umask(old)
	root, wt, _ := includeRepo(t, "*.m\n", "*.m\n")
	modes := map[string]os.FileMode{"a.m": 0o600, "b.m": 0o644, "c.m": 0o755, "d.m": 0o664, "e.m": 0o400, "f.m": 0o777}
	for n, m := range modes {
		put(t, filepath.Join(root, n), "x")
		if err := os.Chmod(filepath.Join(root, n), m); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := CopyEnvironment(root, wt); err != nil {
		t.Fatal(err)
	}
	for n, m := range modes {
		if fi, err := os.Stat(filepath.Join(wt, n)); err != nil || fi.Mode().Perm() != m {
			t.Errorf("%s: %v, want mode %v", n, err, m)
		}
	}
}

func TestAnUnreadableSourceFailsAndLeavesNoPartialFile(t *testing.T) {
	root, wt, _ := includeRepo(t, "*.f\n", "*.f\n")
	put(t, filepath.Join(root, "a.f"), "x")
	if err := os.Chmod(filepath.Join(root, "a.f"), 0o200); err != nil {
		t.Fatal(err)
	}
	if _, err := CopyEnvironment(root, wt); err == nil {
		t.Error("no error for an unreadable source")
	}
	if _, err := os.Lstat(filepath.Join(wt, "a.f")); err == nil {
		t.Error("a partial copy was left")
	}
}

func TestOnlyIgnoredUntrackedFilesTheIncludeNamesAreCopied(t *testing.T) {
	root, wt, _ := includeRepo(t, ".env*\nCLAUDE.local.md\n", ".env*\n!.env.keep\n../escape\n/etc/passwd\n")
	put(t, filepath.Join(root, ".env.track"), "T")
	gitT(t, root, "add", "-f", ".env.track")
	gitT(t, root, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "tracked")
	put(t, filepath.Join(root, ".env.keep"), "K")
	put(t, filepath.Join(root, ".env.a"), "A")
	if got, err := CopyEnvironment(root, wt); err != nil || !slices.Equal(got, []string{".env.a"}) {
		t.Fatalf("CopyEnvironment = %v, %v; want [.env.a]", got, err)
	}
	root2, wt2, _ := includeRepo(t, "x\n", "x\n")
	put(t, filepath.Join(root2, "CLAUDE.local.md"), "n")
	if got, err := CopyEnvironment(root2, wt2); err != nil || len(got) != 0 {
		t.Fatalf("copied a CLAUDE.local.md git does not ignore: %v, %v", got, err)
	}
}

func TestOddFileNamesAreCopiedExactly(t *testing.T) {
	root, wt, _ := includeRepo(t, "*.sec\n", "*.sec\n")
	names := []string{"-x.sec", "a\nb.sec", "sp ace.sec", "ü.sec", "dir with space/\"q\".sec", "*.sec"}
	for _, n := range names {
		put(t, filepath.Join(root, n), n)
	}
	if _, err := CopyEnvironment(root, wt); err != nil {
		t.Fatal(err)
	}
	for _, n := range names {
		if b, err := os.ReadFile(filepath.Join(wt, n)); err != nil || string(b) != n {
			t.Errorf("%q: %q, %v", n, b, err)
		}
	}
	if out, _ := exec.Command("git", "-C", wt, "status", "--porcelain").Output(); len(out) != 0 {
		t.Errorf("the thread's tree is not clean:\n%s", out)
	}
}

func TestAPortBusyOnAnyLocalAddressIsNotFree(t *testing.T) {
	for _, addr := range []string{"0.0.0.0:0", "[::]:0", "[::1]:0"} {
		l, err := net.Listen("tcp", addr)
		if err != nil {
			t.Logf("%s unavailable here: %v", addr, err)
			continue
		}
		busy := l.Addr().(*net.TCPAddr).Port
		if got, err := FreePortBlock(busy); err == nil && got <= busy && busy < got+10 {
			t.Errorf("%s: block %d holds port %d", addr, got, busy)
		}
		l.Close()
	}
}

// commitLink commits link in the worktree as a symlink to target.
func commitLink(t *testing.T, wt, link, target string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(filepath.Join(wt, link)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, filepath.Join(wt, link)); err != nil {
		t.Fatal(err)
	}
	gitT(t, wt, "add", "-A")
	gitT(t, wt, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "link")
}

func TestNoSymlinkedDirectoryOfTheBranchLeadsACopyOutside(t *testing.T) {
	empty := func(t *testing.T, dir string) {
		t.Helper()
		if entries, _ := os.ReadDir(dir); len(entries) != 0 {
			t.Fatalf("wrote outside the worktree: %v", entries)
		}
	}
	t.Run("nested", func(t *testing.T) {
		root, wt, outside := includeRepo(t, "a/b/\n", "a/b/**\n")
		commitLink(t, wt, "a/b", outside)
		put(t, filepath.Join(root, "a", "b", "s.json"), "S")
		put(t, filepath.Join(root, "a", "b", "c", "d.json"), "D")
		if got, err := CopyEnvironment(root, wt); err != nil || len(got) != 0 {
			t.Fatalf("CopyEnvironment = %v, %v", got, err)
		}
		empty(t, outside)
	})
	t.Run("deep under a top-level link", func(t *testing.T) {
		root, wt, outside := includeRepo(t, "config/\n", "config/**\n")
		commitLink(t, wt, "config", outside)
		put(t, filepath.Join(root, "config", "sub", "deep", "k"), "K")
		if got, err := CopyEnvironment(root, wt); err != nil || len(got) != 0 {
			t.Fatalf("CopyEnvironment = %v, %v", got, err)
		}
		empty(t, outside)
	})
	t.Run("relative", func(t *testing.T) {
		root, wt, _ := includeRepo(t, "config/\n", "config/**\n")
		escape := filepath.Join(filepath.Dir(wt), "escape")
		if err := os.Mkdir(escape, 0o755); err != nil {
			t.Fatal(err)
		}
		commitLink(t, wt, "config", "../escape")
		put(t, filepath.Join(root, "config", "x"), "x")
		if _, err := CopyEnvironment(root, wt); err != nil {
			t.Fatal(err)
		}
		empty(t, escape)
	})
	t.Run("dangling", func(t *testing.T) {
		root, wt, outside := includeRepo(t, "config/\n", "config/**\n")
		target := filepath.Join(outside, "missing")
		commitLink(t, wt, "config", target)
		put(t, filepath.Join(root, "config", "x"), "x")
		if got, err := CopyEnvironment(root, wt); err != nil || len(got) != 0 {
			t.Fatalf("CopyEnvironment = %v, %v", got, err)
		}
		if _, err := os.Lstat(target); !os.IsNotExist(err) {
			t.Fatalf("created the link's target: %v", err)
		}
	})
}

func TestARealDirectoryStillGetsItsCopy(t *testing.T) {
	root, wt, _ := includeRepo(t, "config/\n", "config/**\n")
	put(t, filepath.Join(root, "config", "x"), "x")
	got, err := CopyEnvironment(root, wt)
	if err != nil || !slices.Equal(got, []string{"config/x"}) {
		t.Fatalf("CopyEnvironment = %v, %v", got, err)
	}
	if b, _ := os.ReadFile(filepath.Join(wt, "config", "x")); string(b) != "x" {
		t.Fatalf("config/x = %q", b)
	}
}
