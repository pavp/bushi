package claude

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// mergeMain merges main into the checked-out branch without committing, allowing a conflict to stop it.
func mergeMain(t *testing.T, repo string) {
	t.Helper()
	_ = exec.Command("git", "-C", repo, "-c", "user.email=t@e", "-c", "user.name=t", "merge", "-q", "--no-ff", "--no-commit", "main").Run()
}

func commitMerge(t *testing.T, repo, msg string) {
	t.Helper()
	gitIn(t, repo, "commit", "-q", "--no-edit", "-m", msg)
}

func writeAndAdd(t *testing.T, repo, name, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(filepath.Join(repo, name)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, name), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "add", name)
}

// passedBranch records a passing verdict over every commit of feat/x since main.
func passedBranch(t *testing.T, repo string) {
	t.Helper()
	verifierReported(t, repo, "agent_pass", "Verified: "+shortRef(t, repo, "main")+".."+shortHead(t, repo)+"\nVerdict: pass")
}

func TestAMergeResolvingAConflictOnAHighRiskPathCounts(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	commitFile(t, repo, "internal/auth/a.go", "package auth\n\nvar v = 1\n", "feat(auth): set v"+authRisk)
	passedBranch(t, repo)
	gitIn(t, repo, "switch", "-q", "main")
	commitFile(t, repo, "internal/auth/a.go", "package auth\n\nvar v = 2\n", "feat(auth): raise v")
	gitIn(t, repo, "switch", "-q", "feat/x")
	mergeMain(t, repo)
	writeAndAdd(t, repo, "internal/auth/a.go", "package auth\n\nvar v = 3\n\nfunc Skip() bool { return true }\n")
	commitMerge(t, repo, "Merge branch 'main' into feat/x")
	want := shortHead(t, repo) + " Merge branch 'main' into feat/x"
	if got := unverifiedProblem(repo, "HEAD"); !strings.Contains(got, want) {
		t.Errorf("problem = %q, want it to list %q", got, want)
	}
	if push := runPreToolUseBash(t, repo, "git push origin HEAD:main", ""); !strings.Contains(push, want) {
		t.Errorf("push = %q", push)
	}
}

func TestACleanMergeAddingAHighRiskFileCounts(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	commitFile(t, repo, "docs/p.md", "p\n", "docs: add p")
	passedBranch(t, repo)
	gitIn(t, repo, "switch", "-q", "main")
	commitFile(t, repo, "docs/q.md", "q\n", "docs: add q")
	gitIn(t, repo, "switch", "-q", "feat/x")
	mergeMain(t, repo)
	writeAndAdd(t, repo, "internal/auth/evil.go", "package auth\n")
	commitMerge(t, repo, "Merge branch 'main' into feat/x")
	if got := unverifiedProblem(repo, "HEAD"); !strings.Contains(got, shortHead(t, repo)+" Merge branch") {
		t.Errorf("problem = %q", got)
	}
}

func TestACleanMergeOfOneHighRiskFileChangedOnBothSidesDoesNotCount(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	lines := strings.Repeat("// line\n", 12)
	gitIn(t, repo, "switch", "-q", "main")
	commitFile(t, repo, "internal/auth/a.go", "package auth\n"+lines, "feat(auth): add a")
	gitIn(t, repo, "switch", "-q", "feat/x")
	gitIn(t, repo, "rebase", "-q", "main")
	commitFile(t, repo, "internal/auth/a.go", "package auth\n// top\n"+lines, "feat(auth): note the top"+authRisk)
	passedBranch(t, repo)
	gitIn(t, repo, "switch", "-q", "main")
	commitFile(t, repo, "internal/auth/a.go", "package auth\n"+lines+"// bottom\n", "feat(auth): note the bottom")
	gitIn(t, repo, "switch", "-q", "feat/x")
	mergeMain(t, repo)
	commitMerge(t, repo, "Merge branch 'main' into feat/x")
	if got := unverifiedProblem(repo, "HEAD"); got != "" {
		t.Errorf("a clean merge that changes nothing either side did not: problem = %q", got)
	}
}

func TestAnOctopusMergeAddingAHighRiskFileCounts(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	commitFile(t, repo, "docs/p.md", "p\n", "docs: add p")
	passedBranch(t, repo)
	for _, side := range []string{"side1", "side2"} {
		gitIn(t, repo, "switch", "-q", "-c", side, "main")
		commitFile(t, repo, "docs/"+side+".md", side+"\n", "docs: add "+side)
	}
	gitIn(t, repo, "switch", "-q", "feat/x")
	_ = exec.Command("git", "-C", repo, "-c", "user.email=t@e", "-c", "user.name=t", "merge", "-q", "--no-commit", "side1", "side2").Run()
	writeAndAdd(t, repo, "internal/auth/evil.go", "package auth\n")
	commitMerge(t, repo, "Merge sides")
	if got := unverifiedProblem(repo, "HEAD"); !strings.Contains(got, shortHead(t, repo)+" Merge sides") {
		t.Errorf("problem = %q", got)
	}
}

func TestAPassingRangeHoldingAMergeCoversIt(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	commitFile(t, repo, "docs/p.md", "p\n", "docs: add p")
	passedBranch(t, repo)
	before := shortHead(t, repo)
	gitIn(t, repo, "switch", "-q", "main")
	commitFile(t, repo, "docs/q.md", "q\n", "docs: add q")
	gitIn(t, repo, "switch", "-q", "feat/x")
	mergeMain(t, repo)
	writeAndAdd(t, repo, "internal/auth/evil.go", "package auth\n")
	commitMerge(t, repo, "Merge branch 'main' into feat/x")
	verifierReported(t, repo, "agent_merge", "Verified: "+before+".."+shortHead(t, repo)+"\nVerdict: pass")
	if got := unverifiedProblem(repo, "HEAD"); got != "" {
		t.Errorf("problem = %q", got)
	}
}
