package claude

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// skipCall is a Go skip marker, built so this file holds none the commit hook would refuse.
var skipCall = "t." + "Skip(\"slow\")"

func writeFile(t *testing.T, repo, name, content string) {
	t.Helper()
	path := filepath.Join(repo, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

const riskNone = `git commit -m "feat: p" -m "Risk: none"`

func TestCommitLeavingItsTestsUnstagedIsDenied(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	stage(t, repo, "plangate.go", "package p\n")
	writeFile(t, repo, "plangatebash_test.go", "package p\n")
	got := runPreToolUseBash(t, repo, riskNone, "")
	for _, want := range []string{"plangate.go", "plangatebash_test.go", "unstaged"} {
		if !strings.Contains(got, want) {
			t.Errorf("an untracked test: reason lacks %q: %q", want, got)
		}
	}
	stage(t, repo, "plangatebash_test.go", "package p\n")
	gitIn(t, repo, "commit", "-q", "-m", "feat: p")
	writeFile(t, repo, "plangate.go", "package p\n\nvar x = 1\n")
	gitIn(t, repo, "add", "plangate.go")
	writeFile(t, repo, "plangatebash_test.go", "package p\n\nvar y = 1\n")
	if got := runPreToolUseBash(t, repo, riskNone, ""); !strings.Contains(got, "plangatebash_test.go") {
		t.Errorf("a modified test: %q", got)
	}
	if got := runPreToolUseBash(t, repo, `git commit -a -m "feat: p" -m "Risk: none"`, ""); got != "" {
		t.Errorf("a commit -a takes the test along: %q", got)
	}
}

func TestSplitStaysSilentForAnUnrelatedDirtyTest(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	stage(t, repo, "plangate.go", "package p\n")
	writeFile(t, repo, "launchguard_test.go", "package p\n")
	if got := runPreToolUseBash(t, repo, riskNone, ""); got != "" {
		t.Errorf("an unrelated test in the same package: %q", got)
	}
	stage(t, repo, "launchguard_test.go", "package p\n")
	writeFile(t, repo, "sub/plangate_test.go", "package p\n")
	if got := runPreToolUseBash(t, repo, riskNone, ""); got != "" {
		t.Errorf("a test of the same stem in another directory: %q", got)
	}
}

func TestSkipAddedUnderRiskNoneIsDenied(t *testing.T) {
	markers := map[string]string{
		"a_test.go":  "func TestA(t *testing.T) { " + skipCall + " }\n",
		"b.test.js":  "it." + "skip('b', () => {})\n",
		"c.spec.ts":  "x" + "it('c', () => {})\n",
		"test_d.py":  "@pytest.mark." + "skip\ndef test_d(): pass\n",
		"ETest.java": "@Ig" + "nore\n",
		"f_test.rs":  "#[ig" + "nore]\n",
	}
	for name, body := range markers {
		t.Run(name, func(t *testing.T) {
			repo := repoOnBranch(t, "feat/demo")
			stage(t, repo, name, body)
			got := runPreToolUseBash(t, repo, riskNone, "")
			for _, want := range []string{name + ":", "skip", "Risk: item 6"} {
				if !strings.Contains(got, want) {
					t.Errorf("reason lacks %q: %q", want, got)
				}
			}
		})
	}
}

func TestSkipUnderARiskItemSixTrailerPasses(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	stage(t, repo, "a_test.go", "func TestA(t *testing.T) { "+skipCall+" }\n")
	if got := runPreToolUseBash(t, repo, `git commit -m "test: a" -m "Risk: item 6 (the fixture needs a network)"`, ""); got != "" {
		t.Errorf("a skip under item 6: %q", got)
	}
	if got := runPreToolUseBash(t, repo, `git commit -m "test: a" -m "Risk: item 5 (dependencies)"`, ""); !strings.Contains(got, "a_test.go:1") {
		t.Errorf("another item does not cover the skip: %q", got)
	}
	stage(t, repo, "a_test.go", "os.Exit(1)\nprocess.exit(1)\n")
	if got := runPreToolUseBash(t, repo, riskNone, ""); got != "" {
		t.Errorf("an exit call is no skip marker: %q", got)
	}
}

func TestDeletedTestWhoseSourceStaysIsDenied(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	stage(t, repo, "plangate.go", "package p\n")
	stage(t, repo, "plangate_test.go", "package p\n")
	gitIn(t, repo, "commit", "-q", "-m", "feat: p")
	gitIn(t, repo, "rm", "-q", "plangate_test.go")
	got := runPreToolUseBash(t, repo, `git commit -m "test: drop p" -m "Risk: none"`, "")
	for _, want := range []string{"deletes plangate_test.go", "plangate.go", "Risk: item 6"} {
		if !strings.Contains(got, want) {
			t.Errorf("reason lacks %q: %q", want, got)
		}
	}
	if got := runPreToolUseBash(t, repo, `git commit -m "test: drop p" -m "Risk: item 6 (covered end to end)"`, ""); got != "" {
		t.Errorf("under item 6: %q", got)
	}
	gitIn(t, repo, "rm", "-q", "plangate.go")
	if got := runPreToolUseBash(t, repo, `git commit -m "feat: drop p" -m "Risk: none"`, ""); got != "" {
		t.Errorf("a deleted test with its source deleted: %q", got)
	}
}

func TestDeletedTestWithItsOwnSourceDeletedPassesBesideAShorterStem(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	for _, name := range []string{"plangate.go", "plangatebash.go", "plangatebash_test.go"} {
		stage(t, repo, name, "package p\n")
	}
	gitIn(t, repo, "commit", "-q", "-m", "feat: p")
	gitIn(t, repo, "rm", "-q", "plangatebash_test.go")
	got := runPreToolUseBash(t, repo, `git commit -m "test: drop pb" -m "Risk: none"`, "")
	if !strings.Contains(got, "deletes plangatebash_test.go while its source plangatebash.go stays") {
		t.Errorf("deleting only the test: %q", got)
	}
	gitIn(t, repo, "rm", "-q", "plangatebash.go")
	if got := runPreToolUseBash(t, repo, `git commit -m "feat: drop pb" -m "Risk: none"`, ""); got != "" {
		t.Errorf("a test deleted with its own source beside a shorter stem: %q", got)
	}
}

func TestOrdinaryCommitsStayAllowed(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	allowed := func(what, cmd string) {
		t.Helper()
		if got := runPreToolUseBash(t, repo, cmd, ""); got != "" {
			t.Fatalf("%s: %q", what, got)
		}
	}
	stage(t, repo, "plangate.go", "package p\n")
	stage(t, repo, "plangate_test.go", "package p\n")
	allowed("code and test staged together", riskNone)
	gitIn(t, repo, "commit", "-q", "-m", "feat: p")
	writeFile(t, repo, "plangate.go", "package p\n\nvar x = 1\n")
	writeFile(t, repo, "plangate_test.go", "package p\n\nvar y = 1\n")
	allowed("commit -a with both modified", `git commit -a -m "feat: p" -m "Risk: none"`)
	allowed("a pathspec naming both", `git commit plangate.go plangate_test.go -m "feat: p" -m "Risk: none"`)
	gitIn(t, repo, "commit", "-q", "-a", "-m", "feat: p")
	writeFile(t, repo, "plangate_test.go", "package p\n\nvar z = 1\n")
	writeFile(t, repo, "notes.txt", "n\n")
	stage(t, repo, "README.md", "r\n")
	allowed("a docs-only commit beside a dirty test and an untracked file", `git commit -m "docs: r" -m "Risk: none"`)
	gitIn(t, repo, "commit", "-q", "-m", "docs: r")
	gitIn(t, repo, "checkout", "--", "plangate_test.go")
	gitIn(t, repo, "mv", "plangate_test.go", "plangate_more_test.go")
	allowed("a moved test", `git commit -m "test: move p" -m "Risk: none"`)
}
