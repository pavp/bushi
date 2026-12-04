package claude

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/pavp/bushi/internal/threads"
)

func vSub(t *testing.T) string {
	sub := filepath.Join(t.TempDir(), "subrepo")
	gitC(t, filepath.Dir(sub), "init", "-q", sub)
	os.WriteFile(filepath.Join(sub, "s.txt"), []byte("s\n"), 0o644)
	gitC(t, sub, "add", ".")
	gitC(t, sub, "-c", "user.email=a@b", "-c", "user.name=a", "commit", "-q", "-m", "s")
	return sub
}

// V1: F1 submodule variant.
func TestThreadCleanV1SubmoduleRefusedNothingRemoved(t *testing.T) {
	repo, f := twoThreads(t)
	s1, _ := recorded(t, repo, 1)
	sub := vSub(t)
	gitC(t, s1.Worktree, "-c", "protocol.file.allow=always", "submodule", "add", "-q", sub, "sub")
	gitC(t, s1.Worktree, "commit", "-q", "-m", "sub")
	setState(t, repo, 1, threads.Ready, "")
	st0, g0 := cleanSnapshot(t, repo, 1)
	_, err := CleanThread(repo, 1, f)
	t.Logf("err=%v", err)
	if err == nil {
		t.Fatal("submodule worktree cleaned")
	}
	if _, e := os.Stat(s1.Worktree); e != nil {
		t.Fatal("worktree gone")
	}
	if _, e := os.Stat(s1.Document); e != nil {
		t.Fatal("thread doc gone")
	}
	assertNothingRemoved(t, repo, f, 1, st0, g0)
}

// V1b: coordinator has a checked-out submodule; thread worktree has none -> must clean.
func TestThreadCleanV1bCoordinatorSubmoduleNoFalseRefusal(t *testing.T) {
	repo, f := twoThreads(t)
	sub := vSub(t)
	gitC(t, repo, "-c", "protocol.file.allow=always", "submodule", "add", "-q", sub, "sub")
	gitC(t, repo, "commit", "-q", "-m", "sub")
	setState(t, repo, 1, threads.Ready, "")
	got, err := CleanThread(repo, 1, f)
	t.Logf("err=%v res=%+v", err, got)
	if err != nil {
		t.Fatal(err)
	}
}

// V1c: submodule in thread branch, initialised in the thread worktree then deinit -> modules dir kept.
func TestThreadCleanV1cDeinitSubmodule(t *testing.T) {
	repo, f := twoThreads(t)
	s1, _ := recorded(t, repo, 1)
	sub := vSub(t)
	gitC(t, s1.Worktree, "-c", "protocol.file.allow=always", "submodule", "add", "-q", sub, "sub")
	gitC(t, s1.Worktree, "commit", "-q", "-m", "sub")
	gitC(t, s1.Worktree, "submodule", "deinit", "-f", "-q", "sub")
	setState(t, repo, 1, threads.Ready, "")
	st0, g0 := cleanSnapshot(t, repo, 1)
	_, err := CleanThread(repo, 1, f)
	t.Logf("err=%v cleaned=%v", err, f.cleaned)
	if err != nil {
		assertNothingRemoved(t, repo, f, 1, st0, g0)
	}
}

// V3: detached HEAD thread worktree.
func TestThreadCleanV3DetachedRefusedNothingRemoved(t *testing.T) {
	repo, f := twoThreads(t)
	s1, _ := recorded(t, repo, 1)
	gitC(t, s1.Worktree, "checkout", "-q", "--detach")
	setState(t, repo, 1, threads.Ready, "")
	st0, g0 := cleanSnapshot(t, repo, 1)
	_, err := CleanThread(repo, 1, f)
	t.Logf("err=%v", err)
	if err == nil {
		t.Fatal("cleaned")
	}
	assertNothingRemoved(t, repo, f, 1, st0, g0)
}

// V5: from a subdirectory of a thread worktree, own thread and sibling.
func TestThreadCleanV5FromThreadSubdir(t *testing.T) {
	repo, f := twoThreads(t)
	s1, _ := recorded(t, repo, 1)
	s2, _ := recorded(t, repo, 2)
	setState(t, repo, 1, threads.Ready, "")
	setState(t, repo, 2, threads.Ready, "")
	d := filepath.Join(s1.Worktree, ".bushi", "tasks")
	for _, k := range []int{1, 2} {
		_, err := CleanThread(d, k, f)
		t.Logf("k=%d err=%v", k, err)
		if err == nil {
			t.Errorf("thread %d cleaned from thread 1's worktree", k)
		}
	}
	if f.cleaned != nil {
		t.Errorf("cleaned %v", f.cleaned)
	}
	for _, w := range []string{s1.Worktree, s2.Worktree} {
		if _, e := os.Stat(w); e != nil {
			t.Errorf("%s gone", w)
		}
	}
}

// V6: branch merged into the coordinator's HEAD is deleted; unmerged kept.
func TestThreadCleanV6MergedDeleted(t *testing.T) {
	repo, f := twoThreads(t)
	s1, _ := recorded(t, repo, 1)
	os.WriteFile(filepath.Join(s1.Worktree, "a.txt"), []byte("a\n"), 0o644)
	gitC(t, s1.Worktree, "add", "a.txt")
	gitC(t, s1.Worktree, "commit", "-q", "-m", "a")
	gitC(t, repo, "merge", "-q", "--ff-only", s1.Branches[0])
	setState(t, repo, 1, threads.Ready, "")
	got, err := CleanThread(repo, 1, f)
	t.Logf("err=%v res=%+v", err, got)
	if err != nil || len(got.Deleted) == 0 || got.Deleted[0] != s1.Branches[0] {
		t.Fatalf("merged branch not deleted")
	}
}

// V7: state of thread 1 names thread 2's worktree.
func TestThreadCleanV7WorktreeOfSibling(t *testing.T) {
	repo, f := twoThreads(t)
	s2, _ := recorded(t, repo, 2)
	setState(t, repo, 1, threads.Ready, "")
	common, _ := threads.CommonDir(repo)
	threads.Update(common, "x", 1, func(s *threads.State) { s.Worktree = s2.Worktree })
	st0, g0 := cleanSnapshot(t, repo, 1)
	_, err := CleanThread(repo, 1, f)
	t.Logf("err=%v", err)
	if err == nil {
		t.Fatal("cleaned")
	}
	assertNothingRemoved(t, repo, f, 1, st0, g0)
}

// V8: recorded branch outside slice branches (hand-edited) -> refused.
func TestThreadCleanV8ForeignBranch(t *testing.T) {
	repo, f := twoThreads(t)
	gitC(t, repo, "branch", "keepme")
	setState(t, repo, 1, threads.Ready, "")
	common, _ := threads.CommonDir(repo)
	threads.Update(common, "x", 1, func(s *threads.State) { s.Branches = append(s.Branches, "keepme") })
	_, err := CleanThread(repo, 1, f)
	t.Logf("err=%v", err)
	if b, _ := gitOutput(repo, "branch", "--list", "keepme"); b == "" {
		t.Fatal("keepme deleted")
	}
	if err == nil || f.cleaned != nil {
		t.Fatal("not refused before closing")
	}
}

// V9: worktree via a symlinked path.
func TestThreadCleanV9WorktreeViaLink(t *testing.T) {
	repo, f := twoThreads(t)
	s1, _ := recorded(t, repo, 1)
	link := filepath.Join(t.TempDir(), "lnk")
	os.Symlink(s1.Worktree, link)
	setState(t, repo, 1, threads.Ready, "")
	common, _ := threads.CommonDir(repo)
	threads.Update(common, "x", 1, func(s *threads.State) { s.Worktree = link })
	got, err := CleanThread(repo, 1, f)
	t.Logf("err=%v res=%+v cleaned=%v", err, got, f.cleaned)
	if err != nil && f.cleaned != nil {
		t.Fatalf("closed then failed: %v", err)
	}
}

func TestThreadCleanV2bIgnoredFileCleans(t *testing.T) {
	repo, f := twoThreads(t)
	s1, _ := recorded(t, repo, 1)
	common, _ := threads.CommonDir(repo)
	ex := filepath.Join(common, "info", "exclude")
	b, _ := os.ReadFile(ex)
	os.MkdirAll(filepath.Dir(ex), 0o755)
	os.WriteFile(ex, append(b, []byte("\n.env\n")...), 0o644)
	os.WriteFile(filepath.Join(s1.Worktree, ".env"), []byte("X=1\n"), 0o644)
	setState(t, repo, 1, threads.Ready, "")
	got, err := CleanThread(repo, 1, f)
	t.Logf("exclude=%q err=%v res=%+v cleaned=%v", b, err, got, f.cleaned)
	if err != nil && f.cleaned != nil {
		t.Fatalf("terminal closed then failed: %v", err)
	}
}
