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

const riskNone = `echo "Risk: none" && git commit -m "feat: p"`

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
	if got := runPreToolUseBash(t, repo, `echo "Risk: none" && git commit -a -m "feat: p"`, ""); got != "" {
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
		"a_test.go":  "func skipSlow(t *testing.T) { " + skipCall + " }\n",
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
	stage(t, repo, "a_test.go", "func skipSlow(t *testing.T) { "+skipCall+" }\n")
	if got := runPreToolUseBash(t, repo, `echo "Risk: item 6 (the fixture needs a network)" && git commit -m "test: a"`, ""); got != "" {
		t.Errorf("a skip under item 6: %q", got)
	}
	if got := runPreToolUseBash(t, repo, `echo "Risk: item 5 (dependencies)" && git commit -m "test: a"`, ""); !strings.Contains(got, "a_test.go:1") {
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
	got := runPreToolUseBash(t, repo, `echo "Risk: none" && git commit -m "test: drop p"`, "")
	for _, want := range []string{"deletes plangate_test.go", "plangate.go", "Risk: item 6"} {
		if !strings.Contains(got, want) {
			t.Errorf("reason lacks %q: %q", want, got)
		}
	}
	if got := runPreToolUseBash(t, repo, `echo "Risk: item 6 (covered end to end)" && git commit -m "test: drop p"`, ""); got != "" {
		t.Errorf("under item 6: %q", got)
	}
	gitIn(t, repo, "rm", "-q", "plangate.go")
	if got := runPreToolUseBash(t, repo, `echo "Risk: none" && git commit -m "feat: drop p"`, ""); got != "" {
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
	got := runPreToolUseBash(t, repo, `echo "Risk: none" && git commit -m "test: drop pb"`, "")
	if !strings.Contains(got, "deletes plangatebash_test.go while its source plangatebash.go stays") {
		t.Errorf("deleting only the test: %q", got)
	}
	gitIn(t, repo, "rm", "-q", "plangatebash.go")
	if got := runPreToolUseBash(t, repo, `echo "Risk: none" && git commit -m "feat: drop pb"`, ""); got != "" {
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
	allowed("commit -a with both modified", `echo "Risk: none" && git commit -a -m "feat: p"`)
	allowed("a pathspec naming both", `echo "Risk: none" && git commit plangate.go plangate_test.go -m "feat: p"`)
	gitIn(t, repo, "commit", "-q", "-a", "-m", "feat: p")
	writeFile(t, repo, "plangate_test.go", "package p\n\nvar z = 1\n")
	writeFile(t, repo, "notes.txt", "n\n")
	stage(t, repo, "README.md", "r\n")
	allowed("a docs-only commit beside a dirty test and an untracked file", `echo "Risk: none" && git commit -m "docs: r"`)
	gitIn(t, repo, "commit", "-q", "-m", "docs: r")
	gitIn(t, repo, "checkout", "--", "plangate_test.go")
	gitIn(t, repo, "mv", "plangate_test.go", "plangate_more_test.go")
	allowed("a moved test", `echo "Risk: none" && git commit -m "test: move p"`)
}

func TestASkipInsideATestTheCommitAddsPasses(t *testing.T) {
	for name, body := range map[string]string{
		"a_test.go": "package p\n\nfunc TestA(t *testing.T) {\n\tif _, err := exec.LookPath(\"jq\"); err != nil {\n\t\t" + skipCall + "\n\t}\n}\n",
	} {
		t.Run(name, func(t *testing.T) {
			repo := repoOnBranch(t, "feat/demo")
			stage(t, repo, name, body)
			if got := runPreToolUseBash(t, repo, riskNone, ""); got != "" {
				t.Errorf("a skip inside a test the commit adds: %q", got)
			}
		})
	}
	repo := repoOnBranch(t, "feat/demo")
	stage(t, repo, "a_test.go", "package p\n\nfunc TestA(t *testing.T) {\n}\n")
	gitIn(t, repo, "commit", "-q", "-m", "test: a")
	stage(t, repo, "a_test.go", "package p\n\nfunc TestA(t *testing.T) {\n\t"+skipCall+"\n}\n\nfunc TestB(t *testing.T) {\n}\n")
	if got := runPreToolUseBash(t, repo, riskNone, ""); !strings.Contains(got, "a_test.go:4") || !strings.Contains(got, "Risk: item 6") || !strings.Contains(got, "a skip that guards a missing tool in a new test takes item 6 too") {
		t.Errorf("a skip added to an existing test: %q", got)
	}
	repo = repoOnBranch(t, "feat/demo")
	stage(t, repo, "a_test.go", "package p\n\nfunc TestA(t *testing.T) {\n}\n")
	gitIn(t, repo, "commit", "-q", "-m", "test: a")
	stage(t, repo, "a_test.go", "package p\n\nfunc TestA(t *testing.T) {\n}\n\nfunc TestB(t *testing.T) {\n\tif testing.Short() {\n\t\t"+skipCall+"\n\t}\n}\n")
	if got := runPreToolUseBash(t, repo, riskNone, ""); got != "" {
		t.Errorf("a skip inside a test appended to an existing file: %q", got)
	}
}

func TestASkipOutsideATestTheCommitAddsIsDenied(t *testing.T) {
	for _, c := range []struct{ name, file, head, body, at string }{
		{"an existing JavaScript test skipped below a new one", "b.test.js",
			"it('old', () => {\n  expect(1).toBe(1)\n})\n",
			"it('new', () => {\n  expect(2).toBe(2)\n})\nit." + "skip('old', () => {\n  expect(1).toBe(1)\n})\n", "b.test.js:4"},
		{"an existing Python test skipped below a new one", "test_d.py",
			"def test_old():\n    assert True\n",
			"def test_new():\n    assert True\n\n@pytest.mark." + "skip\ndef test_old():\n    assert True\n", "test_d.py:4"},
		{"a skip on an existing test's edited opening line", "a_test.go",
			"package p\n\nfunc TestOld(t *testing.T) {\n}\n",
			"package p\n\nfunc TestOld(t *testing.T) { " + skipCall + "\n}\n", "a_test.go:3"},
		{"a skip in a new helper after a new test", "a_test.go", "",
			"package p\n\nfunc TestNew(t *testing.T) {\n}\n\nfunc skipSlow(t *testing.T) {\n\t" + skipCall + "\n}\n", "a_test.go:7"},
		{"a new it.skip after a new test", "b.test.js", "",
			"it('a', () => {\n})\nit." + "skip('b', () => {})\n", "b.test.js:3"},
		{"a new xit after a new test", "b.test.js", "",
			"it('a', () => {\n})\nx" + "it('b', () => {})\n", "b.test.js:3"},
		{"a skip decorator on a new Python test after a new test", "test_d.py", "",
			"def test_a():\n    pass\n\n@pytest.mark." + "skip\ndef test_d():\n    pass\n", "test_d.py:4"},
		{"a skip in a renamed existing test", "a_test.go",
			"package p\n\nfunc TestOld(t *testing.T) {\n\tcheck(t)\n}\n",
			"package p\n\nfunc TestOldRenamed(t *testing.T) {\n\t" + skipCall + "\n\tcheck(t)\n}\n", "a_test.go:4"},
		{"a skip in a new test that splits an existing one", "a_test.go",
			"package p\n\nfunc TestOld(t *testing.T) {\n\tcheck(t)\n}\n",
			"package p\n\nfunc TestOld(t *testing.T) {\n}\n\nfunc TestNew(t *testing.T) {\n\t" + skipCall + "\n\tcheck(t)\n}\n", "a_test.go:7"},
		{"a skip in a new two-parameter helper named like a test", "a_test.go", "",
			"package p\n\nfunc TestTool(t *testing.T, name string) {\n\t" + skipCall + "\n}\n", "a_test.go:4"},
		{"a skip in a new func whose name is no test's", "a_test.go", "",
			"package p\n\nfunc Testenv(t *testing.T) {\n\t" + skipCall + "\n}\n", "a_test.go:4"},
		{"a skip in a new TestMain", "a_test.go", "",
			"package p\n\nfunc TestMain(m *testing.M) {\n\t" + skipCall + "\n}\n", "a_test.go:4"},
		{"a skip in a new one-line Go test", "one_test.go", "",
			"func TestOne(t *testing.T) { " + skipCall + " }\n", "one_test.go:1"},
		{"a skip inside a new JavaScript test", "b.test.js", "",
			"it('b', function () {\n  if (!hasJq) this." + "skip()\n})\n", "b.test.js:2"},
		{"a skip inside a new Python test", "test_e.py", "",
			"def test_e():\n    if not shutil.which('jq'):\n        pytest." + "skip('no jq')\n", "test_e.py:3"},
		{"a module-level Python skip after a new test", "test_d.py",
			"def test_old():\n    assert True\n",
			"def test_old():\n    assert True\n\n\ndef test_new():\n    assert True\npytest." + "skip('no jq', allow_module_level=True)\n", "test_d.py:7"},
		{"a Python skip below a nested one-line def in an existing test", "test_d.py",
			"def test_old():\n    assert True\n",
			"def test_old():\n    def test_inner(): pass\n    pytest." + "skip('no jq')\n    assert True\n", "test_d.py:3"},
		{"a JavaScript skip below a self-closing it inside an existing test", "b.test.js",
			"it('old', function () {\n  expect(1).toBe(1)\n})\n",
			"it('old', function () {\n  it('inner', () => {})\n  if (!hasJq) this." + "skip()\n  expect(1).toBe(1)\n})\n", "b.test.js:3"},
	} {
		t.Run(c.name, func(t *testing.T) {
			repo := repoOnBranch(t, "feat/demo")
			if c.head != "" {
				stage(t, repo, c.file, c.head)
				gitIn(t, repo, "commit", "-q", "-m", "test: old")
			}
			stage(t, repo, c.file, c.body)
			if got := runPreToolUseBash(t, repo, riskNone, ""); !strings.Contains(got, c.at) || !strings.Contains(got, "Risk: item 6") {
				t.Errorf("want a refusal naming %s: %q", c.at, got)
			}
		})
	}
}
