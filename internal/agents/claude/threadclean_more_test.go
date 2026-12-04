package claude

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/threads"
)

func cleanSnapshot(t *testing.T, repo string, k int) (state, gate []byte) {
	t.Helper()
	common, _ := threads.CommonDir(repo)
	state, _ = os.ReadFile(filepath.Join(common, "bushi", "threads", "x", string(rune('0'+k))+".json"))
	file, _ := planGateFile(repo)
	gate, _ = os.ReadFile(file)
	return
}

func assertNothingRemoved(t *testing.T, repo string, f *fakeAdapter, k int, st0, g0 []byte) {
	t.Helper()
	st1, g1 := cleanSnapshot(t, repo, k)
	if f.cleaned != nil {
		t.Errorf("terminal cleaned on refusal: %v", f.cleaned)
	}
	if _, err := os.Stat(filepath.Join(repo, ".bushi", "tasks", "archive")); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("archive written on refusal")
	}
	if !bytes.Equal(st0, st1) {
		t.Errorf("state file changed on refusal")
	}
	if !bytes.Equal(g0, g1) {
		t.Errorf("plan-gate changed on refusal:\n%s\n--\n%s", g0, g1)
	}
}

// PA: a locked worktree makes git worktree remove fail; nothing else may go first.
func TestThreadCleanLockedWorktreeRemovesNothing(t *testing.T) {
	repo, f := twoThreads(t)
	s1, _ := recorded(t, repo, 1)
	setState(t, repo, 1, threads.Ready, "")
	gitC(t, repo, "worktree", "lock", s1.Worktree)
	st0, g0 := cleanSnapshot(t, repo, 1)
	_, err := CleanThread(repo, 1, f)
	t.Logf("err=%v", err)
	if err == nil {
		t.Fatal("locked worktree cleaned")
	}
	assertNothingRemoved(t, repo, f, 1, st0, g0)
}

// PB: a state file whose worktree names the coordinator's root.
func TestThreadCleanWorktreeFieldAtCoordinatorRoot(t *testing.T) {
	repo, f := twoThreads(t)
	setState(t, repo, 1, threads.Ready, "")
	common, _ := threads.CommonDir(repo)
	if err := threads.Update(common, "x", 1, func(s *threads.State) { s.Worktree = repo }); err != nil {
		t.Fatal(err)
	}
	st0, g0 := cleanSnapshot(t, repo, 1)
	_, err := CleanThread(repo, 1, f)
	t.Logf("err=%v", err)
	if _, serr := os.Stat(filepath.Join(repo, ".bushi", "tasks", "x.md")); serr != nil {
		t.Fatalf("coordinator document gone: %v", serr)
	}
	if err == nil {
		t.Fatal("coordinator root accepted")
	}
	assertNothingRemoved(t, repo, f, 1, st0, g0)
}

// PC: a state file whose worktree names another, unrelated worktree of the user.
func TestThreadCleanWorktreeFieldAtAnotherWorktree(t *testing.T) {
	repo, f := twoThreads(t)
	setState(t, repo, 1, threads.Ready, "")
	other := filepath.Join(t.TempDir(), "mine")
	gitC(t, repo, "worktree", "add", "-q", "-b", "mine", other)
	os.WriteFile(filepath.Join(other, ".env"), []byte("SECRET=1\n"), 0o644)
	os.WriteFile(filepath.Join(other, ".git", "info", "exclude"), nil, 0o644)
	common, _ := threads.CommonDir(repo)
	os.MkdirAll(filepath.Join(common, "info"), 0o755)
	os.WriteFile(filepath.Join(common, "info", "exclude"), []byte(".env\n"), 0o644)
	if err := threads.Update(common, "x", 1, func(s *threads.State) { s.Worktree = other }); err != nil {
		t.Fatal(err)
	}
	_, err := CleanThread(repo, 1, f)
	t.Logf("err=%v", err)
	if _, serr := os.Stat(other); serr != nil {
		t.Fatalf("user's worktree %s removed (ignored .env lost): %v", other, serr)
	}
}

// PD: a thread branch with an upstream holding its commit is not merged into the current branch.
func TestThreadCleanKeepsBranchMergedOnlyIntoItsUpstream(t *testing.T) {
	repo, f := twoThreads(t)
	s1, _ := recorded(t, repo, 1)
	os.WriteFile(filepath.Join(s1.Worktree, "a.txt"), []byte("a\n"), 0o644)
	gitC(t, s1.Worktree, "add", "a.txt")
	gitC(t, s1.Worktree, "commit", "-q", "-m", "a")
	remote := filepath.Join(t.TempDir(), "origin.git")
	gitC(t, repo, "init", "-q", "--bare", remote)
	gitC(t, repo, "remote", "add", "origin", remote)
	gitC(t, s1.Worktree, "push", "-q", "-u", "origin", "feat/x-1-one")
	setState(t, repo, 1, threads.Ready, "")
	got, err := CleanThread(repo, 1, f)
	t.Logf("err=%v deleted=%v kept=%v", err, got.Deleted, got.Kept)
	if b, _ := gitOutput(repo, "branch", "--list", "feat/x-1-one"); b == "" {
		t.Fatalf("branch not merged into feat/x deleted (deleted %v)", got.Deleted)
	}
}

// PE: worktree already gone: cleaned, and the thread's approval dropped.
func TestThreadCleanWorktreeAlreadyGone(t *testing.T) {
	repo, f := twoThreads(t)
	s1, _ := recorded(t, repo, 1)
	key := realPath(s1.Document)
	setState(t, repo, 1, threads.Ready, "")
	if err := os.RemoveAll(s1.Worktree); err != nil {
		t.Fatal(err)
	}
	got, err := CleanThread(repo, 1, f)
	t.Logf("err=%v res=%+v", err, got)
	if err != nil {
		t.Fatal(err)
	}
	if list, _ := gitOutput(repo, "worktree", "list"); strings.Contains(list, "feat-x-1") {
		t.Fatalf("worktree not pruned:\n%s", list)
	}
	if _, ok := gateEntries(t, repo)[key]; ok {
		t.Errorf("thread 1 approval %s left in plan-gate after cleaning a gone worktree", key)
	}
	if _, ok := gateEntries(t, repo)[realPath(s1.ParentDocument)]; !ok {
		t.Errorf("coordinator approval dropped")
	}
}

// PF: archive never overwrites, even through a dangling link.
func TestThreadCleanArchiveNeverOverwrites(t *testing.T) {
	repo, f := twoThreads(t)
	setState(t, repo, 1, threads.Ready, "")
	arch := filepath.Join(repo, ".bushi", "tasks", "archive")
	os.MkdirAll(arch, 0o755)
	os.WriteFile(filepath.Join(arch, "x-thread-1.md"), []byte("old\n"), 0o644)
	target := filepath.Join(t.TempDir(), "victim")
	os.Symlink(target, filepath.Join(arch, "x-thread-1-2.md"))
	got, err := CleanThread(repo, 1, f)
	if err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(arch, "x-thread-1.md")); string(b) != "old\n" {
		t.Fatalf("overwritten: %q", b)
	}
	if _, err := os.Stat(target); err == nil {
		t.Fatalf("written through a link")
	}
	if filepath.Base(got.Archived) != "x-thread-1-3.md" {
		t.Fatalf("archived %s", got.Archived)
	}
}

// PG: a state file whose document names the coordinator's own.
func TestThreadCleanDocumentFieldAtCoordinator(t *testing.T) {
	repo, f := twoThreads(t)
	s1, _ := recorded(t, repo, 1)
	setState(t, repo, 1, threads.Ready, "")
	common, _ := threads.CommonDir(repo)
	threads.Update(common, "x", 1, func(s *threads.State) { s.Document = s1.ParentDocument })
	before, _ := os.ReadFile(s1.ParentDocument)
	if _, err := CleanThread(repo, 1, f); err != nil {
		t.Logf("err=%v", err)
	}
	after, err := os.ReadFile(s1.ParentDocument)
	if err != nil || !bytes.Equal(before, after) {
		t.Fatalf("coordinator document changed: %v", err)
	}
	if _, ok := gateEntries(t, repo)[realPath(s1.ParentDocument)]; !ok {
		t.Fatal("coordinator approval dropped")
	}
}

// PH: a thread's .bushi that is a link to the coordinator's .bushi (committed after start).
func TestThreadCleanThroughLinkedBushiKeepsCoordinator(t *testing.T) {
	repo, f := twoThreads(t)
	s1, _ := recorded(t, repo, 1)
	setState(t, repo, 1, threads.Ready, "")
	os.RemoveAll(filepath.Join(s1.Worktree, ".bushi"))
	os.Symlink(filepath.Join(repo, ".bushi"), filepath.Join(s1.Worktree, ".bushi"))
	gitC(t, s1.Worktree, "add", ".bushi")
	gitC(t, s1.Worktree, "commit", "-q", "-m", "link")
	before, _ := os.ReadFile(s1.ParentDocument)
	_, err := CleanThread(repo, 1, f)
	t.Logf("err=%v", err)
	after, rerr := os.ReadFile(s1.ParentDocument)
	if rerr != nil || !bytes.Equal(before, after) {
		t.Fatalf("coordinator document changed or gone: %v", rerr)
	}
	if _, ok := gateEntries(t, repo)[realPath(s1.ParentDocument)]; !ok {
		t.Fatal("coordinator approval dropped")
	}
}

// PI: clean run from inside a thread's worktree, on its sibling.
func TestThreadCleanFromAThreadWorktree(t *testing.T) {
	repo, f := twoThreads(t)
	s1, _ := recorded(t, repo, 1)
	s2, _ := recorded(t, repo, 2)
	setState(t, repo, 2, threads.Ready, "")
	_, err := CleanThread(s1.Worktree, 2, f)
	t.Logf("err=%v cleaned=%v", err, f.cleaned)
	if _, serr := os.Stat(s2.Worktree); err == nil || serr != nil || f.cleaned != nil {
		t.Errorf("thread 1's session cleaned its sibling thread 2: %v", err)
	}
}

// A locked worktree deleted by hand, reached through a link: git keeps its entry and prune leaves it, so clean
// refuses before closing anything.
func TestThreadCleanLockedAndDeletedWorktreeRemovesNothing(t *testing.T) {
	repo, f := startRepo(t, true)
	real := t.TempDir()
	f.root = filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, f.root); err != nil {
		t.Fatal(err)
	}
	f.started.Handle = "t1"
	if _, err := StartThread(repo, 1, f); err != nil {
		t.Fatal(err)
	}
	s1, _ := recorded(t, repo, 1)
	setState(t, repo, 1, threads.Ready, "")
	gitC(t, repo, "worktree", "lock", s1.Worktree)
	if err := os.RemoveAll(filepath.Join(real, "feat-x-1-one")); err != nil {
		t.Fatal(err)
	}
	st0, g0 := cleanSnapshot(t, repo, 1)
	_, err := CleanThread(repo, 1, f)
	if err == nil || !strings.Contains(err.Error(), "is locked") {
		t.Fatalf("CleanThread = %v, want a refusal naming the lock", err)
	}
	assertNothingRemoved(t, repo, f, 1, st0, g0)
	if list, _ := gitOutput(repo, "worktree", "list"); !strings.Contains(list, "feat-x-1-one") {
		t.Fatalf("worktree entry gone:\n%s", list)
	}
	if b, _ := gitOutput(repo, "branch", "--list", "feat/x-1-one"); b == "" {
		t.Fatal("thread branch deleted")
	}
}

// A locked worktree deleted by hand under the OS temp link (macOS /var) is refused, and cleans once unlocked.
func TestThreadCleanLockedDeletedWorktreeCleansOnceUnlocked(t *testing.T) {
	repo, f := twoThreads(t)
	s1, _ := recorded(t, repo, 1)
	setState(t, repo, 1, threads.Ready, "")
	gitC(t, repo, "worktree", "lock", s1.Worktree)
	if err := os.RemoveAll(s1.Worktree); err != nil {
		t.Fatal(err)
	}
	st0, g0 := cleanSnapshot(t, repo, 1)
	_, err := CleanThread(repo, 1, f)
	t.Logf("wt=%s err=%v", s1.Worktree, err)
	if err == nil || !strings.Contains(err.Error(), "is locked") {
		t.Fatalf("want lock refusal, got %v", err)
	}
	assertNothingRemoved(t, repo, f, 1, st0, g0)
	if list, _ := gitOutput(repo, "worktree", "list"); !strings.Contains(list, "feat-x-1-one") {
		t.Fatalf("entry gone:\n%s", list)
	}
	if b, _ := gitOutput(repo, "branch", "--list", "feat/x-1-one"); b == "" {
		t.Fatal("branch deleted")
	}
	gitC(t, repo, "worktree", "unlock", s1.Worktree)
	if _, err := CleanThread(repo, 1, f); err != nil {
		t.Fatalf("after unlock: %v", err)
	}
	if list, _ := gitOutput(repo, "worktree", "list"); strings.Contains(list, "feat-x-1-one") {
		t.Fatalf("not pruned after unlock:\n%s", list)
	}
}

// A deleted worktree that is not locked still cleans through a linked root.
func TestThreadCleanGoneUnlockedWorktreeThroughALinkCleans(t *testing.T) {
	repo, f := startRepo(t, true)
	real := t.TempDir()
	f.root = filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, f.root); err != nil {
		t.Fatal(err)
	}
	f.started.Handle = "t1"
	if _, err := StartThread(repo, 1, f); err != nil {
		t.Fatal(err)
	}
	setState(t, repo, 1, threads.Ready, "")
	if err := os.RemoveAll(filepath.Join(real, "feat-x-1-one")); err != nil {
		t.Fatal(err)
	}
	_, err := CleanThread(repo, 1, f)
	t.Logf("err=%v cleaned=%v", err, f.cleaned)
	if err != nil {
		t.Fatal(err)
	}
	if st, _ := cleanSnapshot(t, repo, 1); st != nil {
		t.Fatal("state kept")
	}
	if list, _ := gitOutput(repo, "worktree", "list"); strings.Contains(list, "feat-x-1-one") {
		t.Fatalf("not pruned:\n%s", list)
	}
}

// A locked worktree whose whole linked root was deleted, leaving a dangling link, is refused too.
func TestThreadCleanLockedWorktreeUnderADanglingLinkRemovesNothing(t *testing.T) {
	repo, f := startRepo(t, true)
	real := filepath.Join(t.TempDir(), "real")
	os.MkdirAll(real, 0o755)
	f.root = filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(real, f.root); err != nil {
		t.Fatal(err)
	}
	f.started.Handle = "t1"
	if _, err := StartThread(repo, 1, f); err != nil {
		t.Fatal(err)
	}
	s1, _ := recorded(t, repo, 1)
	setState(t, repo, 1, threads.Ready, "")
	gitC(t, repo, "worktree", "lock", s1.Worktree)
	if err := os.RemoveAll(real); err != nil {
		t.Fatal(err)
	}
	st0, g0 := cleanSnapshot(t, repo, 1)
	_, err := CleanThread(repo, 1, f)
	if err == nil || !strings.Contains(err.Error(), "is locked") {
		t.Fatalf("CleanThread = %v, want a refusal naming the lock", err)
	}
	assertNothingRemoved(t, repo, f, 1, st0, g0)
	if list, _ := gitOutput(repo, "worktree", "list"); !strings.Contains(list, "feat-x-1-one") {
		t.Fatalf("worktree entry gone:\n%s", list)
	}
}

// appendBranch adds b to thread 1's recorded branches.
func appendBranch(t *testing.T, repo, b string) {
	t.Helper()
	common, _ := threads.CommonDir(repo)
	if err := threads.Update(common, "x", 1, func(s *threads.State) { s.Branches = append(s.Branches, b) }); err != nil {
		t.Fatal(err)
	}
}

// A user's own locked worktree on a thread branch, added after the thread's was deleted and pruned, is not the
// thread's: clean goes on and leaves it.
func TestThreadCleanLeavesAUsersLockedWorktreeOnAThreadBranch(t *testing.T) {
	repo, f := twoThreads(t)
	s1, _ := recorded(t, repo, 1)
	setState(t, repo, 1, threads.Ready, "")
	os.RemoveAll(s1.Worktree)
	gitC(t, repo, "worktree", "prune")
	mine := filepath.Join(t.TempDir(), "mine")
	gitC(t, repo, "worktree", "add", "-q", mine, "feat/x-1-one")
	gitC(t, repo, "worktree", "lock", mine)
	got, err := CleanThread(repo, 1, f)
	if err != nil {
		t.Fatalf("CleanThread = %v", err)
	}
	if _, err := os.Stat(mine); err != nil {
		t.Fatalf("user's worktree removed: %v", err)
	}
	if !slices.Contains(got.Kept, "feat/x-1-one") {
		t.Fatalf("kept %v, want feat/x-1-one", got.Kept)
	}
}

// With two thread branches, the deleted locked worktree is refused whatever order git lists a user's worktree on
// the other branch in.
func TestThreadCleanRefusesALockedDeletedWorktreeListedAfterAUsersOne(t *testing.T) {
	repo, f := startRepo(t, true)
	gitC(t, repo, "branch", "feat/x-1-extra")
	f.started.Handle = "t1"
	if _, err := StartThread(repo, 1, f); err != nil {
		t.Fatal(err)
	}
	mine := filepath.Join(os.TempDir(), "0aaa-"+strings.ReplaceAll(t.Name(), "/", "-"))
	t.Cleanup(func() { os.RemoveAll(mine) })
	gitC(t, repo, "worktree", "add", "-q", mine, "feat/x-1-extra")
	appendBranch(t, repo, "feat/x-1-extra")
	s1, _ := recorded(t, repo, 1)
	setState(t, repo, 1, threads.Ready, "")
	gitC(t, repo, "worktree", "lock", s1.Worktree)
	os.RemoveAll(s1.Worktree)
	st0, g0 := cleanSnapshot(t, repo, 1)
	_, err := CleanThread(repo, 1, f)
	if err == nil || !strings.Contains(err.Error(), "is locked") {
		t.Fatalf("CleanThread = %v, want a refusal naming the lock", err)
	}
	assertNothingRemoved(t, repo, f, 1, st0, g0)
	if _, err := os.Stat(mine); err != nil {
		t.Fatalf("user's worktree removed: %v", err)
	}
}

// A recorded worktree that exists is unaffected by a user's locked worktree on another thread branch.
func TestThreadCleanIgnoresAUsersLockedWorktreeWhenTheThreadsExists(t *testing.T) {
	repo, f := twoThreads(t)
	gitC(t, repo, "branch", "feat/x-1-extra")
	appendBranch(t, repo, "feat/x-1-extra")
	setState(t, repo, 1, threads.Ready, "")
	mine := filepath.Join(t.TempDir(), "mine")
	gitC(t, repo, "worktree", "add", "-q", mine, "feat/x-1-extra")
	gitC(t, repo, "worktree", "lock", mine)
	if _, err := CleanThread(repo, 1, f); err != nil {
		t.Fatalf("CleanThread = %v", err)
	}
	if _, err := os.Stat(mine); err != nil {
		t.Fatalf("user's worktree removed: %v", err)
	}
}

// The main working tree on a thread branch is never taken for a deleted thread worktree.
func TestRemovableWorktreeNeverTakesTheMainTreeForADeletedOne(t *testing.T) {
	repo, _ := startRepo(t, true)
	gitC(t, repo, "checkout", "-q", "-b", "feat/x-1-one")
	if err := removableWorktree(repo, threads.State{Worktree: filepath.Join(t.TempDir(), "gone"), Branches: []string{"feat/x-1-one"}}, false); err != nil {
		t.Fatalf("removableWorktree = %v", err)
	}
}
