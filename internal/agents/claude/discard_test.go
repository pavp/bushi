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
}

func TestCommandsThatDiscardUncommittedChangesAreDenied(t *testing.T) {
	repo := dirtyRepo(t)
	for _, cmd := range discardCommands {
		got := runPreToolUseBash(t, repo, cmd, "")
		for _, want := range []string{"would discard uncommitted changes in a.go", "git stash push -u", "prefixed with !"} {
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
		"git switch -c other", "git stash push -u", "git status", "git diff",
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

func TestDiscardInAScratchRepositoryPasses(t *testing.T) {
	session := dirtyRepo(t)
	scratch := dirtyRepo(t)
	if got := runPreToolUseBash(t, session, "git -C "+scratch+" reset --hard", ""); got != "" {
		t.Errorf("scratch repository: %q", got)
	}
}
