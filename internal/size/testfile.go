package size

import (
	"path"
	"slices"
	"strings"
)

// camelCaseTests are the extensions whose tests end in Test or Tests, so abTest.ts stays code.
var camelCaseTests = []string{".java", ".kt", ".cs", ".scala"}

// TestParts splits a test file's path into its directory, the stem its sources start with and its
// extension: plangatebash_test.go is plangatebash, a.test.ts and a.spec.ts are a, test_a.py is a, ATest.java is A.
func TestParts(p string) (dir, stem, ext string, ok bool) {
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

// IsTestFile reports whether the file's name has a test form: the commit hook's test-split rule.
func IsTestFile(p string) bool {
	_, _, _, ok := TestParts(p)
	return ok
}

// IsTest reports whether a changed path counts as tests in a measurement: a test file by name, a
// file under a testdata directory, or a .golden file.
func IsTest(p string) bool {
	return IsTestFile(p) || strings.HasSuffix(p, ".golden") || slices.Contains(strings.Split(path.Dir(p), "/"), "testdata")
}
