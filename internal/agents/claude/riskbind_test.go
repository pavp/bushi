package claude

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/risk"
)

// commitAt makes an empty commit authored at a fixed time, so commits made in one test share their key.
func commitAt(t *testing.T, repo, subject string, amend bool) {
	t.Helper()
	args := []string{"-C", repo, "-c", "user.email=t@e", "-c", "user.name=t", "commit", "-q", "--allow-empty", "-m", subject}
	if amend {
		args = append(args, "--amend")
	}
	cmd := exec.Command("git", args...)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_DATE=1700000000 +0000", "GIT_COMMITTER_DATE=1700000000 +0000")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git commit: %v %s", err, out)
	}
}

var pendingSeq int

// pend records the entry the hook leaves for a command that echoed items, open as at its pre-check.
func pend(t *testing.T, repo string, items ...int) risk.Pending {
	t.Helper()
	return addPending(t, repo, risk.Pending{Items: items})
}

// pendUndeclared records the entry the hook leaves for a command that echoed no risk.
func pendUndeclared(t *testing.T, repo string) risk.Pending {
	t.Helper()
	return addPending(t, repo, risk.Pending{Undeclared: true})
}

func addPending(t *testing.T, repo string, p risk.Pending) risk.Pending {
	t.Helper()
	gitDir, err := gitOutput(repo, "rev-parse", "--absolute-git-dir")
	if err != nil {
		t.Fatal(err)
	}
	pendingSeq++
	entries := headReflog(gitDir)
	p.ID, p.Since, p.SinceAnchor = "toolu_"+strconv.Itoa(pendingSeq), len(entries), anchorAt(entries, len(entries))
	if err := risk.AddPending(risk.PendingPath(gitDir), p); err != nil {
		t.Fatal(err)
	}
	return p
}

// ended runs what the post hook of each command does to its entry: it closes it.
func ended(t *testing.T, repo string, ps ...risk.Pending) {
	t.Helper()
	gitDir, err := gitOutput(repo, "rev-parse", "--absolute-git-dir")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range ps {
		if err := closeRisk(repo, gitDir, p.ID); err != nil {
			t.Fatal(err)
		}
	}
}

func storeOf(t *testing.T, repo string) []risk.Declaration {
	t.Helper()
	common, err := commonDir(repo)
	if err != nil {
		t.Fatal(err)
	}
	decls, err := risk.Load(risk.StorePath(common))
	if err != nil {
		t.Fatal(err)
	}
	return decls
}

func declOf(t *testing.T, decls []risk.Declaration, sha string) (risk.Declaration, bool) {
	t.Helper()
	for _, d := range decls {
		if d.SHA == sha {
			return d, true
		}
	}
	return risk.Declaration{}, false
}

func settled(t *testing.T, repo string) []risk.Declaration {
	t.Helper()
	if err := settleRisk(repo); err != nil {
		t.Fatal(err)
	}
	return storeOf(t, repo)
}

func itemsAt(t *testing.T, decls []risk.Declaration, sha string) []int {
	t.Helper()
	d, ok := declOf(t, decls, sha)
	if !ok {
		t.Fatalf("no declaration for %s in %+v", sha, decls)
	}
	return d.Items
}

func TestSettleBindsAPendingDeclarationToItsLandedCommit(t *testing.T) {
	repo := identityRepo(t)
	p := pend(t, repo, 2)
	gitIn(t, repo, "commit", "-q", "-m", "feat: a")
	ended(t, repo, p)
	decls := settled(t, repo)
	d, ok := declOf(t, decls, headOf(t, repo))
	at, _ := gitOutput(repo, "log", "-1", "--format=%at")
	if !ok || len(decls) != 1 || d.Email != "t@e" || strconv.FormatInt(d.Time, 10) != at || !slices.Equal(d.Items, []int{2}) {
		t.Fatalf("store = %+v, head author time %s", decls, at)
	}
	if p := pendingIn(t, repo); len(p) != 0 {
		t.Errorf("pending kept after its command ended and its commit was bound: %+v", p)
	}
	if again := settled(t, repo); !reflect.DeepEqual(again, decls) {
		t.Errorf("a second settle changed the store: %+v", again)
	}
}

func TestSettleBindsEveryCommitOfOneCommand(t *testing.T) {
	repo := identityRepo(t)
	p := pend(t, repo, 1)
	gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "feat: a")
	first := headOf(t, repo)
	gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "feat: b")
	ended(t, repo, p)
	decls := settled(t, repo)
	for _, sha := range []string{first, headOf(t, repo)} {
		if d, ok := declOf(t, decls, sha); !ok || !slices.Equal(d.Items, []int{1}) {
			t.Errorf("commit %s: %+v %v", sha, d, ok)
		}
	}
	if len(decls) != 2 || len(pendingIn(t, repo)) != 0 {
		t.Errorf("store %+v, pending %+v", decls, pendingIn(t, repo))
	}
}

func TestSettleLeavesACommitOnlyOtherCommandsLandedUnrecorded(t *testing.T) {
	repo := identityRepo(t)
	gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "scratch")
	p := pend(t, repo, 3)
	gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "feat: a")
	ended(t, repo, p)
	decls := settled(t, repo)
	if len(decls) != 1 || decls[0].SHA != headOf(t, repo) {
		t.Errorf("store = %+v", decls)
	}
}

func TestSettleKeepsAnOpenDeclarationUntilItsCommandEnds(t *testing.T) {
	repo := identityRepo(t)
	p := pend(t, repo, 5)
	if decls := settled(t, repo); len(decls) != 0 || len(pendingIn(t, repo)) != 1 {
		t.Fatalf("before any commit: store %+v, pending %+v", decls, pendingIn(t, repo))
	}
	gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "feat: a")
	if decls := settled(t, repo); len(decls) != 1 || len(pendingIn(t, repo)) != 1 {
		t.Fatalf("a commit of the open command: store %+v, pending %+v", decls, pendingIn(t, repo))
	}
	gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "feat: b")
	ended(t, repo, p)
	if decls := settled(t, repo); len(decls) != 2 || len(pendingIn(t, repo)) != 0 {
		t.Errorf("once ended: store %+v, pending %+v", decls, pendingIn(t, repo))
	}
}

func TestSettleKeepsANoneDeclaration(t *testing.T) {
	repo := identityRepo(t)
	p := pend(t, repo)
	gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "feat: a")
	ended(t, repo, p)
	decls := settled(t, repo)
	if d, ok := declOf(t, decls, headOf(t, repo)); !ok || len(d.Items) != 0 {
		t.Fatalf("store = %+v", decls)
	}
	if items, found := risk.Lookup(decls, decls[0].Email, decls[0].Time); !found || len(items) != 0 {
		t.Errorf("lookup = %v %v", items, found)
	}
}

func TestSettleBindsTheFirstCommitOfAnUnbornHead(t *testing.T) {
	repo := t.TempDir()
	gitIn(t, repo, "init", "-q", "-b", "feat/x")
	p := pend(t, repo, 1)
	if decls := settled(t, repo); len(decls) != 0 {
		t.Fatalf("store = %+v before the commit", decls)
	}
	gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "feat: a")
	ended(t, repo, p)
	decls := settled(t, repo)
	if d, ok := declOf(t, decls, headOf(t, repo)); !ok || !slices.Equal(d.Items, []int{1}) || len(pendingIn(t, repo)) != 0 {
		t.Errorf("store %+v, pending %+v", decls, pendingIn(t, repo))
	}
}

func TestSettleBindsAWorktreesCommitIntoTheSharedStore(t *testing.T) {
	repo := identityRepo(t)
	gitIn(t, repo, "commit", "-q", "-m", "feat: base")
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/wt", wt)
	inWt := pend(t, wt, 4)
	pend(t, repo, 6)
	gitIn(t, wt, "commit", "-q", "--allow-empty", "-m", "feat: wt")
	ended(t, wt, inWt)
	decls := settled(t, wt)
	if d, ok := declOf(t, decls, headOf(t, wt)); !ok || !slices.Equal(d.Items, []int{4}) || len(decls) != 1 {
		t.Fatalf("store = %+v", decls)
	}
	if p := pendingIn(t, repo); len(p) != 1 || !slices.Equal(p[0].Items, []int{6}) {
		t.Errorf("the main worktree's pending = %+v", p)
	}
	if decls := storeOf(t, repo); len(decls) != 1 {
		t.Errorf("main worktree sees %+v", decls)
	}
}

func TestSettleAnAmendReplacesOnlyTheCommitItRewrote(t *testing.T) {
	repo := identityRepo(t)
	p1 := pend(t, repo, 1)
	commitAt(t, repo, "feat: a", false)
	a := headOf(t, repo)
	ended(t, repo, p1)
	p2 := pend(t, repo, 5)
	commitAt(t, repo, "feat: b", false)
	b := headOf(t, repo)
	ended(t, repo, p2)
	if decls := settled(t, repo); len(decls) != 2 {
		t.Fatalf("store = %+v", decls)
	}
	p3 := pend(t, repo)
	commitAt(t, repo, "feat: b reworded", true)
	ended(t, repo, p3)
	decls := settled(t, repo)
	if _, ok := declOf(t, decls, b); ok {
		t.Errorf("the rewritten commit kept its declaration: %+v", decls)
	}
	if d, ok := declOf(t, decls, a); !ok || !slices.Equal(d.Items, []int{1}) {
		t.Errorf("the other commit's declaration = %+v %v", d, ok)
	}
	if d, ok := declOf(t, decls, headOf(t, repo)); !ok || len(d.Items) != 0 || len(decls) != 2 {
		t.Errorf("store = %+v", decls)
	}
}

func TestSettleAnAmendInTheCommandOfItsCommitKeepsOneDeclaration(t *testing.T) {
	repo := identityRepo(t)
	p := pend(t, repo, 2)
	commitAt(t, repo, "feat: a", false)
	commitAt(t, repo, "feat: a reworded", true)
	ended(t, repo, p)
	decls := settled(t, repo)
	if len(decls) != 1 || decls[0].SHA != headOf(t, repo) || len(pendingIn(t, repo)) != 0 {
		t.Errorf("store %+v, pending %+v", decls, pendingIn(t, repo))
	}
}

func TestSettleAnAmendCoveredByTwoEntriesUnionsWithTheStoredItems(t *testing.T) {
	repo := identityRepo(t)
	p := pend(t, repo, 2)
	commitAt(t, repo, "feat: a", false)
	ended(t, repo, p)
	settled(t, repo)
	x, y := pend(t, repo, 5), pend(t, repo, 6)
	commitAt(t, repo, "feat: a reworded", true)
	ended(t, repo, x, y)
	decls := settled(t, repo)
	if len(decls) != 1 || !slices.Equal(decls[0].Items, []int{2, 5, 6}) || decls[0].SHA != headOf(t, repo) {
		t.Errorf("store = %+v", decls)
	}
}

func TestSettleAnAmendCoveredByOneDeclaredEntryReplaces(t *testing.T) {
	for _, withUndeclared := range []bool{false, true} {
		repo := identityRepo(t)
		p := pend(t, repo, 2)
		commitAt(t, repo, "feat: a", false)
		ended(t, repo, p)
		settled(t, repo)
		x := pend(t, repo, 5)
		ps := []risk.Pending{x}
		if withUndeclared {
			ps = append(ps, pendUndeclared(t, repo))
		}
		commitAt(t, repo, "feat: a reworded", true)
		ended(t, repo, ps...)
		decls := settled(t, repo)
		want := []int{5}
		if withUndeclared {
			// Another entry covering the amend, undeclared or not, leaves it unknown whose the rewrite is.
			want = []int{2, 5}
		}
		if len(decls) != 1 || !slices.Equal(decls[0].Items, want) || decls[0].SHA != headOf(t, repo) {
			t.Errorf("with an undeclared entry %v: store = %+v", withUndeclared, decls)
		}
	}
}

func TestSettleKeepsTheUnionForCommitsSharingAnAuthorEmailAndTime(t *testing.T) {
	repo := identityRepo(t)
	p1 := pend(t, repo, 2)
	commitAt(t, repo, "feat: a", false)
	ended(t, repo, p1)
	p2 := pend(t, repo, 5)
	commitAt(t, repo, "feat: b", false)
	ended(t, repo, p2)
	decls := settled(t, repo)
	if len(decls) != 2 || decls[0].Time != decls[1].Time || decls[0].Email != decls[1].Email {
		t.Fatalf("store = %+v", decls)
	}
	if items, _ := risk.Lookup(decls, decls[0].Email, decls[0].Time); !slices.Equal(items, []int{2, 5}) {
		t.Errorf("union = %v", items)
	}
}

func TestSettleRiskBindsOnlyTheCommitsAfterTheEntry(t *testing.T) {
	for _, c := range []struct {
		name  string
		start func(t *testing.T) string
		again func(t *testing.T, repo string)
	}{
		{"another branch at the same base", func(t *testing.T) string {
			repo := identityRepo(t)
			gitIn(t, repo, "commit", "-q", "-m", "feat: base")
			gitIn(t, repo, "branch", "b")
			gitIn(t, repo, "switch", "-q", "-c", "a")
			return repo
		}, func(t *testing.T, repo string) { gitIn(t, repo, "switch", "-q", "b") }},
		{"a soft reset after keeping a branch", func(t *testing.T) string {
			repo := identityRepo(t)
			gitIn(t, repo, "commit", "-q", "-m", "feat: base")
			return repo
		}, func(t *testing.T, repo string) {
			gitIn(t, repo, "branch", "keep")
			gitIn(t, repo, "reset", "-q", "--soft", "HEAD~1")
		}},
		{"an orphan branch for a second root", func(t *testing.T) string {
			repo := t.TempDir()
			gitIn(t, repo, "init", "-q", "-b", "feat/x")
			return repo
		}, func(t *testing.T, repo string) { gitIn(t, repo, "checkout", "-q", "--orphan", "o") }},
	} {
		t.Run(c.name, func(t *testing.T) {
			repo := c.start(t)
			p1 := pend(t, repo, 2)
			gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "feat: first")
			first := headOf(t, repo)
			ended(t, repo, p1)
			if decls := settled(t, repo); len(decls) != 1 {
				t.Fatalf("store = %+v", decls)
			}
			c.again(t, repo)
			p2 := pend(t, repo)
			gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "feat: second")
			ended(t, repo, p2)
			decls := settled(t, repo)
			if d, ok := declOf(t, decls, first); !ok || !slices.Equal(d.Items, []int{2}) {
				t.Errorf("the older commit's declaration = %+v %v", d, ok)
			}
			if d, ok := declOf(t, decls, headOf(t, repo)); !ok || len(d.Items) != 0 {
				t.Errorf("the newer commit's declaration = %+v %v", d, ok)
			}
			if len(decls) != 2 || len(pendingIn(t, repo)) != 0 {
				t.Errorf("store %+v, pending %+v", decls, pendingIn(t, repo))
			}
		})
	}
}

func TestSettleRiskUnionsCommandsThatRanTogether(t *testing.T) {
	for _, c := range []struct{ first, second []int }{{nil, []int{2}}, {[]int{3}, nil}} {
		repo := identityRepo(t)
		gitIn(t, repo, "commit", "-q", "-m", "feat: base")
		x, y := pend(t, repo, c.first...), pend(t, repo, c.second...)
		if decls := settled(t, repo); len(decls) != 0 {
			t.Fatalf("store = %+v before any commit", decls)
		}
		gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "feat: a")
		ended(t, repo, x, y)
		decls := settled(t, repo)
		want := mergeItems(c.first, c.second)
		if d, ok := declOf(t, decls, headOf(t, repo)); !ok || !slices.Equal(d.Items, want) || len(decls) != 1 {
			t.Errorf("first %v, second %v: store %+v, want the union %v", c.first, c.second, decls, want)
		}
		pendUndeclared(t, repo)
		if settled(t, repo); len(pendingIn(t, repo)) != 1 {
			t.Errorf("first %v, second %v: pending %+v", c.first, c.second, pendingIn(t, repo))
		}
	}
}

func TestSettleDoesNotBindStaleDeclarationToUnmarkedCommit(t *testing.T) {
	repo := identityRepo(t)
	gitIn(t, repo, "commit", "-q", "-m", "feat: base")
	pend(t, repo)
	u := pendUndeclared(t, repo)
	gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "feat: a")
	ended(t, repo, u)
	if decls := settled(t, repo); len(decls) != 0 {
		t.Errorf("store = %+v: the unmarked commit took a declaration", decls)
	}
}

func TestSettleStaleDeclarationDoesNotReplaceOnAmend(t *testing.T) {
	repo := identityRepo(t)
	p := pend(t, repo, 2)
	commitAt(t, repo, "feat: a", false)
	ended(t, repo, p)
	if decls := settled(t, repo); len(decls) != 1 {
		t.Fatalf("store = %+v", decls)
	}
	x, u := pend(t, repo), pendUndeclared(t, repo)
	commitAt(t, repo, "feat: a reworded", true)
	ended(t, repo, x, u)
	decls := settled(t, repo)
	if items, found := risk.Lookup(decls, "t@e", 1700000000); !found || !slices.Equal(items, []int{2}) || len(decls) != 1 {
		t.Errorf("store = %+v, lookup = %v %v", decls, items, found)
	}
}

func TestSettleConcurrentPendingKeepsUnion(t *testing.T) {
	repo := identityRepo(t)
	x, y := pend(t, repo, 2), pend(t, repo)
	commitAt(t, repo, "feat: a", false)
	a := headOf(t, repo)
	commitAt(t, repo, "feat: b", false)
	b := headOf(t, repo)
	ended(t, repo, x, y)
	decls := settled(t, repo)
	for _, sha := range []string{a, b} {
		if d, ok := declOf(t, decls, sha); !ok || !slices.Equal(d.Items, []int{2}) {
			t.Errorf("commit %s: %+v %v", sha, d, ok)
		}
	}
	if len(decls) != 2 || len(pendingIn(t, repo)) != 0 {
		t.Errorf("store %+v, pending %+v", decls, pendingIn(t, repo))
	}
}

func TestSettleAnOpenCommandThatNeverEndsAddsNothingToLaterCommands(t *testing.T) {
	repo := identityRepo(t)
	pend(t, repo, 2)
	later := pend(t, repo)
	gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "feat: a")
	a := headOf(t, repo)
	ended(t, repo, later)
	if got := itemsAt(t, settled(t, repo), a); !slices.Equal(got, []int{2}) {
		t.Fatalf("a = %v", got)
	}
	last := pend(t, repo)
	gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "feat: b")
	b := headOf(t, repo)
	ended(t, repo, last)
	decls := settled(t, repo)
	if got := itemsAt(t, decls, b); len(got) != 0 || len(decls) != 2 || len(pendingIn(t, repo)) != 1 {
		t.Errorf("b = %v, store %+v, pending %+v", got, decls, pendingIn(t, repo))
	}
}

func TestSettleAStaleUndeclaredEntryLetsALaterNoneBind(t *testing.T) {
	repo := identityRepo(t)
	pendUndeclared(t, repo)
	gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "feat: base")
	q := pend(t, repo)
	gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "feat: b")
	ended(t, repo, q)
	decls := settled(t, repo)
	if d, ok := declOf(t, decls, headOf(t, repo)); !ok || len(d.Items) != 0 || len(pendingIn(t, repo)) != 1 {
		t.Errorf("b = %+v %v, store %+v, pending %+v", d, ok, decls, pendingIn(t, repo))
	}
}

func TestSettleAnAmendUnderAStaleEntryStillReplaces(t *testing.T) {
	repo := identityRepo(t)
	p := pend(t, repo, 2)
	gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "feat: a")
	ended(t, repo, p)
	settled(t, repo)
	pend(t, repo, 7)
	gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "feat: b")
	b := headOf(t, repo)
	x := pend(t, repo, 5)
	gitIn(t, repo, "commit", "-q", "--allow-empty", "--amend", "-m", "feat: b reworded")
	ended(t, repo, x)
	decls := settled(t, repo)
	if got := itemsAt(t, decls, headOf(t, repo)); !slices.Equal(got, []int{5}) {
		t.Errorf("the amend = %v, store %+v", got, decls)
	}
	if _, ok := declOf(t, decls, b); ok {
		t.Errorf("the rewritten commit kept its declaration: %+v", decls)
	}
}

func TestNoVerifierIsDueForANoneCommitUnderAStaleEntry(t *testing.T) {
	repo := riskRepo(t)
	stale := `echo "Risk: item 2" && git commit -m "feat: stale"`
	if decision, reason := preBash(t, repo, stale, "toolu_stale", nil); decision != "" {
		t.Fatalf("%s %s", decision, reason)
	}
	// a takes the stale entry's item 2, since both started at one position; a fixed author time keeps it from
	// sharing b's author email and second, which the store would union.
	runCommand(t, repo, "toolu_a", `echo "Risk: none" && git commit -m "feat: a"`, func() { commitAt(t, repo, "feat: a", false) })
	runCommand(t, repo, "toolu_b", `echo "Risk: none" && git commit -m "feat: b"`, func() { commitEmpty(t, repo, "feat: b") })
	if got := itemsAt(t, storeOf(t, repo), headOf(t, repo)); len(got) != 0 {
		t.Errorf("b = %v", got)
	}
	if got := verifierDue(repo); got != "" {
		t.Errorf("verifierDue = %q", got)
	}
	if p := pendingIn(t, repo); len(p) != 1 || p[0].ID != "toolu_stale" {
		t.Errorf("pending = %+v", p)
	}
}

func TestSettleUndeclaredEntryInASharedWindowAddsNothing(t *testing.T) {
	repo := identityRepo(t)
	x, u := pend(t, repo, 2), pendUndeclared(t, repo)
	commitAt(t, repo, "feat: a", false)
	commitAt(t, repo, "feat: b", false)
	ended(t, repo, x, u)
	decls := settled(t, repo)
	if items, _ := risk.Lookup(decls, "t@e", 1700000000); !slices.Equal(items, []int{2}) || len(decls) != 2 || len(pendingIn(t, repo)) != 0 {
		t.Errorf("store %+v, pending %+v", decls, pendingIn(t, repo))
	}
}

func TestSettleAnUndeclaredCommitEndsAtTheNextCommand(t *testing.T) {
	repo := identityRepo(t)
	u := pendUndeclared(t, repo)
	gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "feat: a")
	ended(t, repo, u)
	p := pend(t, repo, 3)
	gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "feat: b")
	ended(t, repo, p)
	decls := settled(t, repo)
	if d, ok := declOf(t, decls, headOf(t, repo)); !ok || !slices.Equal(d.Items, []int{3}) || len(decls) != 1 || len(pendingIn(t, repo)) != 0 {
		t.Errorf("store %+v, pending %+v", decls, pendingIn(t, repo))
	}
}

func TestSettleAnInterleavedCommandKeepsItsOwnItems(t *testing.T) {
	repo := identityRepo(t)
	a := pend(t, repo, 2)
	b := pend(t, repo)
	commitAt(t, repo, "feat: b", false)
	bSHA := headOf(t, repo)
	ended(t, repo, b)
	settled(t, repo)
	c := pend(t, repo)
	commitAt(t, repo, "feat: a", false)
	aSHA := headOf(t, repo)
	commitAt(t, repo, "feat: c", false)
	cSHA := headOf(t, repo)
	ended(t, repo, c)
	settled(t, repo)
	ended(t, repo, a)
	decls := settled(t, repo)
	if got := itemsAt(t, decls, aSHA); !slices.Equal(got, []int{2}) {
		t.Errorf("a = %v: its declaration was lost to a newer pre-check", got)
	}
	for name, sha := range map[string]string{"b": bSHA, "c": cSHA} {
		if got := itemsAt(t, decls, sha); len(got) != 0 && !slices.Equal(got, []int{2}) {
			t.Errorf("%s = %v", name, got)
		}
	}
	if len(decls) != 3 || len(pendingIn(t, repo)) != 0 {
		t.Errorf("store %+v, pending %+v", decls, pendingIn(t, repo))
	}
}

func TestSettleAnAmendAfterAnEndedCommandWithoutCommitsKeepsTheStoredItems(t *testing.T) {
	repo := identityRepo(t)
	p := pend(t, repo, 2)
	commitAt(t, repo, "feat: a", false)
	ended(t, repo, p)
	settled(t, repo)
	noCommit := pend(t, repo, 6)
	ended(t, repo, noCommit)
	settled(t, repo)
	u := pendUndeclared(t, repo)
	commitAt(t, repo, "feat: a reworded", true)
	ended(t, repo, u)
	decls := settled(t, repo)
	if len(decls) != 1 || decls[0].SHA != headOf(t, repo) || !slices.Equal(decls[0].Items, []int{2}) {
		t.Errorf("store = %+v", decls)
	}
	if len(pendingIn(t, repo)) != 0 {
		t.Errorf("pending = %+v", pendingIn(t, repo))
	}
}

func TestSettleTwiceAfterEntriesAreRemovedChangesNothing(t *testing.T) {
	repo := identityRepo(t)
	p := pend(t, repo, 2)
	commitAt(t, repo, "feat: a", false)
	ended(t, repo, p)
	first := settled(t, repo)
	if len(pendingIn(t, repo)) != 0 {
		t.Fatalf("pending = %+v", pendingIn(t, repo))
	}
	q := pend(t, repo)
	commitAt(t, repo, "feat: a reworded", true)
	ended(t, repo, q)
	second := settled(t, repo)
	if third := settled(t, repo); !reflect.DeepEqual(third, second) || len(second) != 1 || len(first) != 1 {
		t.Errorf("first %+v, second %+v, third %+v", first, second, third)
	}
	if got := second[0].Items; len(got) != 0 {
		t.Errorf("the amend's none was changed to %v", got)
	}
}

func TestSettleNeverNarrowsAStoredUnion(t *testing.T) {
	repo := identityRepo(t)
	x := pend(t, repo, 2)
	pend(t, repo, 5)
	gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "feat: a")
	sha := headOf(t, repo)
	if got := itemsAt(t, settled(t, repo), sha); !slices.Equal(got, []int{2, 5}) {
		t.Fatalf("union = %v", got)
	}
	// A settle that crashed before moving the watermark binds again, here with only one entry left.
	gitDir, _ := gitOutput(repo, "rev-parse", "--absolute-git-dir")
	if err := os.Remove(filepath.Join(gitDir, "bushi", "risk-bound.json")); err != nil {
		t.Fatal(err)
	}
	left := fmt.Sprintf(`{"declarations": [{"id": %q, "since": %d, "items": [2]}]}`, x.ID, x.Since)
	if err := os.WriteFile(risk.PendingPath(gitDir), []byte(left), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := itemsAt(t, settled(t, repo), sha); !slices.Equal(got, []int{2, 5}) {
		t.Errorf("after a second settle: %v", got)
	}
}

func TestSettleAReflogShorterThanAnEntryCoversEverythingLeft(t *testing.T) {
	repo := identityRepo(t)
	for _, s := range []string{"c1", "c2", "c3"} {
		gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "feat: "+s)
	}
	p := pend(t, repo, 3)
	gitDir, _ := gitOutput(repo, "rev-parse", "--absolute-git-dir")
	log := filepath.Join(gitDir, "logs", "HEAD")
	b, _ := os.ReadFile(log)
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if err := os.WriteFile(log, []byte(lines[len(lines)-1]+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "feat: c4")
	ended(t, repo, p)
	decls := settled(t, repo)
	if got := itemsAt(t, decls, headOf(t, repo)); !slices.Equal(got, []int{3}) {
		t.Errorf("the commit after the expiry = %v, store %+v", got, decls)
	}
}

func TestSettleRiskSkipsOtherReflogMoves(t *testing.T) {
	repo := identityRepo(t)
	gitIn(t, repo, "commit", "-q", "-m", "feat: base")
	base := headOf(t, repo)
	gitIn(t, repo, "switch", "-q", "-c", "side")
	stage(t, repo, "side.txt", "s\n")
	gitIn(t, repo, "commit", "-q", "-m", "feat: side")
	side := headOf(t, repo)
	gitIn(t, repo, "switch", "-q", "feat/x")
	stage(t, repo, "main.txt", "m\n")
	gitIn(t, repo, "commit", "-q", "-m", "feat: main")
	main := headOf(t, repo)
	gitIn(t, repo, "reset", "-q", "--hard", base)
	p := pend(t, repo, 4)
	gitIn(t, repo, "cherry-pick", side)
	gitIn(t, repo, "reset", "-q", "--hard", base)
	gitIn(t, repo, "switch", "-q", "side")
	gitIn(t, repo, "rebase", "-q", main)
	gitIn(t, repo, "switch", "-q", "feat/x")
	gitIn(t, repo, "reset", "-q", "--hard", base)
	gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "feat: new")
	ended(t, repo, p)
	decls := settled(t, repo)
	if d, ok := declOf(t, decls, headOf(t, repo)); !ok || !slices.Equal(d.Items, []int{4}) || len(decls) != 1 || len(pendingIn(t, repo)) != 0 {
		t.Errorf("store %+v, pending %+v", decls, pendingIn(t, repo))
	}
}

func TestSettleWithNothingPendingTouchesNothing(t *testing.T) {
	repo := identityRepo(t)
	gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "feat: a")
	if err := settleRisk(repo); err != nil {
		t.Fatal(err)
	}
	common, _ := commonDir(repo)
	if _, err := os.Stat(risk.StorePath(common)); err == nil {
		t.Error("a store was written with nothing pending")
	}
	if err := settleRisk(t.TempDir()); err != nil {
		t.Errorf("outside a repository: %v", err)
	}
}

func TestSettleLeavesPendingAloneWhenTheStoreCannotBeRead(t *testing.T) {
	repo := identityRepo(t)
	p := pend(t, repo, 2)
	gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "feat: a")
	ended(t, repo, p)
	common, _ := commonDir(repo)
	path := risk.StorePath(common)
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	_ = os.WriteFile(path, []byte("{}"), 0o644)
	if err := settleRisk(repo); err == nil {
		t.Error("settle over an unreadable store returned no error")
	}
	if b, _ := os.ReadFile(path); strings.TrimSpace(string(b)) != "{}" || len(pendingIn(t, repo)) != 1 {
		t.Errorf("store %q, pending %+v", b, pendingIn(t, repo))
	}
}

// runCommand runs one Bash command through both hooks as Claude Code does: its pre-check, the commits it
// runs, then its post hook.
func runCommand(t *testing.T, repo, id, cmd string, run func()) {
	t.Helper()
	if decision, reason := preBash(t, repo, cmd, id, nil); decision != "" {
		t.Fatalf("%s: %s %s", cmd, decision, reason)
	}
	run()
	postBash(t, repo, cmd, id)
}

// The pre hook keeps the entry of a commit in a repository the command creates in the enclosing one, since that
// directory does not exist yet; the post hook, which runs in the directory the command left, closes it there.
func TestACommitInARepositoryTheCommandCreatesLeavesNothingOpen(t *testing.T) {
	for _, tc := range []struct{ cmd, made string }{
		{`git init -q %[1]s && cd %[1]s && git commit -m "feat: a" --allow-empty`, "sub"},
		{`mkdir -p %[1]s && cd %[1]s && git init -q && git commit -m "feat: a" --allow-empty`, "a/b"},
	} {
		repo := identityRepo(t)
		before := headOf(t, repo)
		made := filepath.Join(repo, tc.made)
		cmd := fmt.Sprintf(tc.cmd, made)
		if decision, reason := preBash(t, repo, cmd, "toolu_new", nil); decision != "" {
			t.Fatalf("%s: %s %s", cmd, decision, reason)
		}
		if err := os.MkdirAll(made, 0o755); err != nil {
			t.Fatal(err)
		}
		gitIn(t, made, "init", "-q")
		gitIn(t, made, "-c", "user.name=t", "-c", "user.email=t@e", "commit", "-q", "--allow-empty", "-m", "feat: a")
		postBash(t, made, cmd, "toolu_new")
		for _, p := range pendingIn(t, repo) {
			if p.Until == 0 {
				t.Errorf("%s: entry %+v left open in the enclosing repository", cmd, p)
			}
		}
		if headOf(t, repo) != before {
			t.Errorf("%s: the enclosing repository's HEAD moved", cmd)
		}
	}
}

func TestSettleAfterReflogExpiry(t *testing.T) {
	for _, shrink := range [][]string{{"reflog", "expire", "--expire=now", "--all"}, {"gc", "-q"}} {
		t.Run(shrink[0], func(t *testing.T) {
			repo := identityRepo(t)
			commitAt(t, repo, "chore: init", false)
			none := `echo "Risk: none" && git commit -m "feat: b"`
			runCommand(t, repo, "toolu_none", none, func() { commitAt(t, repo, "feat: b", false) })
			if decls := storeOf(t, repo); len(decls) != 1 {
				t.Fatalf("store = %+v", decls)
			}
			before := len(headReflog(filepath.Join(repo, ".git")))
			gitIn(t, repo, shrink...)
			if n := len(headReflog(filepath.Join(repo, ".git"))); n >= before {
				t.Fatalf("the reflog went from %d to %d entries", before, n)
			}
			// As many new commits as the reflog had entries: each lands below the old watermark.
			var shas []string
			cmd := `echo "Risk: item 2"`
			for i := range before {
				cmd += fmt.Sprintf(` && git commit -m "feat: c%d"`, i)
			}
			runCommand(t, repo, "toolu_new", cmd, func() {
				for i := range before {
					commitAt(t, repo, fmt.Sprintf("feat: c%d", i), false)
					shas = append(shas, headOf(t, repo))
				}
			})
			decls := storeOf(t, repo)
			for _, sha := range shas {
				if d, ok := declOf(t, decls, sha); !ok || !slices.Contains(d.Items, 2) {
					t.Errorf("commit %s: %+v %v, store %+v", sha, d, ok, decls)
				}
			}
			if p := pendingIn(t, repo); len(p) != 0 {
				t.Errorf("pending = %+v", p)
			}
		})
	}
}

const forcePush = " && git push --force origin HEAD:main"

func TestDeniedCommandLeavesNoPending(t *testing.T) {
	repo := identityRepo(t)
	gitIn(t, repo, "config", "user.email", "t@e")
	x := `echo "Risk: item 6" && git commit -m "feat: x"`
	runCommand(t, repo, "toolu_x", x, func() { commitAt(t, repo, "feat: x", false) })
	xSHA := headOf(t, repo)
	denied := `echo "Risk: item 2" && git commit -m "feat: y"` + forcePush
	if decision, _ := preBash(t, repo, denied, "toolu_denied", nil); decision != "deny" {
		t.Fatalf("decision %q", decision)
	}
	if p := pendingIn(t, repo); len(p) != 0 {
		t.Fatalf("a denied command left %+v", p)
	}
	amend := `echo "Risk: item 6" && git commit --amend --no-edit`
	runCommand(t, repo, "toolu_amend", amend, func() { gitIn(t, repo, "commit", "-q", "--allow-empty", "--amend", "-m", "feat: x reworded") })
	decls := storeOf(t, repo)
	if _, ok := declOf(t, decls, xSHA); ok || len(decls) != 1 || !slices.Equal(decls[0].Items, []int{6}) {
		t.Errorf("store = %+v", decls)
	}
}

func TestUnmarkedAmendUnderOneDeclaredWindowKeepsUnion(t *testing.T) {
	repo := identityRepo(t)
	gitIn(t, repo, "config", "user.email", "t@e")
	x := `echo "Risk: item 6" && git commit -m "feat: x"`
	runCommand(t, repo, "toolu_x", x, func() { commitAt(t, repo, "feat: x", false) })
	a := `echo "Risk: item 2" && git commit -m "feat: a"`
	if decision, reason := preBash(t, repo, a, "toolu_a", nil); decision != "" {
		t.Fatalf("%s %s", decision, reason)
	}
	// An amend without a marker is refused, so it runs outside the hook.
	gitIn(t, repo, "commit", "-q", "--allow-empty", "--amend", "-m", "feat: x reworded")
	postBash(t, repo, "git status", "toolu_status")
	if got := itemsAt(t, storeOf(t, repo), headOf(t, repo)); !slices.Equal(got, []int{2, 6}) {
		t.Errorf("the amend's items = %v", got)
	}
}

func TestDeniedUnmarkedLeavesNoneBinding(t *testing.T) {
	repo := identityRepo(t)
	denied := `git commit -m "feat: x"` + forcePush
	if decision, _ := preBash(t, repo, denied, "toolu_denied", nil); decision != "deny" {
		t.Fatalf("decision %q", decision)
	}
	none := `echo "Risk: none" && git commit -m "feat: y"`
	runCommand(t, repo, "toolu_none", none, func() { gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "feat: y") })
	if d, ok := declOf(t, storeOf(t, repo), headOf(t, repo)); !ok || len(d.Items) != 0 {
		t.Errorf("the commit's declaration = %+v %v", d, ok)
	}
}

// dropOldestReflogLines keeps the last n lines of HEAD's reflog, as git reflog expire would.
func dropOldestReflogLines(t *testing.T, repo string, n int) {
	t.Helper()
	gitDir, _ := gitOutput(repo, "rev-parse", "--absolute-git-dir")
	log := filepath.Join(gitDir, "logs", "HEAD")
	b, _ := os.ReadFile(log)
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if err := os.WriteFile(log, []byte(strings.Join(lines[len(lines)-n:], "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestSettleAnOpenEntryWhoseStartTheReflogLostStartsAgainAtTheWatermark(t *testing.T) {
	repo := identityRepo(t)
	for _, s := range []string{"c1", "c2", "c3"} {
		gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "feat: "+s)
	}
	p := pend(t, repo, 3)
	dropOldestReflogLines(t, repo, 1)
	gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "feat: c4")
	c4 := headOf(t, repo)
	settled(t, repo)
	gitDir, _ := gitOutput(repo, "rev-parse", "--absolute-git-dir")
	entries := headReflog(gitDir)
	if got := pendingIn(t, repo); len(got) != 1 || got[0].ID != p.ID || got[0].Until != 0 || got[0].Since != len(entries) || !anchored(entries, got[0].Since, got[0].SinceAnchor) {
		t.Fatalf("pending = %+v, reflog of %d", got, len(entries))
	}
	gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "feat: c5")
	ended(t, repo, p)
	decls := settled(t, repo)
	for _, sha := range []string{c4, headOf(t, repo)} {
		if got := itemsAt(t, decls, sha); !slices.Equal(got, []int{3}) {
			t.Errorf("commit %s = %v", sha, got)
		}
	}
	if len(pendingIn(t, repo)) != 0 {
		t.Errorf("pending = %+v", pendingIn(t, repo))
	}
}

func TestSettleAClosedEntryWhoseEndTheReflogLostIsSettledAndDropped(t *testing.T) {
	repo := identityRepo(t)
	gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "feat: base")
	p := pend(t, repo, 3)
	gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "feat: a")
	a := headOf(t, repo)
	ended(t, repo, p)
	dropOldestReflogLines(t, repo, 1)
	decls := settled(t, repo)
	if got := itemsAt(t, decls, a); !slices.Equal(got, []int{3}) || len(pendingIn(t, repo)) != 0 {
		t.Errorf("a = %v, pending %+v", got, pendingIn(t, repo))
	}
	if again := settled(t, repo); !reflect.DeepEqual(again, decls) {
		t.Errorf("a second settle changed the store: %+v", again)
	}
}

// breakStore makes the store unreadable, so a settle that binds a commit fails.
func breakStore(t *testing.T, repo string) {
	t.Helper()
	common, err := commonDir(repo)
	if err != nil {
		t.Fatal(err)
	}
	path := risk.StorePath(common)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
}

// closedUnsettled leaves a command that declared item 2, committed and ended, whose post hook never settled.
func closedUnsettled(t *testing.T, repo string) {
	t.Helper()
	p := pend(t, repo, 2)
	commitAt(t, repo, "feat: a", false)
	ended(t, repo, p)
}

func TestSettleAfterTheOldestReflogLinesAreDeleted(t *testing.T) {
	for k := 1; k <= 3; k++ {
		t.Run(strconv.Itoa(k), func(t *testing.T) {
			repo := identityRepo(t)
			for _, s := range []string{"c1", "c2", "c3"} {
				commitAt(t, repo, "feat: "+s, false)
			}
			none := `echo "Risk: none" && git commit -m "feat: base"`
			runCommand(t, repo, "toolu_none", none, func() { commitAt(t, repo, "feat: base", false) })
			gitDir := filepath.Join(repo, ".git")
			for range k {
				gitIn(t, repo, "reflog", "delete", fmt.Sprintf("HEAD@{%d}", len(headReflog(gitDir))-1))
			}
			for i := range k - 1 {
				commitAt(t, repo, fmt.Sprintf("feat: outside%d", i), false)
			}
			runCommand(t, repo, "toolu_item2", `echo "Risk: item 2" && `+markedCommit, func() { commitAt(t, repo, "feat: a", false) })
			if got := itemsAt(t, storeOf(t, repo), headOf(t, repo)); !slices.Equal(got, []int{2}) {
				t.Errorf("the hook commit = %v", got)
			}
		})
	}
}

func TestSettleACommandThatExpiresTheReflogBetweenItsCommits(t *testing.T) {
	for j := range 4 {
		t.Run(strconv.Itoa(j), func(t *testing.T) {
			repo := identityRepo(t)
			for _, s := range []string{"c1", "c2"} {
				commitAt(t, repo, "feat: "+s, false)
			}
			cmd := `echo "Risk: item 2" && git reflog expire --expire=now --all`
			for i := range j {
				cmd += fmt.Sprintf(` && git commit --allow-empty -m "feat: e%d"`, i)
			}
			cmd += ` && git commit -a -m "feat: z"`
			var shas []string
			runCommand(t, repo, "toolu_expire", cmd, func() {
				gitIn(t, repo, "reflog", "expire", "--expire=now", "--all")
				for i := range j + 1 {
					commitAt(t, repo, fmt.Sprintf("feat: e%d", i), false)
					shas = append(shas, headOf(t, repo))
				}
			})
			decls := storeOf(t, repo)
			for _, sha := range shas {
				if got := itemsAt(t, decls, sha); !slices.Equal(got, []int{2}) {
					t.Errorf("commit %s = %v", sha, got)
				}
			}
		})
	}
}

func TestAnAmendAfterAPreCheckThatNeverRanKeepsTheStoredItemsAndTheNewOnes(t *testing.T) {
	repo := identityRepo(t)
	gitIn(t, repo, "config", "user.email", "t@e")
	x := `echo "Risk: item 6" && git commit -m "feat: x"`
	runCommand(t, repo, "toolu_x", x, func() { commitAt(t, repo, "feat: x", false) })
	never := `echo "Risk: none" && git commit -m "feat: never"`
	if decision, reason := preBash(t, repo, never, "toolu_never", nil); decision != "" {
		t.Fatalf("%s %s", decision, reason)
	}
	amend := `echo "Risk: item 2" && git commit --amend --no-edit`
	runCommand(t, repo, "toolu_amend", amend, func() { commitAt(t, repo, "feat: x reworded", true) })
	if got := itemsAt(t, storeOf(t, repo), headOf(t, repo)); !slices.Equal(got, []int{2, 6}) {
		t.Errorf("the amend's items = %v", got)
	}
}

func TestAnAmendOutsideTheHookUnderAStaleOpenEntryKeepsTheStoredItems(t *testing.T) {
	repo := identityRepo(t)
	runCommand(t, repo, "toolu_a", `echo "Risk: item 2" && `+markedCommit, func() { commitAt(t, repo, "feat: a", false) })
	stale := `echo "Risk: none" && git commit -m "feat: b"`
	if decision, reason := preBash(t, repo, stale, "toolu_stale", nil); decision != "" {
		t.Fatalf("%s %s", decision, reason)
	}
	commitAt(t, repo, "feat: a reworded", true)
	runCommand(t, repo, "toolu_log", "git log --oneline", func() {})
	decls := storeOf(t, repo)
	if got := itemsAt(t, decls, headOf(t, repo)); !slices.Equal(got, []int{2}) || len(decls) != 1 {
		t.Errorf("store = %+v", decls)
	}
}

func TestSettleAnAmendCoveredByOneEntryReplacesOnlyOnceTheEntryIsClosed(t *testing.T) {
	repo := identityRepo(t)
	p := pend(t, repo, 2)
	commitAt(t, repo, "feat: a", false)
	ended(t, repo, p)
	settled(t, repo)
	q := pend(t, repo, 5)
	commitAt(t, repo, "feat: a reworded", true)
	if got := itemsAt(t, settled(t, repo), headOf(t, repo)); !slices.Equal(got, []int{2, 5}) {
		t.Fatalf("under the open entry: %v", got)
	}
	ended(t, repo, q)
	if got := itemsAt(t, settled(t, repo), headOf(t, repo)); !slices.Equal(got, []int{2, 5}) {
		t.Errorf("once the entry closed, the index bound before changed to %v", got)
	}
}

func TestACommitBehindTimeOrInsideAnIfBindsItsMarker(t *testing.T) {
	for _, cmd := range []string{
		`echo "Risk: item 2"; time ` + markedCommit,
		`if true; then echo "Risk: item 2"; ` + markedCommit + `; fi`,
		`time ` + markedCommit + `; echo "Risk: item 2"`,
	} {
		repo := identityRepo(t)
		runCommand(t, repo, "toolu_x", cmd, func() { commitAt(t, repo, "feat: a", false) })
		if got := itemsAt(t, storeOf(t, repo), headOf(t, repo)); !slices.Equal(got, []int{2}) {
			t.Errorf("%s: %v", cmd, got)
		}
	}
}

func TestAnyCommitFormRunInTheBackgroundIsDenied(t *testing.T) {
	for _, cmd := range []string{
		"time " + markedCommit + " &",
		"for i in 1 2; do " + markedCommit + "; done &",
		"if true; then " + markedCommit + "; fi &",
	} {
		repo := identityRepo(t)
		if decision, reason := preBash(t, repo, cmd, "toolu_bg", nil); decision != "deny" || !strings.Contains(reason, "in the background") {
			t.Errorf("%s: %q %q", cmd, decision, reason)
		}
	}
}

func TestACommitIsAllowedAndBoundWhileTheHEADReflogExistsWhateverCoreLogAllRefUpdatesSays(t *testing.T) {
	repo := identityRepo(t)
	commitAt(t, repo, "chore: init", false)
	gitIn(t, repo, "config", "core.logAllRefUpdates", "false")
	runCommand(t, repo, "toolu_x", `echo "Risk: item 2" && `+markedCommit, func() { commitAt(t, repo, "feat: a", false) })
	if got := itemsAt(t, storeOf(t, repo), headOf(t, repo)); !slices.Equal(got, []int{2}) {
		t.Errorf("items = %v", got)
	}
}

func TestSettleWarnsOnceWhereAHookCannotBindADeclaration(t *testing.T) {
	const warning = "could not be bound"
	count := func(s string) int { return strings.Count(s, warning) }
	t.Run("post hook", func(t *testing.T) {
		repo := identityRepo(t)
		closedUnsettled(t, repo)
		breakStore(t, repo)
		out := runSizeHook(t, map[string]any{"cwd": repo, "tool_use_id": "toolu_s", "tool_input": map[string]any{"command": "git status"}})
		if count(out) != 1 {
			t.Errorf("the post hook's output holds %d warnings: %q", count(out), out)
		}
		if p := pendingIn(t, repo); len(p) != 1 {
			t.Errorf("a failed settle changed the pending entries: %+v", p)
		}
	})
	t.Run("post check", func(t *testing.T) {
		repo := identityRepo(t)
		closedUnsettled(t, repo)
		breakStore(t, repo)
		if report, _ := postCheck(repo); count(report) != 1 {
			t.Errorf("report = %q", report)
		}
	})
	t.Run("verifier due", func(t *testing.T) {
		repo := identityRepo(t)
		closedUnsettled(t, repo)
		breakStore(t, repo)
		if got := verifierDue(repo); count(got) != 1 {
			t.Errorf("verifierDue = %q", got)
		}
	})
	t.Run("stop", func(t *testing.T) {
		withBushiConfig(t)
		repo := identityRepo(t)
		runSessionStart(t, map[string]any{"session_id": "s1", "cwd": repo, "source": "startup"})
		closedUnsettled(t, repo)
		breakStore(t, repo)
		got := runStop(t, map[string]any{"session_id": "s1", "cwd": repo, "last_assistant_message": "Done."})
		if count(got.SystemMessage) != 1 || got.Decision != "" {
			t.Errorf("stop = %+v", got)
		}
	})
	t.Run("publish guard", func(t *testing.T) {
		repo := identityRepo(t)
		closedUnsettled(t, repo)
		breakStore(t, repo)
		out := preBashOutput(t, repo, "gh pr merge")
		if out.HookSpecificOutput == nil || count(out.HookSpecificOutput.AdditionalContext) != 1 || out.HookSpecificOutput.PermissionDecision != "" {
			t.Errorf("output = %+v", out)
		}
		denied := preBashOutput(t, repo, "gh pr merge && git push --force origin HEAD:main")
		if denied.HookSpecificOutput == nil || denied.HookSpecificOutput.PermissionDecision != "deny" || count(denied.HookSpecificOutput.PermissionDecisionReason) != 1 {
			t.Errorf("denied output = %+v", denied)
		}
	})
}

// preBashOutput runs PreToolUseBash and returns what it wrote.
func preBashOutput(t *testing.T, cwd, command string) hookOutput {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"cwd": cwd, "tool_use_id": "toolu_out", "tool_name": "Bash", "tool_input": map[string]any{"command": command}})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := PreToolUseBash(bytes.NewReader(raw), &out); err != nil {
		t.Fatal(err)
	}
	var o hookOutput
	if out.Len() > 0 {
		if err := json.Unmarshal(out.Bytes(), &o); err != nil {
			t.Fatalf("output %s", out.String())
		}
	}
	return o
}

func TestPostCheckAndTheVerifierDueSettleTheDeclarationsTheirCommitsLeft(t *testing.T) {
	for name, read := range map[string]func(repo string){
		"post check":    func(repo string) { postCheck(repo) },
		"verifier due":  func(repo string) { verifierDue(repo) },
		"publish guard": func(repo string) { preBash(t, repo, "gh pr merge", "toolu_pr", nil) },
	} {
		t.Run(name, func(t *testing.T) {
			withBushiConfig(t)
			repo := identityRepo(t)
			closedUnsettled(t, repo)
			if decls := storeOf(t, repo); len(decls) != 0 {
				t.Fatalf("store = %+v before the reader", decls)
			}
			read(repo)
			decls := storeOf(t, repo)
			if got := itemsAt(t, decls, headOf(t, repo)); !slices.Equal(got, []int{2}) || len(pendingIn(t, repo)) != 0 {
				t.Errorf("store %+v, pending %+v", decls, pendingIn(t, repo))
			}
		})
	}
}

func TestTheReadersLeaveARepositoryWithoutPendingDeclarationsAlone(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	runSessionStart(t, map[string]any{"session_id": "s1", "cwd": repo, "source": "startup"})
	gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "feat: a")
	postCheck(repo)
	verifierDue(repo)
	runStop(t, map[string]any{"session_id": "s1", "cwd": repo, "last_assistant_message": "Done."})
	preBash(t, repo, "gh pr merge", "toolu_pr", nil)
	for _, name := range []string{"risk.json", "risk-pending.json", "risk-bound.json"} {
		if _, err := os.Stat(filepath.Join(repo, ".git", "bushi", name)); err == nil {
			t.Errorf("%s was written for a repository with nothing pending", name)
		}
	}
}

// riskRepo is a feature branch whose user.email is the author of the commits the tests make.
func riskRepo(t *testing.T) string {
	t.Helper()
	repo := repoOnBranch(t, "feat/x")
	gitIn(t, repo, "config", "user.email", "t@e")
	return repo
}

// commitEmpty lands an empty commit whose message is subject and, when given, one more paragraph.
func commitEmpty(t *testing.T, repo, subject string, paragraph ...string) {
	t.Helper()
	args := []string{"commit", "-q", "--allow-empty", "-m", subject}
	for _, p := range paragraph {
		args = append(args, "-m", p)
	}
	gitIn(t, repo, args...)
}

// storeAtHead stores items as the declaration of HEAD, the way a bound echo declaration is.
func storeAtHead(t *testing.T, repo string, items []int) {
	t.Helper()
	d, err := landedDeclaration(repo, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	common, err := commonDir(repo)
	if err != nil {
		t.Fatal(err)
	}
	d.Items = items
	if err := risk.Record(risk.StorePath(common), d); err != nil {
		t.Fatal(err)
	}
}

// riskReader is one reader of a branch's declared risk: it reports whether the guard acts on repo's commits.
type riskReader struct {
	name string
	acts func(t *testing.T, repo string) bool
}

func riskReaders() []riskReader {
	publish := func(command string, from func(t *testing.T, repo string) string) func(t *testing.T, repo string) bool {
		return func(t *testing.T, repo string) bool {
			t.Helper()
			decision, reason := preBash(t, from(t, repo), strings.ReplaceAll(command, "REPO", repo), "toolu_pub", nil)
			if decision != "" && (decision != "deny" || !strings.Contains(reason, "high-risk work-unit commit")) {
				t.Fatalf("%s: %q %q", command, decision, reason)
			}
			return decision == "deny"
		}
	}
	here := func(_ *testing.T, repo string) string { return repo }
	elsewhere := func(t *testing.T, _ string) string { return repoOnBranch(t, "feat/y") }
	return []riskReader{
		{"git push origin HEAD:main", publish("git push origin HEAD:main", here)},
		{"git -C repo2 push origin HEAD:main", publish("git -C REPO push origin HEAD:main", elsewhere)},
		{"gh pr merge", publish("gh pr merge", here)},
		{"gh pr merge 1", func(t *testing.T, repo string) bool {
			saved := prHead
			t.Cleanup(func() { prHead = saved })
			prHead = func(string, string, string) (string, error) { return headOf(t, repo), nil }
			return publish("gh pr merge 1", here)(t, repo)
		}},
		{"stop", func(t *testing.T, repo string) bool {
			withBushiConfig(t)
			runSessionStart(t, map[string]any{"session_id": "s1", "cwd": repo, "source": "startup"})
			got := runStop(t, map[string]any{"session_id": "s1", "cwd": repo, "last_assistant_message": "Done."})
			if got.Decision == "block" && !strings.Contains(got.Reason, "bushi-verifier") {
				t.Fatalf("stop blocked for another reason: %q", got.Reason)
			}
			return got.Decision == "block"
		}},
	}
}

func TestAStoredDeclarationCountsLikeATrailerForEveryGuard(t *testing.T) {
	for _, r := range riskReaders() {
		t.Run(r.name, func(t *testing.T) {
			t.Run("stored item 2", func(t *testing.T) {
				repo := riskRepo(t)
				commitEmpty(t, repo, "feat: a")
				storeAtHead(t, repo, []int{2})
				if !r.acts(t, repo) {
					t.Error("a commit whose only declaration is the stored item 2 was let through")
				}
			})
			t.Run("stored none", func(t *testing.T) {
				repo := riskRepo(t)
				commitEmpty(t, repo, "feat: a")
				storeAtHead(t, repo, nil)
				if r.acts(t, repo) {
					t.Error("a commit declared none was held")
				}
			})
			t.Run("trailer item 2", func(t *testing.T) {
				repo := riskRepo(t)
				commitEmpty(t, repo, "feat: a", "Risk: item 2 (guard)")
				if !r.acts(t, repo) {
					t.Error("a commit whose only declaration is the item 2 trailer was let through")
				}
			})
			t.Run("trailer item 2 and stored none", func(t *testing.T) {
				repo := riskRepo(t)
				commitEmpty(t, repo, "feat: a", "Risk: item 2 (guard)")
				storeAtHead(t, repo, nil)
				if !r.acts(t, repo) {
					t.Error("a stored none removed the item the trailer names")
				}
			})
		})
	}
}

func TestAStoredDeclarationIsFoundByAuthorEmailAndTimeAfterTheShaChanged(t *testing.T) {
	repo := riskRepo(t)
	commitEmpty(t, repo, "feat: a")
	storeAtHead(t, repo, []int{2})
	picked := headOf(t, repo)
	gitIn(t, repo, "commit", "-q", "--allow-empty", "--amend", "-m", "feat: a again")
	if headOf(t, repo) == picked {
		t.Fatal("the amend kept the sha")
	}
	if got := unverifiedProblem(repo, "HEAD"); !strings.Contains(got, "feat: a again (item 2)") {
		t.Errorf("a commit sharing the author email and time lost the stored declaration: %q", got)
	}
}

// corruptStore leaves a risk.json no reader can parse.
func corruptStore(t *testing.T, repo string) string {
	t.Helper()
	common, err := commonDir(repo)
	if err != nil {
		t.Fatal(err)
	}
	path := risk.StorePath(common)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestACorruptStoreDeniesWhatItCouldHide(t *testing.T) {
	t.Run("an item 2 stored before the file broke", func(t *testing.T) {
		repo := riskRepo(t)
		commitEmpty(t, repo, "feat: a")
		storeAtHead(t, repo, []int{2})
		path := corruptStore(t, repo)
		for _, cmd := range []string{"git push origin HEAD:main", "gh pr merge"} {
			out := preBashOutput(t, repo, cmd)
			if out.HookSpecificOutput == nil || out.HookSpecificOutput.PermissionDecision != "deny" || !strings.Contains(out.HookSpecificOutput.PermissionDecisionReason, path) {
				t.Errorf("%s = %+v, want a deny naming %s", cmd, out.HookSpecificOutput, path)
			}
		}
	})
	t.Run("a commit whose trailer names item 2 needs no word about the store", func(t *testing.T) {
		withBushiConfig(t)
		repo := riskRepo(t)
		commitEmpty(t, repo, "feat: a", "Risk: item 2 (guard)")
		corruptStore(t, repo)
		runSessionStart(t, map[string]any{"session_id": "s1", "cwd": repo, "source": "startup"})
		got := runStop(t, map[string]any{"session_id": "s1", "cwd": repo, "last_assistant_message": "Done."})
		if got.Decision != "block" || !strings.Contains(got.Reason, "bushi-verifier") || strings.Contains(got.SystemMessage, riskWarned) {
			t.Errorf("stop = %+v", got)
		}
		if got := verifierDue(repo); strings.Contains(got, riskWarned) || !strings.Contains(got, "names item 2") {
			t.Errorf("verifierDue = %q", got)
		}
	})
}

func TestTheLandedDefaultBranchRefusalReadsTheStoredDeclaration(t *testing.T) {
	for _, c := range []struct {
		items []int
		want  string
	}{{[]int{1}, "item 1"}, {[]int{2}, "item 2"}, {nil, ""}} {
		repo := riskRepo(t)
		gitIn(t, repo, "switch", "-q", "main")
		commitEmpty(t, repo, "feat: a")
		storeAtHead(t, repo, c.items)
		got := landedDefaultBranchRisk(repo, "feat: a")
		if c.want == "" && got != "" || c.want != "" && !strings.Contains(got, c.want) {
			t.Errorf("stored %v: %q", c.items, got)
		}
	}
}

func TestAHookAmendOverAnItem2CommitKeepsBothItemsAcrossAStop(t *testing.T) {
	withBushiConfig(t)
	repo := identityRepo(t)
	gitIn(t, repo, "config", "user.email", "t@e")
	runSessionStart(t, map[string]any{"session_id": "s1", "cwd": repo, "source": "startup"})
	runCommand(t, repo, "toolu_a", `echo "Risk: item 2" && `+markedCommit, func() { commitAt(t, repo, "feat: a", false) })
	amend := `echo "Risk: item 6" && git commit --amend --no-edit`
	if decision, reason := preBash(t, repo, amend, "toolu_amend", nil); decision != "" {
		t.Fatalf("%s %s", decision, reason)
	}
	commitAt(t, repo, "feat: a reworded", true)
	runStop(t, map[string]any{"session_id": "s1", "cwd": repo, "last_assistant_message": "Done."})
	postBash(t, repo, amend, "toolu_amend")
	if got := itemsAt(t, storeOf(t, repo), headOf(t, repo)); !slices.Equal(got, []int{2, 6}) {
		t.Errorf("the amend's items = %v", got)
	}
}

func TestACommitInALinkedWorktreeCreatedWithoutAReflogIsDenied(t *testing.T) {
	repo := identityRepo(t)
	commitAt(t, repo, "chore: init", false)
	gitIn(t, repo, "config", "core.logAllRefUpdates", "false")
	linked := filepath.Join(t.TempDir(), "linked")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/linked", linked)
	stage(t, linked, "b.txt", "x\n")
	decision, reason := preBash(t, linked, `echo "Risk: item 2" && `+markedCommit, "toolu_x", nil)
	if decision != "deny" || !strings.Contains(reason, "core.logAllRefUpdates") {
		t.Errorf("%q %q", decision, reason)
	}
}

func TestACommitIntoADirectoryTheSameCommandCreatesIsDenied(t *testing.T) {
	repo := identityRepo(t)
	fresh := filepath.Join(t.TempDir(), "fresh")
	cmd := "git init " + fresh + ` && cd ` + fresh + ` && echo "Risk: item 2" && git commit --allow-empty -m "feat: a"`
	decision, reason := preBash(t, repo, cmd, "toolu_init", nil)
	if decision != "deny" || !strings.Contains(reason, "not a git repository") {
		t.Errorf("%q %q", decision, reason)
	}
	if p := pendingIn(t, repo); len(p) != 0 {
		t.Errorf("a denied command left %+v", p)
	}
}

func TestAMarkedCommitIntoANewSubdirectoryOfTheRepositoryIsLetThrough(t *testing.T) {
	for _, c := range []struct {
		declared string
		items    []int
	}{{"none", nil}, {"item 2", []int{2}}} {
		t.Run(c.declared, func(t *testing.T) {
			repo := identityRepo(t)
			cmd := `mkdir -p newsub && cd newsub && echo a > f.txt && git add f.txt && echo "Risk: ` + c.declared + `" && git commit -m "feat: a" -m "Risk: ` + c.declared + `"`
			runCommand(t, repo, "toolu_sub", cmd, func() {
				if err := os.Mkdir(filepath.Join(repo, "newsub"), 0o755); err != nil {
					t.Fatal(err)
				}
				commitAt(t, repo, "feat: a", false)
			})
			d, ok := declOf(t, storeOf(t, repo), headOf(t, repo))
			if !ok || !slices.Equal(d.Items, c.items) {
				t.Errorf("stored %+v, found %v", d, ok)
			}
		})
	}
}

func TestATemporaryDirectoryBelongsToNoRepository(t *testing.T) {
	dir := t.TempDir()
	if out, err := exec.Command("git", "-C", dir, "rev-parse", "--show-toplevel").CombinedOutput(); err == nil {
		t.Errorf("%s resolves into the repository %s", dir, out)
	}
}

func TestAMarkedCommitIntoANewRepositoryOrOutsideAnyIsDenied(t *testing.T) {
	outside := t.TempDir()
	for name, build := range map[string]func(repo string) (cwd, cmd string){
		"git init inside the repository": func(repo string) (string, string) {
			return repo, "git init newsub && cd newsub && %s"
		},
		"mkdir and git init": func(repo string) (string, string) {
			return repo, "mkdir newsub && cd newsub && git init && %s"
		},
		"git -C init": func(repo string) (string, string) {
			return repo, "mkdir newsub && git -C newsub init && cd newsub && %s"
		},
		"git clone inside the repository": func(repo string) (string, string) {
			return repo, "git clone " + repo + " newsub && cd newsub && %s"
		},
		"git clone to the url's name": func(repo string) (string, string) {
			return repo, "git clone " + repo + " && cd " + filepath.Base(repo) + " && %s"
		},
		"git worktree add inside the repository": func(repo string) (string, string) {
			return repo, "git worktree add -b nb newsub && cd newsub && %s"
		},
		"outside every repository": func(repo string) (string, string) {
			return repo, "mkdir -p " + outside + "/a/b && cd " + outside + "/a/b && %s"
		},
	} {
		t.Run(name, func(t *testing.T) {
			repo := identityRepo(t)
			cwd, cmd := build(repo)
			cmd = strings.Replace(cmd, "%s", `echo "Risk: item 2" && git commit --allow-empty -m "feat: a"`, 1)
			decision, reason := preBash(t, cwd, cmd, "toolu_new", nil)
			if decision != "deny" || !strings.Contains(reason, "not a git repository") {
				t.Errorf("%q %q", decision, reason)
			}
			if p := pendingIn(t, repo); len(p) != 0 {
				t.Errorf("a denied command left %+v", p)
			}
		})
	}
}

func TestACorruptStoreDeniesATrailerNoneCommitWithAStoredItem(t *testing.T) {
	for _, c := range []struct {
		name, command string
		elsewhere     bool
	}{
		{"git push origin HEAD:main", "git push origin HEAD:main", false},
		{"git -C repo2 push origin HEAD:main", "git -C REPO push origin HEAD:main", true},
		{"gh pr merge", "gh pr merge", false},
		{"gh pr merge 1", "gh pr merge 1", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			repo := riskRepo(t)
			commitEmpty(t, repo, "feat: a", "Risk: none")
			storeAtHead(t, repo, []int{2})
			path := corruptStore(t, repo)
			cwd := repo
			if c.elsewhere {
				cwd = repoOnBranch(t, "feat/y")
			}
			saved := prHead
			t.Cleanup(func() { prHead = saved })
			prHead = func(string, string, string) (string, error) { return headOf(t, repo), nil }
			decision, reason := preBash(t, cwd, strings.ReplaceAll(c.command, "REPO", repo), "toolu_pub", nil)
			if decision != "deny" || !strings.Contains(reason, path) || !strings.Contains(reason, "could not be read") || strings.Contains(reason, riskWarned) {
				t.Errorf("%q %q", decision, reason)
			}
		})
	}
}

func TestStopBlocksOnACorruptStore(t *testing.T) {
	for name, paragraph := range map[string][]string{"trailer none": {"Risk: none"}, "no trailer": nil} {
		t.Run(name, func(t *testing.T) {
			withBushiConfig(t)
			repo := riskRepo(t)
			commitEmpty(t, repo, "feat: a", paragraph...)
			path := corruptStore(t, repo)
			runSessionStart(t, map[string]any{"session_id": "s1", "cwd": repo, "source": "startup"})
			got := runStop(t, map[string]any{"session_id": "s1", "cwd": repo, "last_assistant_message": "Done."})
			if got.Decision != "block" || !strings.Contains(got.Reason, path) || !strings.Contains(got.Reason, "could not be read") {
				t.Errorf("stop = %+v", got)
			}
		})
	}
}

func TestTheVerifierDueAndTheLandedReportNameAnUnreadableStore(t *testing.T) {
	t.Run("verifier due", func(t *testing.T) {
		repo := riskRepo(t)
		commitEmpty(t, repo, "feat: a", "Risk: none")
		path := corruptStore(t, repo)
		got := verifierDue(repo)
		if !strings.Contains(got, path) || !strings.Contains(got, "could not be read") || strings.Contains(got, riskWarned) {
			t.Errorf("verifierDue = %q", got)
		}
	})
	t.Run("landed on the default branch", func(t *testing.T) {
		for name, paragraph := range map[string][]string{"trailer none": {"Risk: none"}, "no trailer": nil} {
			repo := riskRepo(t)
			gitIn(t, repo, "switch", "-q", "main")
			commitEmpty(t, repo, "feat: a", paragraph...)
			path := corruptStore(t, repo)
			message := "feat: a"
			if len(paragraph) > 0 {
				message += "\n\n" + paragraph[0]
			}
			got := landedDefaultBranchRisk(repo, message)
			if !strings.Contains(got, path) || !strings.Contains(got, "could not be read") {
				t.Errorf("%s: %q", name, got)
			}
		}
	})
}

func TestTheLandedRefusalNamesTheStoredDeclaration(t *testing.T) {
	for _, c := range []struct {
		name    string
		message string
		trailer bool
		stored  []int
		want    string
	}{
		{"trailer", "feat: a\n\nRisk: item 2 (guard)", true, nil, "item 2 (declared in the Risk trailer)"},
		{"stored", "feat: a", false, []int{2}, "item 2 (declared by its echo line)"},
		{"both", "feat: a\n\nRisk: item 2 (guard)", true, []int{2}, "item 2 (declared in the Risk trailer and by its echo line)"},
	} {
		t.Run(c.name, func(t *testing.T) {
			repo := riskRepo(t)
			gitIn(t, repo, "switch", "-q", "main")
			if c.trailer {
				commitEmpty(t, repo, "feat: a", "Risk: item 2 (guard)")
			} else {
				commitEmpty(t, repo, "feat: a")
			}
			if c.stored != nil {
				storeAtHead(t, repo, c.stored)
			}
			if got := landedDefaultBranchRisk(repo, c.message); !strings.Contains(got, c.want) {
				t.Errorf("%q does not hold %q", got, c.want)
			}
		})
	}
}

// pendingBreakers leave a worktree's pending declarations unreadable, each returning the file it broke.
func pendingBreakers() map[string]func(t *testing.T, repo string) string {
	pendingOf := func(t *testing.T, repo string) string {
		t.Helper()
		gitDir, err := gitOutput(repo, "rev-parse", "--absolute-git-dir")
		if err != nil {
			t.Fatal(err)
		}
		path := risk.PendingPath(gitDir)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		return path
	}
	write := func(t *testing.T, path, content string) string {
		t.Helper()
		if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	return map[string]func(t *testing.T, repo string) string{
		"corrupt pending file": func(t *testing.T, repo string) string {
			return write(t, pendingOf(t, repo), `{"declarations":[`)
		},
		"pending file is a directory": func(t *testing.T, repo string) string {
			path := pendingOf(t, repo)
			if err := os.MkdirAll(path, 0o755); err != nil {
				t.Fatal(err)
			}
			return path
		},
		"corrupt watermark": func(t *testing.T, repo string) string {
			return write(t, filepath.Join(filepath.Dir(pendingOf(t, repo)), "risk-bound.json"), "{")
		},
	}
}

func TestAnUnreadablePendingFileFailsClosedLikeTheStore(t *testing.T) {
	for name, breakIt := range pendingBreakers() {
		t.Run(name, func(t *testing.T) {
			for _, cmd := range []string{"git push origin HEAD:main", "gh pr merge"} {
				repo := riskRepo(t)
				commitEmpty(t, repo, "feat: a", "Risk: none")
				path := breakIt(t, repo)
				decision, reason := preBash(t, repo, cmd, "toolu_pub", nil)
				if decision != "deny" || !strings.Contains(reason, path) || !strings.Contains(reason, "could not be read") {
					t.Errorf("%s: %q %q", cmd, decision, reason)
				}
			}

			withBushiConfig(t)
			repo := riskRepo(t)
			commitEmpty(t, repo, "feat: a", "Risk: none")
			path := breakIt(t, repo)
			runSessionStart(t, map[string]any{"session_id": "s1", "cwd": repo, "source": "startup"})
			got := runStop(t, map[string]any{"session_id": "s1", "cwd": repo, "last_assistant_message": "Done."})
			if got.Decision != "block" || !strings.Contains(got.Reason, path) || !strings.Contains(got.Reason, "could not be read") {
				t.Errorf("stop = %+v", got)
			}
			if got := verifierDue(repo); !strings.Contains(got, path) || !strings.Contains(got, "could not be read") {
				t.Errorf("verifierDue = %q", got)
			}

			repo = riskRepo(t)
			gitIn(t, repo, "switch", "-q", "main")
			commitEmpty(t, repo, "feat: a", "Risk: none")
			path = breakIt(t, repo)
			if got := landedDefaultBranchRisk(repo, "feat: a\n\nRisk: none"); !strings.Contains(got, path) || !strings.Contains(got, "could not be read") {
				t.Errorf("landed report = %q", got)
			}
		})
	}
}

func TestAnUnreadablePendingFileDeniesEveryPublishForm(t *testing.T) {
	for name, breakIt := range pendingBreakers() {
		t.Run(name, func(t *testing.T) {
			saved := prHead
			t.Cleanup(func() { prHead = saved })
			for _, form := range []struct {
				command   string
				elsewhere bool
				onMain    bool
			}{
				{"git -C REPO push origin feat/x:main", true, false},
				{"gh pr merge --squash", false, false},
				{"gh pr merge feat/x --squash", false, true},
			} {
				repo := riskRepo(t)
				commitEmpty(t, repo, "feat: a", "Risk: none")
				path := breakIt(t, repo)
				prHead = func(string, string, string) (string, error) { return headOf(t, repo), nil }
				cwd := repo
				if form.elsewhere {
					cwd = riskRepo(t)
				}
				if form.onMain {
					gitIn(t, repo, "switch", "-q", "main")
				}
				command := strings.ReplaceAll(form.command, "REPO", repo)
				if decision, reason := preBash(t, cwd, command, "toolu_pub", nil); decision != "deny" || !strings.Contains(reason, path) || !strings.Contains(reason, "could not be read") {
					t.Errorf("%s: %q %q", command, decision, reason)
				}
			}
		})
	}
}

func TestALinkedWorktreesUnreadablePendingFileDeniesItsOwnPushOnly(t *testing.T) {
	repo := riskRepo(t)
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/y", wt)
	commitEmpty(t, wt, "feat: y", "Risk: none")
	gitDir, err := gitOutput(wt, "rev-parse", "--absolute-git-dir")
	if err != nil {
		t.Fatal(err)
	}
	path := risk.PendingPath(gitDir)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	if decision, reason := preBash(t, repo, "git -C "+wt+" push origin HEAD:main", "toolu_p", nil); decision != "deny" || !strings.Contains(reason, path) {
		t.Errorf("the linked worktree's push = %q %q", decision, reason)
	}
	commitEmpty(t, repo, "feat: z", "Risk: none")
	if _, reason := preBash(t, repo, "git push origin HEAD:main", "toolu_p", nil); strings.Contains(reason, path) {
		t.Errorf("the main worktree's push read another worktree's pending file: %q", reason)
	}
}

func TestCheckingThePendingFileCreatesNoLockFile(t *testing.T) {
	for _, content := range []string{"", `{"declarations":[]}`, "{"} {
		repo := riskRepo(t)
		commitEmpty(t, repo, "feat: a", "Risk: none")
		gitDir, err := gitOutput(repo, "rev-parse", "--absolute-git-dir")
		if err != nil {
			t.Fatal(err)
		}
		dir := filepath.Join(gitDir, "bushi")
		if content != "" {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, "risk-pending.json"), []byte(content), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		preBash(t, repo, "git push origin HEAD:main", "toolu_p", nil)
		if locks, _ := filepath.Glob(filepath.Join(dir, "*.lock")); len(locks) != 0 {
			t.Errorf("pending %q: lock files %v", content, locks)
		}
	}
}

func TestAReadablePendingFileLeavesATrailerNonePushAlone(t *testing.T) {
	repo := riskRepo(t)
	commitEmpty(t, repo, "feat: a", "Risk: none")
	gitDir, err := gitOutput(repo, "rev-parse", "--absolute-git-dir")
	if err != nil {
		t.Fatal(err)
	}
	if err := risk.AddPending(risk.PendingPath(gitDir), risk.Pending{ID: "toolu_old", Since: 99, Until: 100, Items: []int{}}); err != nil {
		t.Fatal(err)
	}
	if decision, reason := preBash(t, repo, "git push origin HEAD:main", "toolu_push", nil); decision == "deny" && strings.Contains(reason, "could not be read") {
		t.Errorf("%q %q", decision, reason)
	}
}

func TestACorruptStoreLeavesAPushWithoutOwnCommitsToDeclareAlone(t *testing.T) {
	t.Run("no commit on the branch", func(t *testing.T) {
		repo := riskRepo(t)
		corruptStore(t, repo)
		if decision, reason := preBash(t, repo, "git push origin HEAD:main", "toolu_push", nil); decision == "deny" && strings.Contains(reason, "high-risk work-unit commit") {
			t.Errorf("%q %q", decision, reason)
		}
	})
	t.Run("a teammate's commit", func(t *testing.T) {
		repo := riskRepo(t)
		gitIn(t, repo, "-c", "user.email=other@e", "commit", "-q", "--allow-empty", "--author=Other <other@e>", "-m", "feat: theirs")
		corruptStore(t, repo)
		if decision, reason := preBash(t, repo, "git push origin HEAD:main", "toolu_push", nil); decision == "deny" && strings.Contains(reason, "high-risk work-unit commit") {
			t.Errorf("%q %q", decision, reason)
		}
	})
}
