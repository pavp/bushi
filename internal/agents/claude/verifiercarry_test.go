package claude

import (
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

const authRisk = "\n\nRisk: item 2 (auth)"

// passedOnTwoCommits commits an item 2 change and an item 5 change, records a passing verdict over both and
// returns the short SHA of the item 2 commit.
func passedOnTwoCommits(t *testing.T, repo string) string {
	t.Helper()
	base := shortHead(t, repo)
	commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat(auth): add tokens"+authRisk)
	auth := shortHead(t, repo)
	commitFile(t, repo, "go.mod", "module x\n", "feat: add the module")
	verifierReported(t, repo, "agent_1", "Verified: "+base+".."+shortHead(t, repo)+"\nVerdict: pass")
	return auth
}

func fullRef(t *testing.T, repo, ref string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", repo, "rev-parse", ref).Output()
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}

func TestAPureRebaseKeepsAPassingVerdict(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	passedOnTwoCommits(t, repo)
	rebaseOntoNewMain(t, repo)
	if got := unverifiedProblem(repo, "HEAD"); got != "" {
		t.Errorf("after a pure rebase: problem = %q", got)
	}
	if got := runPreToolUseBash(t, repo, "git push origin HEAD:main", ""); strings.Contains(got, "unverified") {
		t.Errorf("push after a pure rebase: reason = %q", got)
	}
}

func TestARebaseAfterTheLowerSliceIsSquashMergedKeepsTheVerdict(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	base := shortHead(t, repo)
	commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat(auth): add tokens"+authRisk)
	commitFile(t, repo, "internal/auth/b.go", "package auth\n", "feat(auth): add sessions"+authRisk)
	commitFile(t, repo, "internal/auth/c.go", "package auth\n", "feat(auth): add expiry"+authRisk)
	verifierReported(t, repo, "agent_1", "Verified: "+base+".."+shortHead(t, repo)+"\nVerdict: pass")
	gitIn(t, repo, "switch", "-q", "main")
	gitIn(t, repo, "merge", "-q", "--squash", "feat/x~1")
	gitIn(t, repo, "commit", "-q", "-m", "feat(auth): add tokens and sessions (#1)")
	gitIn(t, repo, "switch", "-q", "feat/x")
	gitIn(t, repo, "rebase", "-q", "--onto", "main", "HEAD~1")
	if got := unverifiedProblem(repo, "HEAD"); got != "" {
		t.Errorf("after the squash merge and rebase: problem = %q", got)
	}
}

func TestARewriteThatChangesThePatchStillCounts(t *testing.T) {
	for _, tt := range []struct {
		name string
		body string
	}{
		{"content change", "package auth\n\nvar expiry = 1\n"},
		{"whitespace-only change", "package auth \n"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			withBushiConfig(t)
			repo := repoOnBranch(t, "feat/x")
			base := shortHead(t, repo)
			commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat(auth): add tokens"+authRisk)
			verifierReported(t, repo, "agent_1", "Verified: "+base+".."+shortHead(t, repo)+"\nVerdict: pass")
			if err := os.WriteFile(filepath.Join(repo, "internal/auth/a.go"), []byte(tt.body), 0o644); err != nil {
				t.Fatal(err)
			}
			gitIn(t, repo, "commit", "-q", "-a", "--amend", "--no-edit")
			if got := unverifiedProblem(repo, "HEAD"); !strings.Contains(got, shortHead(t, repo)+" feat(auth): add tokens") {
				t.Errorf("after the amend: problem = %q", got)
			}
		})
	}
}

func TestARebaseResolvingAConflictStillCounts(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	gitIn(t, repo, "switch", "-q", "main")
	commitFile(t, repo, "internal/auth/a.go", "package auth\n\nvar v = 1\n", "feat(auth): add v")
	gitIn(t, repo, "switch", "-q", "feat/x")
	gitIn(t, repo, "rebase", "-q", "main")
	base := shortHead(t, repo)
	commitFile(t, repo, "internal/auth/a.go", "package auth\n\nvar v = 2\n", "feat(auth): raise v"+authRisk)
	verifierReported(t, repo, "agent_1", "Verified: "+base+".."+shortHead(t, repo)+"\nVerdict: pass")
	gitIn(t, repo, "switch", "-q", "main")
	commitFile(t, repo, "internal/auth/a.go", "package auth\n\nvar v = 3\n", "feat(auth): set v")
	gitIn(t, repo, "switch", "-q", "feat/x")
	if err := exec.Command("git", "-C", repo, "rebase", "-q", "main").Run(); err == nil {
		t.Fatal("the rebase applied without a conflict")
	}
	if err := os.WriteFile(filepath.Join(repo, "internal/auth/a.go"), []byte("package auth\n\nvar v = 4\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "add", "internal/auth/a.go")
	cont := exec.Command("git", "-C", repo, "-c", "user.email=t@e", "-c", "user.name=t", "rebase", "--continue")
	cont.Env = append(os.Environ(), "GIT_EDITOR=true")
	if out, err := cont.CombinedOutput(); err != nil {
		t.Fatalf("rebase --continue: %v %s", err, out)
	}
	if got := unverifiedProblem(repo, "HEAD"); !strings.Contains(got, shortHead(t, repo)+" feat(auth): raise v") {
		t.Errorf("after resolving the conflict: problem = %q", got)
	}
}

func TestACommitWhoseVerifiedObjectsAreGoneCounts(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	passedOnTwoCommits(t, repo)
	old := fullRef(t, repo, "HEAD")
	rebaseOntoNewMain(t, repo)
	gitIn(t, repo, "update-ref", "-d", "ORIG_HEAD")
	gitIn(t, repo, "reflog", "expire", "--expire=now", "--expire-unreachable=now", "--all")
	gitIn(t, repo, "gc", "-q", "--prune=now")
	if exec.Command("git", "-C", repo, "cat-file", "-e", old).Run() == nil {
		t.Fatal("the verified head survived the gc")
	}
	if got := unverifiedProblem(repo, "HEAD"); !strings.Contains(got, shortRef(t, repo, "HEAD~1")+" feat(auth): add tokens") {
		t.Errorf("with the verified objects gone: problem = %q", got)
	}
}

func TestAMergeCommitNeverCarries(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	commitFile(t, repo, "docs/p.md", "p\n", "docs: add p")
	gitIn(t, repo, "switch", "-q", "-c", "side")
	commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat(auth): add tokens"+authRisk)
	side := shortHead(t, repo)
	gitIn(t, repo, "switch", "-q", "feat/x")
	commitFile(t, repo, "docs/q.md", "q\n", "docs: add q")
	gitIn(t, repo, "merge", "-q", "--no-ff", "-m", "merge side", "side")
	// The range holds the merge, whose diff is the side commit's change, but not the side commit itself.
	verifierReported(t, repo, "agent_1", "Verified: "+side+".."+shortHead(t, repo)+"\nVerdict: pass")
	rebaseOntoNewMain(t, repo)
	auth := strings.TrimSpace(mustGit(t, repo, "log", "--format=%h", "-1", "--", "internal/auth/a.go"))
	if got := unverifiedProblem(repo, "HEAD"); !strings.Contains(got, auth+" feat(auth): add tokens") {
		t.Errorf("after linearizing the merge: problem = %q", got)
	}
}

func mustGit(t *testing.T, repo string, args ...string) string {
	t.Helper()
	out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).Output()
	if err != nil {
		t.Fatalf("git %v: %v", args, err)
	}
	return string(out)
}

func TestAfterACarryTheVerifierStartsFromTheNewestCarriedCommit(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	passedOnTwoCommits(t, repo)
	rebaseOntoNewMain(t, repo)
	carried := shortHead(t, repo)
	commitFile(t, repo, "internal/auth/b.go", "package auth\n", "feat(auth): add sessions"+authRisk)
	head := shortHead(t, repo)
	if got := verifierNote(commitHook(t, repo)); !strings.Contains(got, "baseline "+carried+", HEAD "+head) {
		t.Errorf("the next verifier's range: note = %q, want baseline %s", got, carried)
	}
	got := unverifiedProblem(repo, "HEAD")
	if !strings.Contains(got, "1 high-risk work-unit commit since") || !strings.Contains(got, head+" feat(auth): add sessions") {
		t.Errorf("after a carry and one new commit: problem = %q", got)
	}
}

func TestAnUnrewrittenBranchCountsFromItsLastPass(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	passedOnTwoCommits(t, repo)
	passed := shortHead(t, repo)
	commitFile(t, repo, "internal/auth/b.go", "package auth\n", "feat(auth): add sessions"+authRisk)
	head := shortHead(t, repo)
	if got := verifierNote(commitHook(t, repo)); !strings.Contains(got, "baseline "+passed+", HEAD "+head) {
		t.Errorf("the next verifier's range: note = %q, want baseline %s", got, passed)
	}
	got := unverifiedProblem(repo, "HEAD")
	if !strings.Contains(got, "1 high-risk work-unit commit since") || !strings.Contains(got, head+" feat(auth): add sessions") {
		t.Errorf("one commit past the pass: problem = %q", got)
	}
}

func TestThePublishDenialSaysAChangedPatchCountsAgain(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat(auth): add tokens"+authRisk)
	got := unverifiedProblem(repo, "HEAD")
	if !strings.Contains(got, "a rewrite that changes a commit's patch") || strings.Contains(got, "rewrites the commits it covered") {
		t.Errorf("denial = %q", got)
	}
}

// noteBaseline returns the baseline the commit hook's verifier note asks the next bushi-verifier to start from.
func noteBaseline(t *testing.T, repo string) string {
	t.Helper()
	note := verifierNote(commitHook(t, repo))
	m := regexp.MustCompile(`baseline (\w+), HEAD`).FindStringSubmatch(note)
	if m == nil {
		t.Fatalf("no baseline in note %q", note)
	}
	return m[1]
}

// A rebase that changes a middle commit's patch must not move the next verifier's baseline above that commit.
func TestBoundaryAfterAConflictedMiddleCommit(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	base := shortHead(t, repo)
	commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat(auth): add a"+authRisk)
	commitFile(t, repo, "internal/auth/b.go", "package auth\n\nvar v = 1\n", "feat(auth): add b"+authRisk)
	commitFile(t, repo, "internal/auth/c.go", "package auth\n", "feat(auth): add c"+authRisk)
	verifierReported(t, repo, "agent_1", "Verified: "+base+".."+shortHead(t, repo)+"\nVerdict: pass")
	gitIn(t, repo, "switch", "-q", "main")
	commitFile(t, repo, "internal/auth/b.go", "package auth\n\nvar v = 3\n", "feat(auth): set v")
	gitIn(t, repo, "switch", "-q", "feat/x")
	if err := exec.Command("git", "-C", repo, "rebase", "-q", "main").Run(); err == nil {
		t.Fatal("no conflict")
	}
	if err := os.WriteFile(filepath.Join(repo, "internal/auth/b.go"), []byte("package auth\n\nvar v = 4\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "add", "internal/auth/b.go")
	cont := exec.Command("git", "-C", repo, "-c", "user.email=t@e", "-c", "user.name=t", "rebase", "--continue")
	cont.Env = append(os.Environ(), "GIT_EDITOR=true")
	if out, err := cont.CombinedOutput(); err != nil {
		t.Fatalf("rebase --continue: %v %s", err, out)
	}
	changed := shortRef(t, repo, "HEAD~1")
	commitFile(t, repo, "internal/auth/d.go", "package auth\n", "feat(auth): add d"+authRisk)
	head := shortHead(t, repo)
	baseline := noteBaseline(t, repo)
	if isAncestor(repo, changed, baseline) {
		t.Errorf("note baseline %s sits at or above the changed commit %s", baseline, changed)
	}
	verifierReported(t, repo, "agent_2", "Verified: "+baseline+".."+head+"\nVerdict: pass")
	if got := unverifiedProblem(repo, "HEAD"); got != "" {
		t.Errorf("after a pass over the note's range: problem = %q", got)
	}
}

// Cherry-picking a commit verified on another branch onto unverified work must not hide that work from the next verifier.
func TestBoundaryAfterACherryPickAboveUnverifiedWork(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	gitIn(t, repo, "switch", "-q", "-c", "other")
	obase := shortHead(t, repo)
	commitFile(t, repo, "internal/auth/o.go", "package auth\n", "feat(auth): add o"+authRisk)
	verified := shortHead(t, repo)
	verifierReported(t, repo, "agent_1", "Verified: "+obase+".."+verified+"\nVerdict: pass")
	gitIn(t, repo, "switch", "-q", "feat/x")
	commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat(auth): add a"+authRisk)
	unv := shortHead(t, repo)
	gitIn(t, repo, "cherry-pick", verified)
	commitFile(t, repo, "internal/auth/d.go", "package auth\n", "feat(auth): add d"+authRisk)
	head := shortHead(t, repo)
	baseline := noteBaseline(t, repo)
	if isAncestor(repo, unv, baseline) {
		t.Errorf("note baseline %s sits at or above the unverified commit %s", baseline, unv)
	}
	verifierReported(t, repo, "agent_2", "Verified: "+baseline+".."+head+"\nVerdict: pass")
	if got := unverifiedProblem(repo, "HEAD"); got != "" {
		t.Errorf("after a pass over the note's range: problem = %q", got)
	}
}

func TestAPassOnAnotherBranchOverADifferentChangeDoesNotCarry(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	gitIn(t, repo, "switch", "-q", "-c", "other")
	obase := shortHead(t, repo)
	commitFile(t, repo, "internal/auth/a.go", "package auth\n\nvar k = 1\n", "feat(auth): add a"+authRisk)
	verifierReported(t, repo, "agent_1", "Verified: "+obase+".."+shortHead(t, repo)+"\nVerdict: pass")
	gitIn(t, repo, "switch", "-q", "feat/x")
	commitFile(t, repo, "internal/auth/a.go", "package auth\n\nvar k = 2\n", "feat(auth): add a"+authRisk)
	if got := unverifiedProblem(repo, "HEAD"); !strings.Contains(got, shortHead(t, repo)+" feat(auth): add a") {
		t.Errorf("problem = %q", got)
	}
}

func TestACarriedCommitKeepsALaterBlocker(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	base := shortHead(t, repo)
	commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat(auth): add a"+authRisk)
	verifierReported(t, repo, "agent_1", "Verified: "+base+".."+shortHead(t, repo)+"\nVerdict: pass")
	verifierReported(t, repo, "agent_2", "Verified: "+base+".."+shortHead(t, repo)+"\nVerdict: blocked")
	rebaseOntoNewMain(t, repo)
	got := unverifiedProblem(repo, "HEAD")
	if !strings.Contains(got, "blocker found at "+shortHead(t, repo)) {
		t.Errorf("problem = %q", got)
	}
	if push := runPreToolUseBash(t, repo, "git push origin HEAD:main", ""); !strings.Contains(push, "blocker found") {
		t.Errorf("push = %q", push)
	}
}

func TestAnEmptyCommitNeverCarries(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	base := shortHead(t, repo)
	gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "feat(auth): empty"+authRisk)
	verifierReported(t, repo, "agent_1", "Verified: "+base+".."+shortHead(t, repo)+"\nVerdict: pass")
	rebaseOntoNewMain(t, repo)
	if strings.TrimSpace(mustGit(t, repo, "log", "-1", "--format=%s")) != "feat(auth): empty" {
		t.Fatal("the rebase dropped the empty commit")
	}
	if got := unverifiedProblem(repo, "HEAD"); !strings.Contains(got, shortHead(t, repo)+" feat(auth): empty") {
		t.Errorf("problem = %q", got)
	}
}

func TestAModeChangeInAnAmendCounts(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	base := shortHead(t, repo)
	commitFile(t, repo, "internal/auth/a.sh", "echo hi\n", "feat(auth): add a"+authRisk)
	verifierReported(t, repo, "agent_1", "Verified: "+base+".."+shortHead(t, repo)+"\nVerdict: pass")
	if err := os.Chmod(filepath.Join(repo, "internal/auth/a.sh"), 0o755); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "commit", "-q", "-a", "--amend", "--no-edit")
	if got := unverifiedProblem(repo, "HEAD"); !strings.Contains(got, shortHead(t, repo)+" feat(auth): add a") {
		t.Errorf("problem = %q", got)
	}
}

func TestTwoRebasesKeepThePass(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	base := shortHead(t, repo)
	commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat(auth): add a"+authRisk)
	verifierReported(t, repo, "agent_1", "Verified: "+base+".."+shortHead(t, repo)+"\nVerdict: pass")
	rebaseOntoNewMain(t, repo)
	gitIn(t, repo, "switch", "-q", "main")
	commitFile(t, repo, "docs/x.md", "x\n", "docs: x")
	gitIn(t, repo, "switch", "-q", "feat/x")
	gitIn(t, repo, "rebase", "-q", "main")
	if got := unverifiedProblem(repo, "HEAD"); got != "" {
		t.Errorf("problem = %q", got)
	}
}
