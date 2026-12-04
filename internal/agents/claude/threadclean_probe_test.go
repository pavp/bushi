package claude

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/pavp/bushi/internal/threads"
)

func probeGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	c := exec.Command("git", append([]string{"-C", dir}, args...)...)
	if out, err := c.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
}

func probeRepo(t *testing.T) (string, string) {
	base := t.TempDir()
	root := filepath.Join(base, "repo")
	os.MkdirAll(root, 0o755)
	probeGit(t, root, "init", "-q", "-b", "main")
	probeGit(t, root, "-c", "user.email=a@b", "-c", "user.name=a", "commit", "-q", "--allow-empty", "-m", "x")
	return base, root
}

// F1: user's own locked worktree on thread branch after thread wt deleted+pruned -> clean must not refuse.
func TestRemovableWorktreeLeavesAUsersLockedWorktreeOnAPrunedThreadBranch(t *testing.T) {
	base, root := probeRepo(t)
	T := filepath.Join(base, "z-thread")
	probeGit(t, root, "worktree", "add", "-q", "-b", "feat-1-a", T)
	os.RemoveAll(T)
	probeGit(t, root, "worktree", "prune")
	U := filepath.Join(base, "a-user")
	probeGit(t, root, "worktree", "add", "-q", U, "feat-1-a")
	probeGit(t, root, "worktree", "lock", U)
	err := removableWorktree(root, threads.State{Worktree: T, Branches: []string{"feat-1-a"}}, false)
	t.Logf("F1 err=%v", err)
	if err != nil {
		t.Fatal("F1 refused")
	}
}

// F2: two branches, user's unlocked wt on branch 1 listed first, thread's locked deleted wt on branch 2 -> refuse.
func TestRemovableWorktreeRefusesALockedDeletedWorktreeListedLast(t *testing.T) {
	base, root := probeRepo(t)
	U := filepath.Join(base, "a-user")
	probeGit(t, root, "worktree", "add", "-q", "-b", "feat-1-a", U)
	T := filepath.Join(base, "z-thread")
	probeGit(t, root, "worktree", "add", "-q", "-b", "feat-2-b", T)
	probeGit(t, root, "worktree", "lock", T)
	os.RemoveAll(T)
	out, _ := exec.Command("git", "-C", root, "worktree", "list").Output()
	t.Logf("%s", out)
	err := removableWorktree(root, threads.State{Worktree: T, Branches: []string{"feat-1-a", "feat-2-b"}}, false)
	t.Logf("F2 err=%v", err)
	if err == nil {
		t.Fatal("F2 not refused")
	}
}

// F2 variant: user's LOCKED existing wt on branch 1 listed first -> still refuses for the thread's (not user's path).
func TestRemovableWorktreeNamesTheThreadsLockWhenAUsersIsLockedToo(t *testing.T) {
	base, root := probeRepo(t)
	U := filepath.Join(base, "a-user")
	probeGit(t, root, "worktree", "add", "-q", "-b", "feat-1-a", U)
	probeGit(t, root, "worktree", "lock", U)
	T := filepath.Join(base, "z-thread")
	probeGit(t, root, "worktree", "add", "-q", "-b", "feat-2-b", T)
	probeGit(t, root, "worktree", "lock", T)
	os.RemoveAll(T)
	err := removableWorktree(root, threads.State{Worktree: T, Branches: []string{"feat-1-a", "feat-2-b"}}, false)
	t.Logf("F2b err=%v", err)
	if err == nil {
		t.Fatal("F2b not refused")
	}
}

// N1: locked thread worktree deleted -> refuse.
func TestRemovableWorktreeRefusesALockedDeletedWorktree(t *testing.T) {
	base, root := probeRepo(t)
	T := filepath.Join(base, "thread")
	probeGit(t, root, "worktree", "add", "-q", "-b", "feat-1-a", T)
	probeGit(t, root, "worktree", "lock", T)
	os.RemoveAll(T)
	err := removableWorktree(root, threads.State{Worktree: T, Branches: []string{"feat-1-a"}}, false)
	t.Logf("N1 err=%v", err)
	if err == nil {
		t.Fatal("N1 not refused")
	}
}

// Dangling link: recorded through a link L -> T, T deleted, locked -> refuse.
func TestRemovableWorktreeRefusesALockedDeletedWorktreeThroughALink(t *testing.T) {
	base, root := probeRepo(t)
	real := filepath.Join(base, "real")
	os.MkdirAll(real, 0o755)
	os.Symlink(real, filepath.Join(base, "lnk"))
	T := filepath.Join(base, "lnk", "thread")
	probeGit(t, root, "worktree", "add", "-q", "-b", "feat-1-a", T)
	probeGit(t, root, "worktree", "lock", T)
	os.RemoveAll(filepath.Join(real, "thread"))
	out, _ := exec.Command("git", "-C", root, "worktree", "list").Output()
	t.Logf("%s", out)
	err := removableWorktree(root, threads.State{Worktree: T, Branches: []string{"feat-1-a"}}, false)
	t.Logf("Link err=%v", err)
	if err == nil {
		t.Fatal("link not refused")
	}
}

// Dangling link variant 2: the link target dir itself removed (link dangles).
func TestRemovableWorktreeRefusesALockedWorktreeBehindADanglingLink(t *testing.T) {
	base, root := probeRepo(t)
	real := filepath.Join(base, "real")
	os.MkdirAll(real, 0o755)
	os.Symlink(real, filepath.Join(base, "lnk"))
	T := filepath.Join(base, "lnk", "thread")
	probeGit(t, root, "worktree", "add", "-q", "-b", "feat-1-a", T)
	probeGit(t, root, "worktree", "lock", T)
	os.RemoveAll(real)
	err := removableWorktree(root, threads.State{Worktree: T, Branches: []string{"feat-1-a"}}, false)
	t.Logf("Link2 err=%v", err)
	if err == nil {
		t.Fatal("link2 not refused")
	}
}

// Unlocked deleted thread wt -> no refusal (prune path).
func TestRemovableWorktreeAcceptsAnUnlockedDeletedWorktree(t *testing.T) {
	base, root := probeRepo(t)
	T := filepath.Join(base, "thread")
	probeGit(t, root, "worktree", "add", "-q", "-b", "feat-1-a", T)
	os.RemoveAll(T)
	err := removableWorktree(root, threads.State{Worktree: T, Branches: []string{"feat-1-a"}}, false)
	t.Logf("Unlocked err=%v", err)
	if err != nil {
		t.Fatal("unlocked refused")
	}
}
