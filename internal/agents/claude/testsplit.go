package claude

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/risk"
)

// skipMarker matches an added line that turns a test off: Go, JavaScript, Python, Java and Rust forms.
var skipMarker = regexp.MustCompile(`\bt\.Skip|\.skip\(|\bxit\(|@pytest\.mark\.skip|@Ignore\b|#\[ignore\]`)

// camelCaseTests are the extensions whose tests end in Test or Tests, so abTest.ts stays code.
var camelCaseTests = []string{".java", ".kt", ".cs", ".scala"}

// testParts splits a test file's path into its directory, the stem its sources start with and its
// extension: plangatebash_test.go is plangatebash, a.test.ts and a.spec.ts are a, test_a.py is a, ATest.java is A.
func testParts(p string) (dir, stem, ext string, ok bool) {
	dir, base := path.Split(p)
	ext = path.Ext(base)
	name := strings.TrimSuffix(base, ext)
	for _, suffix := range []string{"_test", ".test", ".spec", "Tests", "Test"} {
		if s, found := strings.CutSuffix(name, suffix); found && (suffix[0] != 'T' || slices.Contains(camelCaseTests, ext)) {
			return dir, s, ext, s != ""
		}
	}
	if s, found := strings.CutPrefix(name, "test_"); found {
		return dir, s, ext, s != ""
	}
	return "", "", "", false
}

func isTestFile(p string) bool {
	_, _, _, ok := testParts(p)
	return ok
}

// covers reports whether test is one of code's tests: same directory and extension, and a stem that
// starts with code's, so plangate.go covers plangate_test.go and plangatebash_test.go.
func covers(code, test string) bool {
	dir, stem, ext, ok := testParts(test)
	cdir, cbase := path.Split(code)
	cstem := strings.TrimSuffix(cbase, ext)
	return ok && !isTestFile(code) && cdir == dir && path.Ext(cbase) == ext && cstem != "" && strings.HasPrefix(stem, cstem)
}

// unstagedTestsProblem refuses a commit of code whose tests have changes the commit leaves behind:
// tracked edits outside the index (or outside the pathspec) and untracked files.
func unstagedTestsProblem(root string, c commitCall) string {
	committed := committedFiles(root, c)
	var left []string
	for _, args := range [][]string{{"diff", "--name-only"}, {"ls-files", "--others", "--exclude-standard"}} {
		if out, err := gitOutput(root, args...); err == nil && out != "" {
			left = append(left, strings.Split(out, "\n")...)
		}
	}
	var codes, tests []string
	for _, t := range left {
		if slices.Contains(committed, t) || slices.Contains(tests, t) {
			continue
		}
		for _, code := range committed {
			if covers(code, t) {
				tests = append(tests, t)
				if !slices.Contains(codes, code) {
					codes = append(codes, code)
				}
				break
			}
		}
	}
	if len(tests) == 0 {
		return ""
	}
	return fmt.Sprintf("the commit stages %s but leaves its tests %s unstaged: stage them with the code they test (git add, as its own Bash command), then commit again; a test change that belongs to other work goes in its own commit first", strings.Join(codes, ", "), strings.Join(tests, ", "))
}

// weakenedTestsProblem refuses a commit that adds a skip marker to a test file or deletes a test file
// whose own source (the file with exactly its stem) stays, unless its Risk trailer names item 6; a zero
// call with only a message checks the landed HEAD.
func weakenedTestsProblem(root string, c commitCall, added []addedLine) string {
	if items, _ := risk.Trailer(c.message); slices.Contains(items, content.RiskUntested) {
		return ""
	}
	var found []string
	for _, a := range added {
		if isTestFile(a.path) && skipMarker.MatchString(a.text) {
			found = append(found, "adds a skip marker at "+a.path+":"+strconv.Itoa(a.line))
		}
	}
	// -M: a moved test is not a deleted one, on the landed commit as before it.
	deleted := changedBy(root, c, "-M", "--diff-filter=D")
	for _, t := range deleted {
		dir, stem, ext, ok := testParts(t)
		src := dir + stem + ext
		if !ok || slices.Contains(deleted, src) {
			continue
		}
		if info, err := os.Stat(filepath.Join(root, src)); err == nil && !info.IsDir() {
			found = append(found, fmt.Sprintf("deletes %s while its source %s stays", t, src))
		}
	}
	if len(found) == 0 {
		return ""
	}
	return fmt.Sprintf("the commit %s: a test that no longer runs hides regressions, so restore it; when no test can cover the change, declare it with a trailer line \"Risk: item %d (reason)\"", strings.Join(found, "; "), content.RiskUntested)
}

// testSplitWarning warns when HEAD changes only tests whose code its parent changed alone.
func testSplitWarning(root string) string {
	tests, codes := commitFiles(root, "HEAD"), commitFiles(root, "HEAD^")
	if len(tests) == 0 || slices.ContainsFunc(tests, func(p string) bool { return !isTestFile(p) }) || slices.ContainsFunc(codes, isTestFile) {
		return ""
	}
	var split, by []string
	for _, t := range tests {
		for _, c := range codes {
			if covers(c, t) {
				split = append(split, t)
				if !slices.Contains(by, c) {
					by = append(by, c)
				}
				break
			}
		}
	}
	if len(split) == 0 {
		return ""
	}
	head, _ := gitOutput(root, "rev-parse", "--short", "HEAD")
	parent, _ := gitOutput(root, "rev-parse", "--short", "HEAD^")
	return stamp("commit %s changes only tests (%s) right after %s changed their code alone (%s): a behavior change and its tests belong in one commit, so review sees what the tests pin.", head, strings.Join(split, ", "), parent, strings.Join(by, ", "))
}

// commitFiles lists the paths ref changes; none for a merge.
func commitFiles(root, ref string) []string {
	out, err := gitOutput(root, "diff-tree", "-r", "--root", "--no-commit-id", "--name-only", "--diff-filter=ACDMRT", ref)
	if err != nil || out == "" {
		return nil
	}
	return strings.Split(out, "\n")
}
