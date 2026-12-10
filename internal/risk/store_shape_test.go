package risk

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func scratchStorePath(t *testing.T) string {
	t.Helper()
	p := StorePath(filepath.Join(t.TempDir(), ".git"))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	return p
}

// S3 (store): a store of any other shape is refused by Load and left byte-identical by Record and Amend.
func TestStoresOfAnotherShapeAreRefusedAndKept(t *testing.T) {
	for _, c := range []string{
		"", "   \n", "[]", "\"x\"", "1", "{\"declarations\":null}", "{\"declarations\":{}}",
		"{\"declarations\":[1]}", "{\"declarations\":[{\"time\":\"x\"}]}",
		"{\"declarations\":[{\"email\":\"a\",\"bogus\":1}]}", "{\"declarations\":[],\"extra\":1}",
		"{\"declarations\":[]}{\"declarations\":[]}", "{\"declarations\":[]} junk",
		"{\"declarations\":[]}}", "{\"declarations\":[]}]",
		"{\"declarations\":[]} ,", "{\"declarations\":[]}[", "{\"declarations\":[]} null",
		"{\"declarations\":[]} 1", "{\"declarations\":[]}\n}\n", "{\"declarations\":[]}\"x\"",
	} {
		path := scratchStorePath(t)
		if err := os.WriteFile(path, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := Load(path); err == nil {
			t.Errorf("%q: Load returned no error", c)
		}
		rerr := Record(path, Declaration{Email: "me@example.com", Time: 1, SHA: "a", Items: []int{2}})
		aerr := Amend(path, "a", Declaration{Email: "me@example.com", Time: 1, SHA: "b", Items: []int{2}})
		if rerr == nil || aerr == nil {
			t.Errorf("%q: Record err %v, Amend err %v", c, rerr, aerr)
		}
		if b, _ := os.ReadFile(path); string(b) != c {
			t.Errorf("%q: store rewritten to %q", c, b)
		}
	}
}

// S3 (store): an empty store, bare or wrapped in whitespace, loads and takes a new declaration.
func TestEmptyStoresLoadAndRecord(t *testing.T) {
	for _, c := range []string{
		"{\"declarations\":[]}", "{\"declarations\":[]}\n", "  {\"declarations\":[]}  \n\t\r\n",
	} {
		path := scratchStorePath(t)
		if err := os.WriteFile(path, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
		if decls, err := Load(path); err != nil || len(decls) != 0 {
			t.Errorf("%q: Load = %v, %v", c, decls, err)
		}
		if err := Record(path, Declaration{Email: "me@example.com", Time: 1, SHA: "a", Items: []int{2}}); err != nil {
			t.Errorf("%q: Record err %v", c, err)
		}
		decls, err := Load(path)
		if err != nil || len(decls) != 1 || decls[0].SHA != "a" || !slices.Equal(decls[0].Items, []int{2}) {
			t.Errorf("%q: reload = %v, %v", c, decls, err)
		}
	}
}

// S2 (store): the store lives in <common dir>/bushi/risk.json, created with its directory, and locks risk.json.lock beside it.
func TestRecordCreatesTheStoreUnderTheCommonDir(t *testing.T) {
	common := filepath.Join(t.TempDir(), "repo", ".git")
	if err := os.MkdirAll(common, 0o755); err != nil {
		t.Fatal(err)
	}
	path := StorePath(common)
	if err := Record(path, Declaration{Email: "me@example.com", Time: 7, SHA: "s1", Items: []int{2}}); err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"risk.json", "risk.json.lock"} {
		if _, err := os.Stat(filepath.Join(common, "bushi", f)); err != nil {
			t.Errorf("%s: %v", f, err)
		}
	}
	decls, err := Load(path)
	if err != nil || len(decls) != 1 || decls[0].SHA != "s1" {
		t.Fatalf("Load = %v, %v", decls, err)
	}
}

// S3: an amend chain keeps only its last commit; a same-key commit outside it keeps its items; Lookup unions.
func TestAmendChainReplacesOnlyItsOwnCommit(t *testing.T) {
	path := scratchStorePath(t)
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(Record(path, Declaration{Email: "me@example.com", Time: 5, SHA: "a1", Items: []int{1}}))
	must(Record(path, Declaration{Email: "Me@Example.com", Time: 5, SHA: "x9", Items: []int{6}}))
	must(Amend(path, "a1", Declaration{Email: "me@example.com", Time: 5, SHA: "b2", Items: []int{2}}))
	must(Amend(path, "b2", Declaration{Email: "me@example.com", Time: 5, SHA: "c3", Items: nil}))
	decls, err := Load(path)
	must(err)
	var shas []string
	for _, d := range decls {
		shas = append(shas, d.SHA)
	}
	slices.Sort(shas)
	if !slices.Equal(shas, []string{"c3", "x9"}) {
		t.Errorf("shas = %v", shas)
	}
	if items, ok := Lookup(decls, "me@example.com", 5); !ok || !slices.Equal(items, []int{6}) {
		t.Errorf("Lookup = %v %v", items, ok)
	}
	// An amend of a commit the store never held adds the new one and removes nothing.
	must(Amend(path, "zz", Declaration{Email: "me@example.com", Time: 5, SHA: "d4", Items: []int{3}}))
	decls, _ = Load(path)
	if items, _ := Lookup(decls, "me@example.com", 5); !slices.Equal(items, []int{3, 6}) || len(decls) != 3 {
		t.Errorf("after unknown amend: %v %v", items, decls)
	}
	// Distinct email or time is never unioned in.
	if _, ok := Lookup(decls, "me@example.com", 6); ok {
		t.Error("time 6 found")
	}
}

// S3 (store): an unreadable store is refused and left as it is.
func TestUnreadableStoreIsRefused(t *testing.T) {
	path := scratchStorePath(t)
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := Record(path, Declaration{Email: "e", Time: 1, SHA: "a"}); err == nil {
		t.Error("Record over an unreadable store returned no error")
	}
	if fi, err := os.Stat(path); err != nil || !fi.IsDir() {
		t.Errorf("the store was replaced: %v, %v", fi, err)
	}
}
