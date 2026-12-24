package claude

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/pavp/bushi/internal/risk"
)

// goneSHA names a commit whose object no repository holds.
const goneSHA = "0123456789abcdef0123456789abcdef01234567"

// seed stores d as a settle would have bound it earlier.
func seed(t *testing.T, repo string, d risk.Declaration) {
	t.Helper()
	common, err := commonDir(repo)
	if err != nil {
		t.Fatal(err)
	}
	if err := risk.Record(risk.StorePath(common), d); err != nil {
		t.Fatal(err)
	}
}

// seedHead stores a declaration of item 2 for repo's HEAD under its own author key.
func seedHead(t *testing.T, repo string) string {
	t.Helper()
	d, err := landedDeclaration(repo, "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	d.SHA, d.Items = headOf(t, repo), []int{2}
	seed(t, repo, d)
	return d.SHA
}

// bindOne lands a declared commit in repo, so the settle that binds it prunes the store.
func bindOne(t *testing.T, repo string) string {
	t.Helper()
	p := pend(t, repo)
	gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "feat: trigger")
	ended(t, repo, p)
	if err := settleRisk(repo); err != nil {
		t.Fatalf("settle: %v", err)
	}
	return headOf(t, repo)
}

func stored(t *testing.T, repo, sha string) bool {
	t.Helper()
	_, ok := declOf(t, storeOf(t, repo), sha)
	return ok
}

// featureRepo is a repository on feat/x with one commit of its own, declared, and returns that commit.
func featureRepo(t *testing.T) (repo, own string) {
	repo = identityRepo(t)
	// A fixed author time keeps its key apart from the commit bindOne makes now.
	commitAt(t, repo, "feat: own", false)
	return repo, seedHead(t, repo)
}

func TestSettlePrunesTheDeclarationsOfCommitsOnOriginsDefaultBranch(t *testing.T) {
	repo, own := featureRepo(t)
	gitIn(t, repo, "update-ref", "refs/remotes/origin/main", own)
	trigger := bindOne(t, repo)
	if stored(t, repo, own) {
		t.Errorf("the declaration of %s, on origin/main, was kept", own)
	}
	if !stored(t, repo, trigger) {
		t.Errorf("the declaration just bound for %s was dropped", trigger)
	}
}

func TestSettleKeepsCommitsOnlyTheLocalDefaultBranchHoldsWhileOriginsExists(t *testing.T) {
	repo, own := featureRepo(t)
	gitIn(t, repo, "update-ref", "refs/remotes/origin/main", "main")
	gitIn(t, repo, "branch", "-f", "main", own)
	bindOne(t, repo)
	if !stored(t, repo, own) {
		t.Errorf("the declaration of %s, on main but not on origin/main, was dropped", own)
	}
}

func TestSettlePrunesByTheLocalDefaultBranchWithoutOrigin(t *testing.T) {
	repo, own := featureRepo(t)
	gitIn(t, repo, "branch", "-f", "main", own)
	bindOne(t, repo)
	if stored(t, repo, own) {
		t.Errorf("the declaration of %s, on main with no origin/main, was kept", own)
	}
}

func TestSettleKeepsTheDeclarationOfAHeadOnTheDefaultBranch(t *testing.T) {
	repo := repoOnMain(t)
	commitAt(t, repo, "feat: before", false)
	before := seedHead(t, repo)
	head := bindOne(t, repo)
	if !stored(t, repo, head) {
		t.Errorf("the declaration of HEAD %s on main was dropped", head)
	}
	if stored(t, repo, before) {
		t.Errorf("the declaration of %s, on main and no worktree's HEAD, was kept", before)
	}
}

func TestSettleKeepsTheDeclarationOfALinkedDetachedWorktreesHead(t *testing.T) {
	repo, own := featureRepo(t)
	gitIn(t, repo, "update-ref", "refs/remotes/origin/main", own)
	gitIn(t, repo, "worktree", "add", "-q", "--detach", filepath.Join(t.TempDir(), "wt"), own)
	bindOne(t, repo)
	if !stored(t, repo, own) {
		t.Errorf("the declaration of %s, a linked worktree's detached HEAD, was dropped", own)
	}
}

func TestSettleKeepsAGoneCommitsDeclarationWhileALiveCopySharesItsKey(t *testing.T) {
	repo := identityRepo(t)
	commitAt(t, repo, "feat: copy", false)
	seed(t, repo, risk.Declaration{Email: "T@E", Time: 1700000000, SHA: goneSHA, Items: []int{1}})
	orphan := "fedcba9876543210fedcba9876543210fedcba98"
	seed(t, repo, risk.Declaration{Email: "t@e", Time: 1600000000, SHA: orphan, Items: []int{1}})
	bindOne(t, repo)
	if !stored(t, repo, goneSHA) {
		t.Errorf("the declaration of a rewritten commit whose copy is alive was dropped")
	}
	if stored(t, repo, orphan) {
		t.Errorf("the declaration of a gone commit with no live copy was kept")
	}
}

func TestSettleKeepsALandedCommitsDeclarationWhileACherryPickedCopyIsLive(t *testing.T) {
	repo := identityRepo(t)
	commitAt(t, repo, "feat: fix", false)
	fix := seedHead(t, repo)
	gitIn(t, repo, "update-ref", "refs/remotes/origin/main", fix)
	gitIn(t, repo, "switch", "-q", "-c", "release", "main")
	gitIn(t, repo, "cherry-pick", "--allow-empty", fix)
	bindOne(t, repo)
	if !stored(t, repo, fix) {
		t.Errorf("the declaration of %s was dropped while its cherry-picked copy lives on release", fix)
	}
}

func TestSettleDropsNothingWithoutADefaultBranch(t *testing.T) {
	repo, _ := featureRepo(t)
	gitIn(t, repo, "branch", "-q", "-m", "main", "develop")
	seed(t, repo, risk.Declaration{Email: "x@y", Time: 1, SHA: goneSHA, Items: []int{1}})
	bindOne(t, repo)
	if !stored(t, repo, goneSHA) {
		t.Errorf("a declaration was dropped in a repository with no default branch")
	}
}

func TestSettleDropsNothingWhenGitFails(t *testing.T) {
	repo, own := featureRepo(t)
	gitIn(t, repo, "update-ref", "refs/remotes/origin/main", own)
	// A ref naming a missing object makes git log --all fail.
	if err := os.WriteFile(filepath.Join(repo, ".git", "refs", "heads", "broken"), []byte(goneSHA+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	trigger := bindOne(t, repo)
	if !stored(t, repo, own) {
		t.Errorf("the declaration of %s was dropped although git could not list the live commits", own)
	}
	if !stored(t, repo, trigger) {
		t.Errorf("the settle did not bind %s", trigger)
	}
}

func TestASettleThatBindsNothingDoesNotPrune(t *testing.T) {
	repo, own := featureRepo(t)
	gitIn(t, repo, "update-ref", "refs/remotes/origin/main", own)
	if err := settleRisk(repo); err != nil {
		t.Fatal(err)
	}
	if !stored(t, repo, own) {
		t.Errorf("a settle that bound nothing dropped %s", own)
	}
	if got := storeOf(t, repo); !slices.ContainsFunc(got, func(d risk.Declaration) bool { return d.SHA == own }) {
		t.Errorf("store = %+v", got)
	}
}
