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
	"github.com/pavp/bushi/internal/size"
)

// skipMarker matches an added line that turns a test off: Go, JavaScript, Python, Java and Rust forms.
var skipMarker = regexp.MustCompile(`\bt\.Skip|\.skip\(|\bxit\(|@pytest\.mark\.skip|@Ignore\b|#\[ignore\]`)

// skipDeclaration matches a skip marker that declares a test skipped rather than calling a skip at run time,
// so no new enclosing test exempts it.
var skipDeclaration = regexp.MustCompile(`\b(?:it|test|describe)\.skip\(|\bxit\(|@pytest\.mark\.skip|@Ignore\b|#\[ignore\]`)

// goSkip matches the Go skip call, the only marker a new test can exempt.
var goSkip = regexp.MustCompile(`\bt\.Skip`)

// goTestStart matches the gofmt opening line of a Go test function and captures its name; the exact
// signature keeps out helpers, TestMain and names go test does not run.
var goTestStart = regexp.MustCompile(`^func (Test(?:[A-Z0-9_]\w*)?)\(t \*testing\.T\) \{$`)

// goTestName captures the name of any top-level Go func whose name starts with Test.
var goTestName = regexp.MustCompile(`^func\s+(Test\w*)`)

// covers reports whether test is one of code's tests: same directory and extension, and a stem that
// starts with code's, so plangate.go covers plangate_test.go and plangatebash_test.go.
func covers(code, test string) bool {
	dir, stem, ext, ok := size.TestParts(test)
	cdir, cbase := path.Split(code)
	cstem := strings.TrimSuffix(cbase, ext)
	return ok && !size.IsTestFile(code) && cdir == dir && path.Ext(cbase) == ext && cstem != "" && strings.HasPrefix(stem, cstem)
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
// whose own source (the file with exactly its stem) stays, unless its echo declaration or its Risk trailer
// names item 6; a zero call with only a message checks the landed HEAD. A skip called inside a test function
// the commit adds, such as a guard for a missing tool, weakens no existing test.
func weakenedTestsProblem(root string, c commitCall, added []addedLine, stored []int) string {
	if items, _ := risk.Trailer(c.message); slices.Contains(items, content.RiskUntested) || slices.Contains(stored, content.RiskUntested) {
		return ""
	}
	newLines := map[string]map[int]string{}
	for _, a := range added {
		if newLines[a.path] == nil {
			newLines[a.path] = map[int]string{}
		}
		newLines[a.path][a.line] = a.text
	}
	// The post-check reads the landed commit, so the file before it is at its parent.
	before := "HEAD"
	if c.dir == "" {
		before = "HEAD^"
	}
	existing := map[string]map[string]bool{}
	var found []string
	for _, a := range added {
		if !size.IsTestFile(a.path) || !skipMarker.MatchString(a.text) {
			continue
		}
		if _, ok := existing[a.path]; !ok {
			existing[a.path] = testNames(root, before, a.path)
		}
		if !inAddedTest(newLines[a.path], a, existing[a.path]) {
			found = append(found, "adds a skip marker at "+a.path+":"+strconv.Itoa(a.line))
		}
	}
	// -M: a moved test is not a deleted one, on the landed commit as before it.
	deleted := changedBy(root, c, "-M", "--diff-filter=D")
	for _, t := range deleted {
		dir, stem, ext, ok := size.TestParts(t)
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
	return fmt.Sprintf("the commit %s: a test that no longer runs hides regressions, so restore it; when no test can cover the change, declare it with echo \"Risk: item %d (reason)\" in the commit's Bash command; a skip that guards a missing tool in a new test takes item 6 too", strings.Join(found, "; "), content.RiskUntested)
}

// testSplitWarning warns when HEAD changes only tests whose code its parent changed alone.
func testSplitWarning(root string) string {
	tests, codes := commitFiles(root, "HEAD"), commitFiles(root, "HEAD^")
	if len(tests) == 0 || slices.ContainsFunc(tests, func(p string) bool { return !size.IsTestFile(p) }) || slices.ContainsFunc(codes, size.IsTestFile) {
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

// inAddedTest reports whether the skip line a runs inside a Go test function the commit adds whole: a is
// a t.Skip call in a _test.go file and no skip declaration, the nearest column-0 func line above it opens a
// test whose name is none of existing (the tests the file held before), and every line from that func line
// down to its first closing "}" line is added, with a between them. Requiring the closing line keeps out a
// renamed existing test and one split by an inserted func.
func inAddedTest(lines map[int]string, a addedLine, existing map[string]bool) bool {
	if !strings.HasSuffix(a.path, "_test.go") || !goSkip.MatchString(a.text) || skipDeclaration.MatchString(a.text) {
		return false
	}
	n := a.line - 1
	for {
		l, ok := lines[n]
		if !ok {
			return false
		}
		if strings.HasPrefix(l, "func") {
			break
		}
		n--
	}
	m := goTestStart.FindStringSubmatch(lines[n])
	if m == nil || existing[m[1]] {
		return false
	}
	for k := n + 1; ; k++ {
		l, ok := lines[k]
		if !ok {
			return false
		}
		if l == "}" {
			return k > a.line
		}
	}
}

// testNames lists the tests path holds at ref; none when it did not exist there.
func testNames(root, ref, path string) map[string]bool {
	out, err := gitOutput(root, "show", ref+":"+path)
	if err != nil {
		return nil
	}
	names := map[string]bool{}
	for _, l := range strings.Split(out, "\n") {
		if m := goTestName.FindStringSubmatch(l); m != nil {
			names[m[1]] = true
		}
	}
	return names
}
