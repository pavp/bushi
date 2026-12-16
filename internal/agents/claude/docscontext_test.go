package claude

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const tenLines = "1\n2\n3\n4\n5\n6\n7\n8\n9\n10\n"

// contextRebase commits path on main, changes its line 5 on branch (with extra files), then changes line 3 on main
// and rebases branch onto it, so the branch's commit keeps its change while its diff context differs; it returns
// the commit before and after the rebase.
func contextRebase(t *testing.T, repo, branch, path string, extra map[string]string) (string, string) {
	t.Helper()
	gitIn(t, repo, "switch", "-q", "main")
	commitFile(t, repo, path, tenLines, "chore: add "+path)
	gitIn(t, repo, "switch", "-q", "-c", branch)
	for name, body := range extra {
		writeFile(t, repo, name, body)
		gitIn(t, repo, "add", name)
	}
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

func docsRepo(t *testing.T) string {
	t.Helper()
	repo := repoOnBranch(t, "feat/x")
	gitIn(t, repo, "switch", "-q", "main")
	commitFile(t, repo, ".gitattributes", "docs/** linguist-documentation\n", "chore: mark docs")
	return repo
}

func TestARebaseThatChangesOnlyPassiveDocsContextKeepsThePatchID(t *testing.T) {
	withBushiConfig(t)
	repo := docsRepo(t)
	for _, c := range []struct {
		branch, path string
		extra        map[string]string
	}{
		{"docs-only", "docs/guide.md", nil},
		{"mixed", "docs/mixed.md", map[string]string{"internal/x/a.go": "package x\n"}},
	} {
		before, after := contextRebase(t, repo, c.branch, c.path, c.extra)
		if files, _ := gitOutput(repo, "show", "--name-only", "--format=", before); c.extra != nil && !strings.Contains(files, "internal/x/a.go") {
			t.Fatalf("%s: the commit holds no code path: %q", c.branch, files)
		}
		ids := patchIDs(repo, []string{before, after})
		if ids[before] == "" || ids[before] != ids[after] {
			t.Errorf("%s: patch-ids %q and %q, want one", c.branch, ids[before], ids[after])
		}
	}
}

func TestCodeInstructionAndUnmarkedPathsKeepTheirContextInThePatchID(t *testing.T) {
	withBushiConfig(t)
	repo := docsRepo(t)
	for _, c := range []struct{ branch, path string }{
		{"code", "internal/x/b.go"},
		{"go-in-docs", "docs/tool.go"},
		{"skill-in-docs", "docs/skills/x/SKILL.md"},
		{"agent-in-docs", "docs/agents/verifier.md"},
		{"test-in-docs", "docs/tests/case.md"},
		{"unmarked", "notes/plan.md"},
	} {
		before, after := contextRebase(t, repo, c.branch, c.path, nil)
		if ids := patchIDs(repo, []string{before, after}); ids[before] == "" || ids[before] == ids[after] {
			t.Errorf("%s: patch-ids %q and %q, want two", c.path, ids[before], ids[after])
		}
	}
}

func TestADocsContentChangeStillChangesThePatchID(t *testing.T) {
	withBushiConfig(t)
	repo := docsRepo(t)
	one := sideCommit(t, repo, "one", "docs/a.md", "first\n")
	two := sideCommit(t, repo, "two", "docs/a.md", "second\n")
	if ids := patchIDs(repo, []string{one, two}); ids[one] == "" || ids[one] == ids[two] {
		t.Errorf("patch-ids %q and %q, want two", ids[one], ids[two])
	}
}

func TestWithoutAttributesOnTheDefaultBranchDocsContextStaysStrict(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	before, after := contextRebase(t, repo, "docs-plain", "docs/guide.md", nil)
	if ids := patchIDs(repo, []string{before, after}); ids[before] == "" || ids[before] == ids[after] {
		t.Errorf("patch-ids %q and %q, want two", ids[before], ids[after])
	}
}

func TestLocalAttributeFilesDoNotMarkDocs(t *testing.T) {
	withBushiConfig(t)
	repo := docsRepo(t)
	info, _ := gitOutput(repo, "rev-parse", "--path-format=absolute", "--git-path", "info/attributes")
	if err := os.MkdirAll(filepath.Dir(info), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(info, []byte("notes/** linguist-documentation\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	global := filepath.Join(t.TempDir(), "attributes")
	if err := os.WriteFile(global, []byte("more/** linguist-documentation\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "config", "core.attributesFile", global)
	for _, c := range []struct{ branch, path string }{{"info", "notes/p.md"}, {"global", "more/p.md"}} {
		before, after := contextRebase(t, repo, c.branch, c.path, nil)
		if ids := patchIDs(repo, []string{before, after}); ids[before] == "" || ids[before] == ids[after] {
			t.Errorf("%s marked only by a local attribute file: patch-ids %q and %q, want two", c.path, ids[before], ids[after])
		}
	}
}

func TestABlockedVerdictFollowsADocsContextRebaseAndIdsUseTheNewCacheFile(t *testing.T) {
	withBushiConfig(t)
	repo := docsRepo(t)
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
	file, _ := patchIDFile(repo)
	if filepath.Base(file) != "patch-ids-v2.json" {
		t.Errorf("patch-ids cache file = %s", file)
	}
	if _, err := os.Stat(file); err != nil {
		t.Errorf("the patch-ids cache was not written: %v", err)
	}
}
