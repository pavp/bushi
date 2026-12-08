package claude

import (
	"strings"
	"testing"
)

func newBranchSwitchFixture(t *testing.T) *sizeFixture {
	f := newSizeFixture(t, func(base string) string { return "budget: 400\nslices:\n  - 1 first T1 " + base + "\n" })
	f.commit(20, 10)
	if got := f.hook("git commit -m a", ""); got == "" {
		t.Fatal("the commit on the first branch was not reported")
	}
	return f
}

func TestSizeHookReportsTheFirstCommitAfterBranchThenCheckout(t *testing.T) {
	f := newBranchSwitchFixture(t)
	f.git("branch", "feat/x-2-second")
	if got := f.hook("git branch feat/x-2-second", ""); got != "" {
		t.Errorf("creating a branch reported: %q", got)
	}
	f.git("checkout", "-q", "feat/x-2-second")
	if got := f.hook("git checkout feat/x-2-second", ""); got != "" {
		t.Errorf("moving to the new branch reported: %q", got)
	}
	f.commit(5, 0)
	if got := f.hook("git commit -m b", ""); !strings.Contains(got, "35 changed lines") {
		t.Errorf("the first commit on the new branch was not reported: %q", got)
	}
}

func TestSizeHookAmendOnANewBranchStaysSilent(t *testing.T) {
	f := newBranchSwitchFixture(t)
	f.git("switch", "-q", "-c", "feat/x-2-second")
	f.hook("git switch -c feat/x-2-second", "")
	f.commit(5, 0)
	if got := f.hook("git commit -m b", ""); got == "" {
		t.Fatal("the first commit on the new branch was not reported")
	}
	recordPreCheck(f.repo, false)
	f.git("commit", "-q", "--amend", "-m", "feat: b again", "-m", "Risk: none")
	if got := f.hook("git commit --amend", ""); got != "" {
		t.Errorf("an amend reported: %q", got)
	}
}

func TestSizeHookReportsACherryPickAsTheFirstMoveOnANewBranch(t *testing.T) {
	f := newBranchSwitchFixture(t)
	f.git("switch", "-q", "-c", "feat/x-2-second")
	f.hook("git switch -c feat/x-2-second", "")
	f.git("switch", "-q", "-c", "side")
	f.commit(3, 0)
	sha := strings.TrimSpace(f.git("rev-parse", "HEAD"))
	f.git("switch", "-q", "feat/x-2-second")
	if got := f.hook("git switch feat/x-2-second", ""); got != "" {
		t.Errorf("moving back to the slice branch reported: %q", got)
	}
	f.git("cherry-pick", sha)
	if got := f.hook("git cherry-pick "+sha, ""); !strings.Contains(got, "33 changed lines") {
		t.Errorf("a cherry-pick on the new branch was not reported: %q", got)
	}
}

func TestSizeHookReportsACommitBackOnTheOldBranch(t *testing.T) {
	f := newBranchSwitchFixture(t)
	f.git("switch", "-q", "-c", "feat/x-2-second")
	f.hook("git switch -c feat/x-2-second", "")
	f.git("switch", "-q", "feat/x")
	if got := f.hook("git switch feat/x", ""); got != "" {
		t.Errorf("moving back reported: %q", got)
	}
	f.commit(5, 0)
	if got := f.hook("git commit -m b", ""); !strings.Contains(got, "35 changed lines") {
		t.Errorf("the commit back on the old branch was not reported: %q", got)
	}
}

func TestSizeHookReportsTheFirstCommitOnABranchCreatedFromADetachedHead(t *testing.T) {
	f := newBranchSwitchFixture(t)
	f.git("switch", "-q", "--detach")
	if got := f.hook("git switch --detach", ""); got != "" {
		t.Errorf("detaching reported: %q", got)
	}
	f.git("switch", "-q", "-c", "feat/x-2-second")
	f.hook("git switch -c feat/x-2-second", "")
	f.commit(4, 0)
	if got := f.hook("git commit -m b", ""); !strings.Contains(got, "34 changed lines") {
		t.Errorf("the first commit after a detached head was not reported: %q", got)
	}
}
