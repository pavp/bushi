package main

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// reviewRepo is a repository on main with one commit, holding a.txt, where the test's process stands.
type reviewRepo struct {
	t   *testing.T
	dir string
}

func newReviewRepo(t *testing.T) reviewRepo {
	t.Helper()
	r := reviewRepo{t, t.TempDir()}
	r.git("init", "-q", "-b", "main")
	r.git("config", "user.email", "t@e")
	r.git("config", "user.name", "t")
	r.commit("a.txt", "a\n")
	t.Chdir(r.dir)
	return r
}

func (r reviewRepo) git(args ...string) string {
	r.t.Helper()
	out, err := exec.Command("git", append([]string{"-C", r.dir}, args...)...).CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %v %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (r reviewRepo) write(name, text string) {
	r.t.Helper()
	if err := os.WriteFile(filepath.Join(r.dir, name), []byte(text), 0o644); err != nil {
		r.t.Fatal(err)
	}
}

func (r reviewRepo) commit(name, text string) string {
	r.t.Helper()
	r.write(name, text)
	r.git("add", "-A")
	r.git("commit", "-q", "-m", "change "+name)
	return r.git("rev-parse", "HEAD")
}

func (r reviewRepo) reviewed(wantCode int, args ...string) string {
	r.t.Helper()
	var stdout, stderr bytes.Buffer
	if code := run(append([]string{"reviewed"}, args...), &stdout, &stderr); code != wantCode {
		r.t.Fatalf("reviewed %v: exit %d, want %d; stdout %q, stderr %q", args, code, wantCode, stdout.String(), stderr.String())
	}
	return stdout.String() + stderr.String()
}

// due returns the ends of the range the command says to review.
func (r reviewRepo) due() (base, head string) {
	r.t.Helper()
	out := r.reviewed(0)
	rest, ok := strings.CutPrefix(strings.TrimSpace(out), "review ")
	base, head, both := strings.Cut(rest, "..")
	if !ok || !both {
		r.t.Fatalf("reviewed names no range: %q", out)
	}
	return base, head
}

const alreadyReviewed = "nothing new: this code is already reviewed\n"

func TestReviewedNamesTheWholeBranchUntilAReviewIsRecorded(t *testing.T) {
	r := newReviewRepo(t)
	start := r.git("rev-parse", "HEAD")
	r.git("switch", "-q", "-c", "feat/x")
	if out := r.reviewed(0); out != "nothing to review: no change since "+start+"\n" {
		t.Errorf("without changes: %q", out)
	}
	r.commit("b.txt", "b\n")
	head := r.commit("c.txt", "c\n")
	if b, h := r.due(); b != start || h != head {
		t.Errorf("range %s..%s, want %s..%s", b, h, start, head)
	}
	r.reviewed(0, "--mark", start)
	if out := r.reviewed(0); out != alreadyReviewed {
		t.Errorf("after the mark: %q", out)
	}
	last := r.commit("d.txt", "d\n")
	if b, h := r.due(); b != head || h != last {
		t.Errorf("after a new commit %s..%s, want %s..%s", b, h, head, last)
	}
}

// A small change is reviewed uncommitted, then committed, often on a branch made for it.
func TestReviewedKnowsUncommittedCodeOnceItIsCommitted(t *testing.T) {
	r := newReviewRepo(t)
	start := r.git("rev-parse", "HEAD")
	r.write("a.txt", "changed\n")
	r.write("new.txt", "new\n")
	status := r.git("status", "--porcelain")
	base, head := r.due()
	if files := r.git("diff", "--name-only", base, head); base != start || files != "a.txt\nnew.txt" {
		t.Fatalf("range from %s holds %q", base, files)
	}
	r.reviewed(0, "--mark", base)
	if out := r.reviewed(0); out != alreadyReviewed {
		t.Errorf("uncommitted: %q", out)
	}
	if now := r.git("status", "--porcelain"); now != status || r.git("rev-parse", "HEAD") != start {
		t.Errorf("the working tree changed: %q, was %q", now, status)
	}

	r.write("later.txt", "later\n")
	base, head = r.due()
	if files := r.git("diff", "--name-only", base, head); files != "later.txt" {
		t.Errorf("after more uncommitted work the range holds %q", files)
	}
	if err := os.Remove(filepath.Join(r.dir, "later.txt")); err != nil {
		t.Fatal(err)
	}

	r.git("switch", "-q", "-c", "feat/x")
	r.git("add", "-A")
	r.git("commit", "-q", "-m", "the reviewed change")
	done := r.git("rev-parse", "HEAD")
	if out := r.reviewed(0); out != alreadyReviewed {
		t.Errorf("committed: %q", out)
	}
	last := r.commit("later.txt", "later\n")
	if b, h := r.due(); b != done || h != last {
		t.Errorf("after a later commit %s..%s, want %s..%s", b, h, done, last)
	}
}

func TestReviewedRefusesAMarkThatWouldLeaveCodeOut(t *testing.T) {
	r := newReviewRepo(t)
	start := r.git("rev-parse", "HEAD")
	r.git("switch", "-q", "-c", "feat/x")
	first := r.commit("b.txt", "b\n")
	r.commit("c.txt", "c\n")
	if out := r.reviewed(1, "--mark", first); !strings.Contains(out, "nothing recorded") || !strings.Contains(out, start) {
		t.Errorf("a mark past an unreviewed commit: %q", out)
	}
	r.reviewed(1, "--mark", "no-such-commit")
	if b, _ := r.due(); b != start {
		t.Errorf("a refused mark moved the start to %s, want %s", b, start)
	}

	r.reviewed(0, "--mark", start+".."+first)
	r.write("loose.txt", "loose\n")
	base, head := r.due()
	if files := r.git("diff", "--name-only", base, head); base != first || files != "c.txt\nloose.txt" {
		t.Errorf("after a mark that ends at a commit the range from %s holds %q", base, files)
	}
}

// The reviewed code is known by its content: a session often makes the branch, and adds to the work, before the commit.
func TestReviewedCoversOnlyWhatWasAddedBeforeTheCommit(t *testing.T) {
	r := newReviewRepo(t)
	start := r.git("rev-parse", "HEAD")
	r.write("a.txt", "reviewed\n")
	r.reviewed(0, "--mark", start)
	r.git("switch", "-q", "-c", "feat/x")
	r.write("a.txt", "reviewed\nadded\n")
	r.commit("b.txt", "b\n")
	base, head := r.due()
	if diff := r.git("diff", "-U0", base, head); strings.Contains(diff, "+reviewed") || !strings.Contains(diff, "+added") || !strings.Contains(diff, "+b") {
		t.Errorf("the range from %s holds:\n%s", base, diff)
	}
	r.reviewed(0, "--mark", base)
	if out := r.reviewed(0); out != alreadyReviewed {
		t.Errorf("after the second mark: %q", out)
	}
}

func TestReviewedAfterAnAmend(t *testing.T) {
	r := newReviewRepo(t)
	start := r.git("rev-parse", "HEAD")
	r.git("switch", "-q", "-c", "feat/x")
	first := r.commit("b.txt", "b\n")
	r.reviewed(0, "--mark", start)
	r.git("commit", "-q", "--amend", "-m", "another message")
	if out := r.reviewed(0); out != alreadyReviewed {
		t.Errorf("a new message alone: %q", out)
	}
	r.write("b.txt", "b\nmore\n")
	r.git("commit", "-q", "-a", "--amend", "-m", "more code")
	if b, _ := r.due(); b != first {
		t.Errorf("after more code the range starts at %s, want %s", b, first)
	}
	// With the reviewed file gone, that review says nothing about this code.
	r.git("rm", "-q", "b.txt")
	r.write("c.txt", "c\n")
	r.git("add", "-A")
	r.git("commit", "-q", "--amend", "-m", "other code")
	if b, _ := r.due(); b != start {
		t.Errorf("after other code the range starts at %s, want %s", b, start)
	}
}

// Two worktrees share the record, and neither takes the other's uncommitted work for its own.
func TestReviewedIsSharedByWorktreesWithoutMixingTheirWork(t *testing.T) {
	r := newReviewRepo(t)
	start := r.git("rev-parse", "HEAD")
	tree := filepath.Join(t.TempDir(), "wt")
	r.git("worktree", "add", "-q", "-b", "feat/y", tree)
	r.write("mine.txt", "mine\n")
	r.reviewed(0, "--mark", start)

	t.Chdir(tree)
	if err := os.WriteFile("yours.txt", []byte("yours\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if b, _ := r.due(); b != start {
		t.Errorf("the other worktree starts at %s, want %s", b, start)
	}
	if err := os.Remove("yours.txt"); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile("mine.txt", []byte("mine\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out := r.reviewed(0); out != alreadyReviewed {
		t.Errorf("the same code in the other worktree: %q", out)
	}
}

func TestReviewedOnTheDefaultBranchStartsAtOrigin(t *testing.T) {
	r := newReviewRepo(t)
	pushed := r.git("rev-parse", "HEAD")
	r.git("update-ref", "refs/remotes/origin/main", pushed)
	head := r.commit("b.txt", "b\n")
	if b, h := r.due(); b != pushed || h != head {
		t.Errorf("range %s..%s, want %s..%s", b, h, pushed, head)
	}
}

func TestReviewedRejectsBadArgumentsAndAnUnreadableRecord(t *testing.T) {
	r := newReviewRepo(t)
	start := r.git("rev-parse", "HEAD")
	for _, args := range [][]string{{"--mark"}, {"--other"}, {"--mark", "a", "b"}} {
		if out := r.reviewed(2, args...); !strings.Contains(out, "reviewed [--mark <base>[..<head>]]") {
			t.Errorf("reviewed %v: %q", args, out)
		}
	}
	store := filepath.Join(r.dir, ".git", "bushi", "reviewed.json")
	if err := os.MkdirAll(filepath.Dir(store), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(store, []byte("{garbage"), 0o644); err != nil {
		t.Fatal(err)
	}
	r.write("b.txt", "b\n")
	r.reviewed(1)
	r.reviewed(1, "--mark", start)
	if b, _ := os.ReadFile(store); string(b) != "{garbage" {
		t.Errorf("an unreadable record was overwritten: %q", b)
	}
	t.Chdir(t.TempDir())
	r.reviewed(1)
}

// A review takes minutes: what is written meanwhile was not in it.
func TestReviewedMarksTheCodeThatWasReviewedNotWhatCameLater(t *testing.T) {
	r := newReviewRepo(t)
	r.write("b.txt", "b\n")
	base, head := r.due()
	r.write("meanwhile.txt", "m\n")
	r.reviewed(0, "--mark", base+".."+head)
	from, now := r.due()
	if files := r.git("diff", "--name-only", from, now); files != "meanwhile.txt" {
		t.Errorf("after the mark the range holds %q", files)
	}
}

func TestReviewedDoesNotStartAtASiblingBranch(t *testing.T) {
	r := newReviewRepo(t)
	start := r.git("rev-parse", "HEAD")
	r.git("switch", "-q", "-c", "feat/a")
	r.commit("a.txt", "a\nfrom feat/a\n")
	r.reviewed(0, "--mark", start)
	r.git("switch", "-q", "-c", "feat/b", "main")
	r.commit("a.txt", "a\nfrom feat/b\n")
	if b, _ := r.due(); b != start {
		t.Errorf("a branch that changes the same file starts at %s, want %s", b, start)
	}
}

func TestReviewedRecordsABranchThatIsNotCheckedOut(t *testing.T) {
	r := newReviewRepo(t)
	start := r.git("rev-parse", "HEAD")
	r.git("switch", "-q", "-c", "feat/x")
	first := r.commit("b.txt", "b\n")
	tip := r.commit("c.txt", "c\n")
	r.git("switch", "-q", "main")
	if out := r.reviewed(1, "--mark", first+".."+tip); !strings.Contains(out, "nothing recorded") {
		t.Errorf("a mark that leaves out a commit of that branch: %q", out)
	}
	r.reviewed(0, "--mark", start+".."+tip)
	r.git("switch", "-q", "feat/x")
	if out := r.reviewed(0); out != alreadyReviewed {
		t.Errorf("on the reviewed branch: %q", out)
	}
}

func TestReviewedLeavesOutWhatOriginAlreadyHolds(t *testing.T) {
	r := newReviewRepo(t)
	r.git("switch", "-q", "-c", "feat/x")
	merged := r.commit("others.txt", "o\n")
	r.git("update-ref", "refs/remotes/origin/main", merged)
	head := r.commit("b.txt", "b\n")
	if b, h := r.due(); b != merged || h != head {
		t.Errorf("with main behind origin %s..%s, want %s..%s", b, h, merged, head)
	}
}

func TestReviewedOnADefaultBranchWithoutOrigin(t *testing.T) {
	r := newReviewRepo(t)
	start := r.git("rev-parse", "HEAD")
	r.commit("b.txt", "b\n")
	if out := r.reviewed(1); !strings.Contains(out, "cannot tell") {
		t.Errorf("commits nobody recorded: %q", out)
	}
	r.reviewed(0, "--mark", start)
	r.write("c.txt", "c\n")
	base, head := r.due()
	r.reviewed(0, "--mark", base+".."+head)
	r.commit("d.txt", "d\n")
	base, head = r.due()
	if files := r.git("diff", "--name-only", base, head); files != "d.txt" {
		t.Errorf("the range from %s holds %q", base, files)
	}
}

func TestReviewedStartsEarlierOnceGitPrunedTheSnapshot(t *testing.T) {
	r := newReviewRepo(t)
	start := r.git("rev-parse", "HEAD")
	r.write("b.txt", "b\n")
	r.reviewed(0, "--mark", start)
	r.git("prune", "--expire=now")
	r.write("c.txt", "c\n")
	if b, _ := r.due(); b != start {
		t.Errorf("the range starts at %s, want %s", b, start)
	}
}

func TestReviewedKeepsTheNewestRecords(t *testing.T) {
	r := newReviewRepo(t)
	start := r.git("rev-parse", "HEAD")
	store := filepath.Join(r.dir, ".git", "bushi", "reviewed.json")
	if err := os.MkdirAll(filepath.Dir(store), 0o755); err != nil {
		t.Fatal(err)
	}
	old := `{"tree":"first","commit":"none"}` + strings.Repeat(`,{"tree":"old","commit":"none"}`, 49)
	if err := os.WriteFile(store, []byte(`{"reviews":[`+old+`]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	r.write("b.txt", "b\n")
	r.reviewed(0, "--mark", start)
	if out := r.reviewed(0); out != alreadyReviewed {
		t.Errorf("the new record: %q", out)
	}
	b, err := os.ReadFile(store)
	if n := strings.Count(string(b), `"tree"`); err != nil || n != 50 || strings.Contains(string(b), "first") {
		t.Errorf("%d records, %v:\n%s", n, err, b)
	}
}

// movedMain is a branch with two reviewed commits, and a main that has moved since in one of the same files.
func movedMain(t *testing.T) reviewRepo {
	t.Helper()
	r := newReviewRepo(t)
	r.commit("a.txt", "1\n2\n3\n4\n5\n6\n7\n8\n9\n")
	start := r.git("rev-parse", "HEAD")
	r.git("switch", "-q", "-c", "feat/x")
	r.commit("b.txt", "b\n")
	r.commit("a.txt", "1\n2\n3\n4\n5\n6\n7\n8\nnine\n")
	r.reviewed(0, "--mark", start)
	r.git("switch", "-q", "main")
	r.commit("a.txt", "one\n2\n3\n4\n5\n6\n7\n8\n9\n")
	r.commit("others.txt", "o\n")
	r.git("switch", "-q", "feat/x")
	return r
}

func TestReviewedKnowsReviewedCodeOnAMovedDefaultBranch(t *testing.T) {
	for name, move := range map[string]func(r reviewRepo){
		"rebased": func(r reviewRepo) { r.git("rebase", "-q", "main") },
		"merged":  func(r reviewRepo) { r.git("merge", "-q", "--no-edit", "main") },
		"squashed and rebased": func(r reviewRepo) {
			r.git("reset", "-q", "--soft", "HEAD~2")
			r.git("commit", "-q", "-m", "one commit")
			r.git("rebase", "-q", "main")
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := movedMain(t)
			move(r)
			if out := r.reviewed(0); out != alreadyReviewed {
				t.Errorf("with nothing added: %q", out)
			}
			moved := r.git("rev-parse", "HEAD")
			last := r.commit("c.txt", "c\n")
			if b, h := r.due(); b != moved || h != last {
				t.Errorf("after a new commit %s..%s, want %s..%s", b, h, moved, last)
			}
		})
	}
}

func TestReviewedCoversOnlyWhatWasAmendedAfterARebase(t *testing.T) {
	r := movedMain(t)
	r.git("rebase", "-q", "main")
	r.write("b.txt", "b\nadded\n")
	r.git("commit", "-q", "-a", "--amend", "--no-edit")
	base, head := r.due()
	if changed := r.git("diff", "--numstat", base, head); changed != "1\t0\tb.txt" {
		t.Errorf("the range from %s holds %q", base, changed)
	}
	r.reviewed(0, "--mark", base+".."+head)
	if out := r.reviewed(0); out != alreadyReviewed {
		t.Errorf("after the mark: %q", out)
	}
}

// Solving a conflict writes code no review has seen.
func TestReviewedCoversTheWholeBranchAfterAConflict(t *testing.T) {
	r := movedMain(t)
	r.git("switch", "-q", "main")
	main := r.commit("a.txt", "one\n2\n3\n4\n5\n6\n7\n8\nNINE\n")
	r.git("switch", "-q", "feat/x")
	if out, err := exec.Command("git", "-C", r.dir, "rebase", "main").CombinedOutput(); err == nil {
		t.Fatalf("the rebase had no conflict: %s", out)
	}
	r.write("a.txt", "one\n2\n3\n4\n5\n6\n7\n8\nnine, NINE\n")
	r.git("add", "-A")
	r.git("-c", "core.editor=true", "rebase", "--continue")
	if b, h := r.due(); b != main || h != r.git("rev-parse", "HEAD") {
		t.Errorf("range %s..%s, want it to start at %s", b, h, main)
	}
}

// Once main holds the reviewed code, a new branch has nothing of its own, reviewed or not.
func TestReviewedOnANewBranchAfterASquashMerge(t *testing.T) {
	r := movedMain(t)
	r.git("switch", "-q", "main")
	r.git("merge", "-q", "--squash", "feat/x")
	r.git("commit", "-q", "-m", "squashed")
	main := r.git("rev-parse", "HEAD")
	r.git("switch", "-q", "-c", "feat/y")
	if out := r.reviewed(0); out != "nothing to review: no change since "+main+"\n" {
		t.Errorf("without changes: %q", out)
	}
	last := r.commit("c.txt", "c\n")
	if b, h := r.due(); b != main || h != last {
		t.Errorf("after a commit %s..%s, want %s..%s", b, h, main, last)
	}
}

// Slices are reviewed one by one, so a branch often holds several reviewed commits when main moves.
func TestReviewedCoversOnlyWhatWasAmendedAfterARebaseOfTwoReviews(t *testing.T) {
	r := movedMain(t)
	second := r.commit("c.txt", "c1\nc2\nc3\n")
	r.reviewed(0, "--mark", second+"^.."+second)
	r.git("rebase", "-q", "main")
	first := r.git("rev-parse", "HEAD^")
	r.write("c.txt", "c1\nc2\nc3\nadded\n")
	r.git("commit", "-q", "-a", "--amend", "--no-edit")
	base, head := r.due()
	if changed := r.git("diff", "--numstat", base, head); changed != "1\t0\tc.txt" {
		t.Errorf("the range from %s holds %q", base, changed)
	}
	r.reviewed(0, "--mark", first+".."+head)
	if out := r.reviewed(0); out != alreadyReviewed {
		t.Errorf("after a mark from the first reviewed commit: %q", out)
	}
}

func TestReviewedKeepsTheReviewedCommitsBeforeAConflict(t *testing.T) {
	r := movedMain(t)
	second := r.commit("c.txt", "c\n")
	r.reviewed(0, "--mark", second+"^.."+second)
	r.git("switch", "-q", "main")
	r.commit("c.txt", "main's\n")
	r.git("switch", "-q", "feat/x")
	if out, err := exec.Command("git", "-C", r.dir, "rebase", "main").CombinedOutput(); err == nil {
		t.Fatalf("the rebase had no conflict: %s", out)
	}
	r.write("c.txt", "main's and c\n")
	r.git("add", "-A")
	r.git("-c", "core.editor=true", "rebase", "--continue")
	if b, h := r.due(); b != r.git("rev-parse", "HEAD^") || h != r.git("rev-parse", "HEAD") {
		t.Errorf("range %s..%s, want only the commit that conflicted", b, h)
	}
}
