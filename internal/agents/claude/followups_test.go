package claude

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestParallelIdenticalGitQueriesRunOnceInAHookCall(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	real, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	count := filepath.Join(dir, "count")
	if err := os.WriteFile(filepath.Join(dir, "git"), []byte("#!/bin/sh\necho x >> "+count+"\nexec "+real+" \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	defer memoGit()()
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := gitOutput(repo, "rev-list", "HEAD"); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	data, _ := os.ReadFile(count)
	if n := strings.Count(string(data), "\n"); n != 1 {
		t.Errorf("8 parallel identical queries ran git %d times, want 1", n)
	}
}

func TestAGitTemplateDoesNotMarkDocs(t *testing.T) {
	withBushiConfig(t)
	repo := docsRepo(t)
	template := func(pattern string) string {
		tpl := t.TempDir()
		if err := os.MkdirAll(filepath.Join(tpl, "info"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(tpl, "info", "attributes"), []byte(pattern+" linguist-documentation\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return tpl
	}
	t.Setenv("GIT_TEMPLATE_DIR", template("tpl/**"))
	global := filepath.Join(t.TempDir(), "gitconfig")
	if err := os.WriteFile(global, []byte("[init]\n\ttemplateDir = "+template("glob/**")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("GIT_CONFIG_GLOBAL", global)
	for _, c := range []struct{ branch, path string }{{"env", "tpl/p.md"}, {"global", "glob/p.md"}} {
		before, after := contextRebase(t, repo, c.branch, c.path, nil)
		if ids := patchIDs(repo, []string{before, after}); ids[before] == "" || ids[before] == ids[after] {
			t.Errorf("%s marked only by a git template: patch-ids %q and %q, want two", c.path, ids[before], ids[after])
		}
	}
}

func TestTheLateCommitNoticeIgnoresAVerifierStartedOverAnHourAgo(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	commitFile(t, repo, "internal/auth/a.go", "package x\n", "feat(auth): a")
	recordVerifierStart(repo, "v1")
	file, _ := verifierFile(repo)
	st := loadVerifier(file)
	st.Started[0].At = time.Now().Add(-2 * time.Hour)
	saveVerifier(file, st)
	commitFile(t, repo, "b.go", "package x\n", "fix: b")
	if got := commitHook(t, repo); strings.Contains(got, "landed after") {
		t.Errorf("a verifier started two hours ago still gets the notice: %q", got)
	}
	recordVerifierStart(repo, "v2")
	commitFile(t, repo, "c.go", "package x\n", "fix: c")
	if got := commitHook(t, repo); !strings.Contains(got, "landed after") {
		t.Errorf("a verifier started now gets no notice: %q", got)
	}
}

func TestADetachedHeadAtTheDefaultBranchTipKeepsTheLastPassAsBaseline(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/a")
	commitFile(t, repo, "internal/auth/a.go", "package x\n", "feat(auth): a")
	verifierRan(t, repo, "v1")
	pass, _ := gitOutput(repo, "rev-parse", "HEAD")
	gitIn(t, repo, "switch", "-q", "main")
	gitIn(t, repo, "merge", "-q", "--no-ff", "-m", "Merge feat/a", "feat/a")
	gitIn(t, repo, "switch", "-q", "--detach", "main")
	_, st := verifierStateOf(t, repo)
	if boundary, _, _ := unverified(repo, st, "HEAD"); boundary != pass {
		t.Errorf("detached at main's tip the boundary = %s; want the last pass %s", boundary, pass)
	}
	gitIn(t, repo, "switch", "-q", "-c", "feat/fresh", "main")
	if boundary, _, _ := unverified(repo, st, "HEAD"); boundary != pass {
		t.Errorf("a fresh branch at main's tip: boundary = %s; want the last pass %s", boundary, pass)
	}
}

func TestUnverifiedWorkOnlyTheLocalDefaultBranchHoldsWaitsForTheVerifierToPublish(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/b")
	gitIn(t, repo, "update-ref", "refs/remotes/origin/main", "main")
	commitFile(t, repo, "internal/auth/b.go", "package auth\n", "feat(auth): b\n\nRisk: item 2 (auth)")
	b := shortHead(t, repo)
	if got := runPreToolUseBash(t, repo, "gh pr create --fill", ""); !strings.Contains(got, b) {
		t.Fatalf("before the merge, gh pr create is not denied: %q", got)
	}
	gitIn(t, repo, "switch", "-q", "main")
	gitIn(t, repo, "merge", "-q", "--ff-only", "feat/b")
	for _, cmd := range []string{"git push origin main", "git push", "git push origin HEAD:main", "git push origin feat/b"} {
		if got := runPreToolUseBash(t, repo, cmd, ""); !strings.Contains(got, b) {
			t.Errorf("%s publishes the unverified %s that only local main holds: %q", cmd, b, got)
		}
	}
	gitIn(t, repo, "switch", "-q", "feat/b")
	if got := runPreToolUseBash(t, repo, "gh pr create --fill", ""); !strings.Contains(got, b) {
		t.Errorf("gh pr create after the local merge: %q", got)
	}
	gitIn(t, repo, "switch", "-q", "main")
	gitIn(t, repo, "update-ref", "refs/remotes/upstream/main", "refs/remotes/origin/main")
	gitIn(t, repo, "update-ref", "-d", "refs/remotes/origin/main")
	if got := runPreToolUseBash(t, repo, "git push upstream main", ""); !strings.Contains(got, b) {
		t.Errorf("a remote other than origin lets the unverified %s through: %q", b, got)
	}
	gitIn(t, repo, "update-ref", "-d", "refs/remotes/upstream/main")
	if got := runPreToolUseBash(t, repo, "git push origin main", ""); got != "" {
		t.Errorf("without origin's main the default branch is not checked as before: %q", got)
	}
}
