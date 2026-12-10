package claude

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func fullHead(t *testing.T, repo string) string {
	t.Helper()
	out, err := gitOutput(repo, "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// sideCommit commits name with body on a new branch from main and returns its SHA, leaving feat/x checked out.
func sideCommit(t *testing.T, repo, branch, name, body string) string {
	t.Helper()
	gitIn(t, repo, "switch", "-q", "-c", branch, "main")
	commitFile(t, repo, name, body, "feat: "+branch)
	sha := fullHead(t, repo)
	gitIn(t, repo, "switch", "-q", "feat/x")
	return sha
}

func TestARebasedCommitKeepsItsPatchID(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat(auth): add tokens")
	before := fullHead(t, repo)
	gitIn(t, repo, "switch", "-q", "main")
	commitFile(t, repo, "README.md", "x\n", "docs: add the readme")
	gitIn(t, repo, "switch", "-q", "feat/x")
	gitIn(t, repo, "rebase", "-q", "main")
	after := fullHead(t, repo)
	if before == after {
		t.Fatal("the rebase kept the SHA")
	}
	ids := patchIDs(repo, []string{before, after})
	if ids[before] == "" || ids[before] != ids[after] {
		t.Errorf("patch-ids before and after the rebase: %q, %q", ids[before], ids[after])
	}
}

func TestAWhitespaceOrBinaryChangeChangesThePatchID(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	for _, pair := range [][2][2]string{
		{{"internal/auth/a.go", "package auth\nfunc A() {}\n"}, {"internal/auth/a.go", "package auth\nfunc A()  {}\n"}},
		{{"media/a.bin", "\x00\x01"}, {"media/a.bin", "\x00\x02"}},
	} {
		one := sideCommit(t, repo, "one-"+filepath.Ext(pair[0][0])[1:], pair[0][0], pair[0][1])
		two := sideCommit(t, repo, "two-"+filepath.Ext(pair[1][0])[1:], pair[1][0], pair[1][1])
		ids := patchIDs(repo, []string{one, two})
		if ids[one] == "" || ids[one] == ids[two] {
			t.Errorf("%s: patch-ids %q and %q, want two different ones", pair[0][0], ids[one], ids[two])
		}
	}
}

func TestMergesEmptyAndUnknownCommitsHaveNoPatchID(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "chore: nothing")
	empty := fullHead(t, repo)
	side := sideCommit(t, repo, "side", "internal/auth/a.go", "package auth\n")
	gitIn(t, repo, "merge", "-q", "--no-ff", "-m", "merge side", "side")
	merge := fullHead(t, repo)
	unknown := "0123456789abcdef0123456789abcdef01234567"
	ids := patchIDs(repo, []string{empty, merge, side})
	if _, ok := ids[empty]; ok {
		t.Errorf("the empty commit has patch-id %q", ids[empty])
	}
	if _, ok := ids[merge]; ok {
		t.Errorf("the merge has patch-id %q", ids[merge])
	}
	if ids[side] == "" {
		t.Error("the merged commit has no patch-id")
	}
	if got := patchIDs(repo, []string{unknown}); len(got) != 0 {
		t.Errorf("an unknown commit got %v", got)
	}
}

func TestPatchIDsAreCachedBesideTheVerdicts(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat(auth): add tokens")
	sha := fullHead(t, repo)
	id := patchIDs(repo, []string{sha})[sha]
	file, ok := patchIDFile(repo)
	if !ok {
		t.Fatal("no cache path")
	}
	var cache map[string]string
	data, err := os.ReadFile(file)
	if err != nil || json.Unmarshal(data, &cache) != nil || cache[sha] != id {
		t.Fatalf("cache %s holds %q (%v), want %s: %q", file, data, err, sha, id)
	}
	gone := "0123456789abcdef0123456789abcdef01234567"
	cache[gone] = "cached-id"
	data, _ = json.Marshal(cache)
	if err := os.WriteFile(file, data, 0o644); err != nil {
		t.Fatal(err)
	}
	if got := patchIDs(repo, []string{gone, sha}); got[gone] != "cached-id" || got[sha] != id {
		t.Errorf("patch-ids read through the cache: %v", got)
	}
}
