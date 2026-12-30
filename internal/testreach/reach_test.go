package testreach

import (
	"slices"
	"strings"
	"testing"
)

var reachModule = map[string]string{
	"go.mod": "module ex.test/m\n",
	"a/a.go": `// Package a is a fixture.
package a

import other "ex.test/m/lib"

// Covered has prose.
func Covered(s Shape) int { return limit + other.Table[0] + second + len(page) + Booted() }
func Skipped() int { return 1 }
func Booted() int { return 2 }
const limit = 3
const (
	first = iota
	second
)
type Shape struct{ in inner }
type inner struct{}

// page has prose.
//go:embed pages/*.txt
var page string
`,
	"a/pages/one.txt": "one",
	"lib/lib.go": `package lib

var Table = build()
func build() []int { return step() }
func step() []int { return nil }
var Unused = 1
func init() { seed() }
func seed() {}
var _ = grow()
func grow() int { return 1 }
`,
	"a/a_test.go": `package a_test

func TestOne(t *testing.T) { newFake().check(); a.Covered(a.Shape{}); _ = a.Skipped }
func TestTwo(t *testing.T) {}
func newFake() *fake { return nil }
type fake struct{}
func (f *fake) check() { deep() }
func (f *fake) Write(p []byte) (int, error) { return 0, nil }
func deep() {}
func TestMain(m *testing.M) { setup() }
func setup() {}
func init() { prepare() }
func prepare() {}
`,
	"a/data/in.json": "{}",
	"b/b.go":         "package b\n",
}

// reach returns the index of the fixture and what TestOne reaches when Covered ran, and Booted only at start.
func reach(t *testing.T) (x *Index, items []string) {
	t.Helper()
	x, err := load(t, reachModule)
	if err != nil {
		t.Fatal(err)
	}
	base := "mode: set\nex.test/m/a/a.go:9.19,9.31 1 1\n"
	profile := base + "ex.test/m/a/a.go:7.27,7.95 1 1\nex.test/m/a/a.go:8.20,8.32 1 0\n"
	testlog := "# test log\ngetenv HOME\nopen data/in.json\nopen ../b/b.go\nstat ../.git/HEAD\nstat ../.bushi/x\nopen /etc/hosts\nchdir data\nstat .\n"
	items, err = x.Reach("a", "TestOne", strings.NewReader(profile), strings.NewReader(base), strings.NewReader(testlog))
	if err != nil {
		t.Fatal(err)
	}
	return x, items
}

func TestHashChangesOnlyWithWhatTheTestReaches(t *testing.T) {
	_, items := reach(t)
	for _, c := range []struct {
		name, file, old, new string
		changes              bool
	}{
		{"covered function", "a/a.go", "return limit", "return 1 + limit", true},
		{"function only mentioned", "a/a.go", "return 1 }", "return 9 }", false},
		{"mentioned function that also ran at start", "a/a.go", "return 2", "return 9", true},
		{"test function", "a/a_test.go", "newFake().check();", "newFake().check(); deep();", true},
		{"other test", "a/a_test.go", "TestTwo(t *testing.T) {", "TestTwo(t *testing.T) { deep()", false},
		{"helper behind a method", "a/a_test.go", "func deep() {", "func deep() { setup()", true},
		{"method called through an interface", "a/a_test.go", "return 0, nil", "return 1, nil", true},
		{"constant", "a/a.go", "limit = 3", "limit = 4", true},
		{"type behind a type", "a/a.go", "inner struct{}", "inner struct{ n int }", true},
		{"variable behind an import alias", "lib/lib.go", "Table = build()", "Table = append(build(), 1)", true},
		{"function behind an initialiser", "lib/lib.go", "return nil", "return []int{1}", true},
		{"unused variable", "lib/lib.go", "Unused = 1", "Unused = 2", false},
		{"init of another package", "lib/lib.go", "{ seed() }", "{ seed(); seed() }", true},
		{"function behind init", "lib/lib.go", "func seed() {", "func seed() { step()", true},
		{"new init", "b/b.go", "package b\n", "package b\nfunc init() {}\n", true},
		{"function behind TestMain", "a/a_test.go", "func setup() {", "func setup() { deep()", true},
		{"function behind a test init", "a/a_test.go", "func prepare() {", "func prepare() { deep()", true},
		{"embedded file", "a/pages/one.txt", "one", "two", true},
		{"opened file", "a/data/in.json", "{}", "[]", true},
		{"new entry in a directory", "a/data/new.json", "", "{}", true},
		{"method added to a type", "a/more.go", "", "package a\nfunc (Shape) String() string { return \"\" }\n", true},
		{"method added to a test type", "a/more_test.go", "", "package a_test\nfunc (*fake) String() string { return \"\" }\n", true},
		{"method added to another type", "lib/more.go", "", "package lib\ntype Other struct{}\nfunc (Other) String() string { return \"\" }\n", false},
		{"new variable without a name that runs code", "c/c.go", "", "package c\nvar _ = grow()\nfunc grow() int { return 1 }\n", true},
		{"new variable that only asserts a type", "c/c.go", "", "package c\ntype t struct{}\nvar _ any = (*t)(nil)\n", false},
		{"function behind a variable without a name", "lib/lib.go", "func grow() int { return 1", "func grow() int { return 2", true},
		{"new import for its effects", "c/c.go", "", "package c\nimport _ \"embed\"\n", true},
	} {
		if got := changed(t, reachModule, items, c.file, c.old, c.new); got != c.changes {
			t.Errorf("%s: hash changed: %v, want %v; items %v", c.name, got, c.changes, items)
		}
	}
}

func TestReachNamesItems(t *testing.T) {
	_, items := reach(t)
	for id, want := range map[string]bool{
		"decl:a:Covered": true, "decl:a:(fake).check": true, "decl:lib:Table": true, "decl:a:Skipped": false,
		"file:a/pages/one.txt": true, "file:a/data/in.json": true, "file:a/data": true, "file:b/b.go": true, "file:.git/HEAD": false, "file:.bushi/x": false,
	} {
		if slices.Contains(items, id) != want {
			t.Errorf("%s reached: %v, want %v", id, !want, want)
		}
	}
	if !slices.IsSorted(items) || len(slices.Compact(slices.Clone(items))) != len(items) || strings.Contains(strings.Join(items, " "), "hosts") {
		t.Errorf("items are not sorted, unique and inside the module: %v", items)
	}
}

func TestReachRefusesWhatItCannotPlace(t *testing.T) {
	x, _ := reach(t)
	for test, profile := range map[string]string{"TestGone": "", "TestOne": "ex.test/m/a/gone.go:1.1,2.2 1 1\n"} {
		if _, err := x.Reach("a", test, strings.NewReader(profile), strings.NewReader(""), strings.NewReader("")); err == nil {
			t.Errorf("%s with profile %q: no error", test, profile)
		}
	}
}
