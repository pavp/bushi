package claude

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// dirtyRepo returns a repository on feat/x whose committed a.go and b.go exist, with a.go edited and not committed.
func dirtyRepo(t *testing.T) string {
	t.Helper()
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	commitFile(t, repo, "a.go", "package a\n", "feat: add a")
	commitFile(t, repo, "b.go", "package a\n", "feat: add b")
	if err := os.WriteFile(filepath.Join(repo, "a.go"), []byte("package a\n\nvar kept = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return repo
}

var discardCommands = []string{
	"git reset --hard",
	"git reset --hard HEAD",
	"git checkout -- a.go",
	"git checkout -- .",
	"git checkout HEAD -- a.go",
	"git checkout a.go",
	"git checkout -f",
	"git checkout --force feat/x",
	"git switch -f feat/x",
	"git switch --discard-changes feat/x",
	"git restore a.go",
	"git restore .",
	"git restore --staged --worktree a.go",
	"git -C . restore a.go",
	"cd . && git restore a.go",
	"git checkout -qf feat/x",
	"git switch -fq feat/x",
	"git reset --har",
	"git checkout --forc feat/x",
	"git switch --discard feat/x",
}

func TestCommandsThatDiscardUncommittedChangesAreDenied(t *testing.T) {
	repo := dirtyRepo(t)
	for _, cmd := range discardCommands {
		got := runPreToolUseBash(t, repo, cmd, "")
		for _, want := range []string{"would discard uncommitted changes in a.go", "git stash push -u", "only when the user asked to discard them", "<only those files, named from the repository root>", "git stash drop"} {
			if !strings.Contains(got, want) {
				t.Errorf("%s: %q lacks %q", cmd, got, want)
			}
		}
	}
	if b, err := os.ReadFile(filepath.Join(repo, "a.go")); err != nil || !strings.Contains(string(b), "kept") {
		t.Errorf("a.go lost its edit: %q, %v", b, err)
	}
}

func TestDiscardCommandsPassWhenNothingUncommittedIsLost(t *testing.T) {
	repo := dirtyRepo(t)
	for _, cmd := range []string{
		"git checkout -- b.go", "git restore b.go", "git restore --staged a.go", "git restore -S a.go",
		"git reset", "git reset --soft HEAD", "git reset --keep HEAD", "git checkout feat/x", "git checkout -b other",
		"git switch -c other", "git stash push -u", "git stash push -- a.go", "git stash drop", "git stash push --keep-index -- a.go", "git status", "git diff",
	} {
		if got := runPreToolUseBash(t, repo, cmd, ""); got != "" {
			t.Errorf("%s: %q", cmd, got)
		}
	}
	if out, err := exec.Command("git", "-C", repo, "checkout", "--", "a.go").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for _, cmd := range discardCommands {
		if got := runPreToolUseBash(t, repo, cmd, ""); got != "" {
			t.Errorf("%s on a clean tree: %q", cmd, got)
		}
	}
}

func TestRestoringBothIndexAndWorktreeLosesAStagedChange(t *testing.T) {
	repo := dirtyRepo(t)
	if out, err := exec.Command("git", "-C", repo, "add", "a.go").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	for _, cmd := range []string{"git restore -SW a.go", "git restore -WS a.go", "git restore --stag --worktree a.go"} {
		if got := runPreToolUseBash(t, repo, cmd, ""); !strings.Contains(got, "would discard uncommitted changes in a.go,") {
			t.Errorf("%s: %q", cmd, got)
		}
	}
	if got := runPreToolUseBash(t, repo, "git restore a.go", ""); got != "" {
		t.Errorf("restoring the worktree from the index keeps the staged change: %q", got)
	}
}

func TestDiscardingAsTheRefusalSaysLosesOnlyWhatTheCommandWould(t *testing.T) {
	for _, tc := range []struct {
		cmd, stash, lacks, left string
	}{
		{"git restore a.go", "git stash push --keep-index -- <", "git stash push -- <", "package a\n\nvar kept = 1\n"},
		{"git checkout -- a.go", "git stash push --keep-index -- <", "git stash push -- <", "package a\n\nvar kept = 1\n"},
		{"git restore -SW a.go", "git stash push -- <", "--keep-index", "package a\n"},
		{"git reset --hard", "git stash push -- <", "--keep-index", "package a\n"},
	} {
		repo := dirtyRepo(t)
		run := func(args ...string) {
			t.Helper()
			if out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput(); err != nil {
				t.Fatalf("git %v: %v: %s", args, err, out)
			}
		}
		run("add", "a.go")
		if err := os.WriteFile(filepath.Join(repo, "a.go"), []byte("package a\n\nvar kept = 1\nvar unwanted = 1\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		got := runPreToolUseBash(t, repo, tc.cmd, "")
		if !strings.Contains(got, tc.stash) || strings.Contains(got, tc.lacks) {
			t.Errorf("%s: %q, want %q and not %q", tc.cmd, got, tc.stash, tc.lacks)
			continue
		}
		run(append(strings.Fields(strings.TrimPrefix(strings.TrimSuffix(tc.stash, " <"), "git ")), "a.go")...)
		run("stash", "drop")
		if b, err := os.ReadFile(filepath.Join(repo, "a.go")); err != nil || string(b) != tc.left {
			t.Errorf("%s: a.go is left as %q, %v, want %q", tc.cmd, b, err, tc.left)
		}
	}
}

func TestResolvingAMergeConflictWithOneSidePasses(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	commitFile(t, repo, "a.go", "package a\n", "feat: add a")
	commitFile(t, repo, "b.go", "package a\n", "feat: add b")
	run := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	run("switch", "-c", "side")
	commitFile(t, repo, "a.go", "package a\n\nvar side = 1\n", "feat: side")
	run("switch", "feat/x")
	commitFile(t, repo, "a.go", "package a\n\nvar mine = 1\n", "feat: mine")
	if out, err := exec.Command("git", "-C", repo, "merge", "side").CombinedOutput(); err == nil {
		t.Fatalf("merge did not conflict: %s", out)
	}
	for _, cmd := range []string{"git checkout --ours a.go", "git checkout --theirs -- a.go", "git restore --ours a.go"} {
		if got := runPreToolUseBash(t, repo, cmd, ""); got != "" {
			t.Errorf("%s: %q", cmd, got)
		}
	}
	if err := os.WriteFile(filepath.Join(repo, "b.go"), []byte("package a\n\nvar kept = 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{"git checkout --ours -- b.go", "git restore --ours .", "git checkout --theirs -- ."} {
		if got := runPreToolUseBash(t, repo, cmd, ""); !strings.Contains(got, "would discard uncommitted changes in b.go,") {
			t.Errorf("%s overwrites b.go, which is not in conflict: %q", cmd, got)
		}
	}
}

func TestPickingASideOutsideAMergeStillCounts(t *testing.T) {
	repo := dirtyRepo(t)
	for _, cmd := range []string{"git checkout --theirs -- .", "git restore --ours a.go", "git checkout -m -- a.go", "git checkout --conflict=merge a.go"} {
		if got := runPreToolUseBash(t, repo, cmd, ""); !strings.Contains(got, "would discard uncommitted changes in a.go") {
			t.Errorf("%s: %q", cmd, got)
		}
	}
	if got := runPreToolUseBash(t, repo, "git checkout -m feat/x", ""); got != "" {
		t.Errorf("a merging branch switch keeps local changes: %q", got)
	}
}

func TestDiscardInAScratchRepositoryPasses(t *testing.T) {
	session := dirtyRepo(t)
	scratch := dirtyRepo(t)
	if got := runPreToolUseBash(t, session, "git -C "+scratch+" reset --hard", ""); got != "" {
		t.Errorf("scratch repository: %q", got)
	}
}
