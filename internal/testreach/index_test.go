package testreach

import (
	"maps"
	"os"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

var indexModule = map[string]string{
	"go.mod": "module ex.test/m\n",
	"a/a.go": `// Package a is a fixture.
package a
import other "ex.test/m/lib"
// Sum has prose.
func (s *Set[T]) Sum() int { return second + other.Two }
type Set[T any] struct{}
const (
	first = iota
	second
)
// site has prose.
//go:embed pages/*.txt site
var site string
`,
	"a/pages/one.txt": "one",
	"a/site/a.txt":    "a",
	"lib/lib.go":      "package lib\nconst Two = 2\nfunc init() {}\n",
}

// load indexes a new module holding files.
func load(t *testing.T, files map[string]string) (*Index, error) {
	t.Helper()
	root, source := t.TempDir(), fstest.MapFS{}
	for name, text := range files {
		source[name] = &fstest.MapFile{Data: []byte(text)}
	}
	if err := os.CopyFS(root, source); err != nil {
		t.Fatal(err)
	}
	return Load(root)
}

// changed tells whether replacing old in one file, or adding that file when old is empty, changes the hash of items.
func changed(t *testing.T, files map[string]string, items []string, file, old, new string) bool {
	t.Helper()
	edited := maps.Clone(files)
	edited[file] = strings.Replace(files[file], old, new, 1)
	before, err := load(t, files)
	after, editedErr := load(t, edited)
	if err != nil || editedErr != nil || !strings.Contains(files[file], old) {
		t.Fatalf("cannot replace %q in %s: %v %v", old, file, err, editedErr)
	}
	return before.Hash(items) != after.Hash(items)
}

func TestHashChangesOnlyWithTheItem(t *testing.T) {
	const sum, site = "decl:a:(Set).Sum", "decl:a:site"
	for _, c := range []struct {
		name, item, file, old, new string
		want                       bool
	}{
		{"body", sum, "a/a.go", "return second", "return 1 + second", true},
		{"another declaration", sum, "a/a.go", "any] struct{}", "any] struct{ n T }", false},
		{"sibling in an iota group", "decl:a:second", "a/a.go", "first = iota", "zero = iota\n\tfirst", true},
		{"second init of a package", "decl:lib:init", "lib/more.go", "", "package lib\nfunc init() {}\n", true},
		{"missing declaration added", "decl:a:New", "a/new.go", "", "package a\nvar New int\n", true},
		{"removed declaration", "decl:lib:Two", "lib/lib.go", "const Two = 2", "", true},
		{"declaration under testdata", "decl:testdata:X", "testdata/x.go", "", "package x\nvar X = 1\n", false},
		{"declaration under a dot directory", "decl:.x:X", ".x/x.go", "", "package x\nvar X = 1\n", false},
		{"declaration under node_modules", "decl:node_modules:X", "node_modules/x.go", "", "package x\nvar X = 1\n", false},
		{"import path", sum, "a/a.go", "ex.test/m/lib", "ex.test/m/b", true},
		{"build constraint", sum, "a/a.go", "// Package a", "//go:build linux\n\n// Package a", true},
		{"comments", sum, "a/a.go", "// Sum has prose.\nfunc (s *Set[T]) Sum() int {", "// New.\nfunc (s *Set[T]) Sum() int { // Newer.\n", false},
		{"prose above a directive", site, "a/a.go", "site has prose", "site has other prose", false},
		{"moved declaration", site, "a/a.go", "type Set[T any] struct{}\n", "\n\n\n", false},
		{"new embedded file", site, "a/pages/two.txt", "", "two", true},
		{"file outside the embed pattern", site, "a/pages/two.md", "", "two", false},
		{"embed pattern", site, "a/a.go", "pages/*.txt", "pages/one.txt", true},
		{"file in an embedded directory", site, "a/site/new.txt", "", "new", true},
		{"hidden file in an embedded directory", site, "a/site/.new", "", "new", false},
		{"file content", "file:a/site/a.txt", "a/site/a.txt", "a", "b", true},
		{"missing file added", "file:a/new.txt", "a/new.txt", "", "", true},
		{"new entry in a directory", "file:a/site", "a/site/new.txt", "", "new", true},
		{"content of a directory's entry", "file:a/site", "a/site/a.txt", "a", "b", false},
	} {
		if got := changed(t, indexModule, []string{c.item}, c.file, c.old, c.new); got != c.want {
			t.Errorf("%s: hash of %s changed: %v, want %v", c.name, c.item, got, c.want)
		}
	}
}

func TestLoadFindsMentionsAndRefusesABrokenModule(t *testing.T) {
	x, err := load(t, indexModule)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"decl:a:(Set).Sum", "decl:a:Set", "decl:a:second", "decl:lib:Two"}
	if got := slices.Sorted(slices.Values(append(x.decls[want[0]][0].mentions, x.decls["decl:a:Set"][0].mentions...))); !slices.Equal(slices.Compact(got), want) {
		t.Errorf("mentions %v, want %v", got, want)
	}
	for _, files := range []map[string]string{{"go.mod": ""}, {"go.mod": "module m", "b.go": "package"}} {
		if _, err := load(t, files); err == nil {
			t.Errorf("%v: no error", files)
		}
	}
}
