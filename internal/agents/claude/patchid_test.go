package claude

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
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

// gitlinkCommit commits f.txt and a submodule pointer sm at sub on a new branch from main and returns its SHA.
func gitlinkCommit(t *testing.T, repo, branch, f, sub string) string {
	t.Helper()
	gitIn(t, repo, "switch", "-q", "-c", branch, "main")
	if err := os.WriteFile(filepath.Join(repo, "f.txt"), []byte(f), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "add", "f.txt")
	gitIn(t, repo, "update-index", "--add", "--cacheinfo", "160000,"+sub+",sm")
	gitIn(t, repo, "commit", "-q", "-m", "feat: "+branch)
	sha := fullHead(t, repo)
	gitIn(t, repo, "switch", "-q", "feat/x")
	return sha
}

func dropPatchIDCache(t *testing.T, repo string) {
	t.Helper()
	file, _ := patchIDFile(repo)
	if err := os.Remove(file); err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
}

func TestSubmodulePointerChangesKeepDistinctPatchIDs(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	one := gitlinkCommit(t, repo, "one", "line\n", "1111111111111111111111111111111111111111")
	two := gitlinkCommit(t, repo, "two", "line\n", "2222222222222222222222222222222222222222")
	pointer := gitlinkCommit(t, repo, "pointer", "", "3333333333333333333333333333333333333333")
	for _, setting := range []string{"default", "diff.submodule=diff", "diff.submodule=log", "diff.ignoreSubmodules", "submodule.sm.ignore", ".gitmodules"} {
		switch setting {
		case "diff.submodule=diff", "diff.submodule=log":
			gitIn(t, repo, "config", "diff.submodule", strings.TrimPrefix(setting, "diff.submodule="))
		case "diff.ignoreSubmodules":
			gitIn(t, repo, "config", "diff.ignoreSubmodules", "all")
		case "submodule.sm.ignore":
			gitIn(t, repo, "config", "submodule.sm.ignore", "all")
		case ".gitmodules":
			commitFile(t, repo, ".gitmodules", "[submodule \"sm\"]\n\tpath = sm\n\turl = ./sm\n\tignore = all\n", "chore: ignore the submodule")
		}
		dropPatchIDCache(t, repo)
		ids := patchIDs(repo, []string{one, two, pointer})
		if ids[one] == "" || ids[one] == ids[two] || ids[pointer] == "" {
			t.Errorf("%s: patch-ids %q, %q and pointer-only %q, want distinct ones", setting, ids[one], ids[two], ids[pointer])
		}
	}
}

func TestPatchIDsIgnoreQuotePathBlankContextAndRootConfig(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	commitFile(t, repo, "née.txt", "a\n", "feat: add a non-ASCII path")
	path := fullHead(t, repo)
	commitFile(t, repo, "b.txt", "a\n\nb\n", "feat: add b")
	commitFile(t, repo, "b.txt", "a\n\nc\n", "feat: change b next to a blank line")
	blank := fullHead(t, repo)
	gitIn(t, repo, "switch", "-q", "--orphan", "root")
	commitFile(t, repo, "r.txt", "r\n", "feat: root")
	root := fullHead(t, repo)
	gitIn(t, repo, "switch", "-q", "feat/x")
	shas := []string{path, blank, root}
	want := patchIDs(repo, shas)
	dropPatchIDCache(t, repo)
	for _, kv := range [][2]string{{"core.quotePath", "false"}, {"diff.suppressBlankEmpty", "true"}, {"log.showRoot", "false"}} {
		gitIn(t, repo, "config", kv[0], kv[1])
	}
	got := patchIDs(repo, shas)
	for _, sha := range shas {
		if want[sha] == "" || got[sha] != want[sha] {
			t.Errorf("%s: patch-id %q without the settings, %q with them", sha, want[sha], got[sha])
		}
	}
}

func TestReplaceRefsDoNotLendAPatchID(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	a := sideCommit(t, repo, "a", "internal/auth/a.go", "package auth\n")
	b := sideCommit(t, repo, "b", "internal/auth/a.go", "package auth\n// other\n")
	gitIn(t, repo, "replace", b, a)
	ids := patchIDs(repo, []string{a, b})
	if ids[a] == "" || ids[a] == ids[b] {
		t.Errorf("patch-ids %q and %q under a replace ref, want distinct ones", ids[a], ids[b])
	}
}

func TestGraftsDoNotLendAPatchID(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	commitFile(t, repo, "f.txt", "1\n2\n3\n4\n5\n6\n7\n8\n9\n", "feat: add f")
	gitIn(t, repo, "branch", "-q", "f-mark")
	commitFile(t, repo, "f.txt", "1\nGOOD\n3\n4\n5\n6\n7\n8\n9\n", "feat: good")
	y := fullHead(t, repo)
	gitIn(t, repo, "switch", "-q", "-c", "g", "f-mark")
	commitFile(t, repo, "f.txt", "1\n2\n3\n4\n5\n6\n7\n8\nEVIL\n", "feat: evil")
	g := fullHead(t, repo)
	gitIn(t, repo, "switch", "-q", "-c", "x", "f-mark")
	commitFile(t, repo, "f.txt", "1\nGOOD\n3\n4\n5\n6\n7\n8\nEVIL\n", "feat: good and evil")
	x := fullHead(t, repo)
	gitIn(t, repo, "switch", "-q", "feat/x")
	want := patchIDs(repo, []string{x})[x]
	dropPatchIDCache(t, repo)
	if err := os.WriteFile(filepath.Join(repo, ".git", "info", "grafts"), []byte(x+" "+g+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ids := patchIDs(repo, []string{x, y})
	if ids[x] != want || ids[x] == ids[y] {
		t.Errorf("under a graft: %q (want %q), the one-line commit %q", ids[x], want, ids[y])
	}
}

func TestSubmoduleCommitsWithOneTreeKeepDistinctPatchIDs(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	sm := filepath.Join(repo, "sm")
	gitIn(t, repo, "init", "-q", sm)
	commitFile(t, sm, "f", "x\n", "feat: sub")
	a := fullHead(t, sm)
	gitIn(t, sm, "commit", "-q", "--allow-empty", "-m", "chore: same tree")
	b := fullHead(t, sm)
	one := gitlinkCommit(t, repo, "one", "", a)
	two := gitlinkCommit(t, repo, "two", "", b)
	commitFile(t, repo, ".gitmodules", "[submodule \"sm\"]\n\tpath = sm\n\turl = ./sm\n\tignore = all\n", "chore: ignore the submodule")
	for _, kv := range [][2]string{{"diff.submodule", "log"}, {"diff.ignoreSubmodules", "all"}, {"submodule.sm.ignore", "all"}} {
		gitIn(t, repo, "config", kv[0], kv[1])
	}
	ids := patchIDs(repo, []string{one, two})
	if ids[one] == "" || ids[one] == ids[two] {
		t.Errorf("pointers at two commits with one tree: patch-ids %q and %q, want distinct ones", ids[one], ids[two])
	}
}

const tenLines = "1\n2\n3\n4\n5\n6\n7\n8\n9\n10\n"

// contextRebase commits path on main, changes its line 5 on branch, then changes line 3 on main
// and rebases branch onto it, so the branch's commit keeps its change while its diff context differs; it returns
// the commit before and after the rebase.
func contextRebase(t *testing.T, repo, branch, path string) (string, string) {
	t.Helper()
	gitIn(t, repo, "switch", "-q", "main")
	commitFile(t, repo, path, tenLines, "chore: add "+path)
	gitIn(t, repo, "switch", "-q", "-c", branch)
	commitFile(t, repo, path, strings.Replace(tenLines, "5\n", "five\n", 1), "feat: "+branch)
	before := fullHead(t, repo)
	gitIn(t, repo, "switch", "-q", "main")
	commitFile(t, repo, path, strings.Replace(tenLines, "3\n", "three\n", 1), "chore: edit "+path)
	gitIn(t, repo, "switch", "-q", branch)
	gitIn(t, repo, "rebase", "-q", "main")
	after := fullHead(t, repo)
	if before == after {
		t.Fatalf("%s: the rebase kept the SHA", branch)
	}
	return before, after
}

func TestARebaseThatMovesTheLinesAroundAChangeKeepsThePatchIDWhateverThePath(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	for _, c := range []struct{ branch, path string }{{"code", "internal/x/b.go"}, {"skill", "docs/skills/x/SKILL.md"}, {"guide", "notes/plan.md"}} {
		before, after := contextRebase(t, repo, c.branch, c.path)
		if ids := patchIDs(repo, []string{before, after}); ids[before] == "" || ids[before] != ids[after] {
			t.Errorf("%s: patch-ids %q and %q, want one", c.path, ids[before], ids[after])
		}
	}
}

func TestABlockedVerdictFollowsARebaseThatMovesTheLinesAroundItsChange(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	gitIn(t, repo, "switch", "-q", "main")
	commitFile(t, repo, "docs/guide.md", tenLines, "docs: guide")
	gitIn(t, repo, "switch", "-q", "-c", "feat/b")
	commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat(auth): a\n\nRisk: item 2 (auth)")
	commitFile(t, repo, "docs/guide.md", strings.Replace(tenLines, "5\n", "five\n", 1), "docs: five\n\nRisk: item 2 (auth docs)")
	verifierReported(t, repo, "agent_1", "S1: unmet\n\nVerdict: blocked")
	gitIn(t, repo, "switch", "-q", "main")
	commitFile(t, repo, "docs/guide.md", strings.Replace(tenLines, "3\n", "three\n", 1), "docs: three")
	gitIn(t, repo, "switch", "-q", "feat/b")
	gitIn(t, repo, "rebase", "-q", "main")
	head := shortHead(t, repo)
	if got := unverifiedProblem(repo, "HEAD"); !strings.Contains(got, "blocker found at "+head) {
		t.Errorf("the blocked verdict does not follow the rebased commit %s: %q", head, got)
	}
}
