package risk

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/pavp/bushi/internal/atomicfile"
)

func storePath(t *testing.T) string {
	t.Helper()
	return StorePath(filepath.Join(t.TempDir(), ".git"))
}

func TestStorePathLivesUnderTheCommonDir(t *testing.T) {
	if got := StorePath("/r/.git"); got != filepath.Join("/r/.git", "bushi", "risk.json") {
		t.Fatalf("StorePath = %q", got)
	}
}

func TestLoadOfAMissingStoreIsEmpty(t *testing.T) {
	got, err := Load(storePath(t))
	if err != nil || len(got) != 0 {
		t.Fatalf("Load = %v, %v", got, err)
	}
}

func TestRecordedDeclarationsAreFoundByAuthorEmailAndTime(t *testing.T) {
	path := storePath(t)
	for _, d := range []Declaration{
		{Email: "me@example.com", Time: 100, SHA: "a1", Items: []int{2}},
		{Email: "me@example.com", Time: 200, SHA: "b2", Items: nil},
	} {
		if err := Record(path, d); err != nil {
			t.Fatal(err)
		}
	}
	decls, err := Load(path)
	if err != nil || len(decls) != 2 {
		t.Fatalf("Load = %v, %v", decls, err)
	}
	if items, ok := Lookup(decls, "ME@example.com", 100); !ok || !slices.Equal(items, []int{2}) {
		t.Errorf("item 2 commit: %v %v", items, ok)
	}
	if items, ok := Lookup(decls, "me@example.com", 200); !ok || len(items) != 0 {
		t.Errorf("none commit: %v %v", items, ok)
	}
	if _, ok := Lookup(decls, "me@example.com", 300); ok {
		t.Error("an undeclared commit was found")
	}
	if _, ok := Lookup(decls, "you@example.com", 100); ok {
		t.Error("another author's commit was found")
	}
}

func TestRecordingPastTheCapDropsTheOldestDeclaration(t *testing.T) {
	path := storePath(t)
	full := make([]Declaration, MaxDeclarations)
	for i := range full {
		full[i] = Declaration{Email: "me@example.com", Time: int64(i), SHA: fmt.Sprintf("s%d", i), Items: []int{2}}
	}
	if err := updateList(path, func([]Declaration) []Declaration { return full }); err != nil {
		t.Fatal(err)
	}
	if err := Record(path, Declaration{Email: "me@example.com", Time: 9999, SHA: "new", Items: []int{1}}); err != nil {
		t.Fatal(err)
	}
	decls, err := Load(path)
	if err != nil || len(decls) != MaxDeclarations {
		t.Fatalf("Load = %d entries, %v; want %d", len(decls), err, MaxDeclarations)
	}
	if decls[0].SHA != "s1" || decls[len(decls)-1].SHA != "new" {
		t.Errorf("first %q, last %q: want s1 and new, the oldest dropped", decls[0].SHA, decls[len(decls)-1].SHA)
	}
	if _, ok := Lookup(decls, "me@example.com", 0); ok {
		t.Error("the oldest declaration is still found")
	}
	if err := Record(path, Declaration{Email: "me@example.com", Time: 1, SHA: "s1", Items: []int{3}}); err != nil {
		t.Fatal(err)
	}
	if decls, _ = Load(path); len(decls) != MaxDeclarations || decls[0].SHA != "s2" {
		t.Errorf("re-recording a kept commit: %d entries, first %q; want %d and s2", len(decls), decls[0].SHA, MaxDeclarations)
	}
}

func TestRecordingPastACapExceededByHandDropsToTheCap(t *testing.T) {
	path := storePath(t)
	over := make([]Declaration, 6000)
	for i := range over {
		over[i] = Declaration{Email: "me@example.com", Time: int64(i), SHA: fmt.Sprintf("s%d", i)}
	}
	if err := updateList(path, func([]Declaration) []Declaration { return over }); err != nil {
		t.Fatal(err)
	}
	if err := Record(path, Declaration{Email: "me@example.com", Time: 9999, SHA: "new"}); err != nil {
		t.Fatal(err)
	}
	decls, err := Load(path)
	if err != nil || len(decls) != MaxDeclarations || decls[0].SHA != "s1001" || decls[len(decls)-1].SHA != "new" {
		t.Fatalf("Load = %d entries, first %q, last %q, %v; want %d, s1001, new", len(decls), decls[0].SHA, decls[len(decls)-1].SHA, err, MaxDeclarations)
	}
}

func TestRecordingTheSameCommitAgainReplacesItsItems(t *testing.T) {
	path := storePath(t)
	for _, items := range [][]int{{1, 2}, {3}} {
		if err := Record(path, Declaration{Email: "me@example.com", Time: 100, SHA: "a1", Items: items}); err != nil {
			t.Fatal(err)
		}
	}
	decls, _ := Load(path)
	if len(decls) != 1 {
		t.Fatalf("entries = %v", decls)
	}
	if items, _ := Lookup(decls, "me@example.com", 100); !slices.Equal(items, []int{3}) {
		t.Errorf("items = %v", items)
	}
}

func TestCommitsSharingAKeyKeepTheUnionOfTheirItems(t *testing.T) {
	path := storePath(t)
	_ = Record(path, Declaration{Email: "me@example.com", Time: 100, SHA: "a1", Items: []int{5}})
	_ = Record(path, Declaration{Email: "me@example.com", Time: 100, SHA: "b2", Items: []int{2, 5}})
	decls, _ := Load(path)
	if items, ok := Lookup(decls, "me@example.com", 100); !ok || !slices.Equal(items, []int{2, 5}) {
		t.Errorf("items = %v %v", items, ok)
	}
}

func TestConcurrentRecordsAreAllKept(t *testing.T) {
	path := storePath(t)
	var wg sync.WaitGroup
	for i := range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := Record(path, Declaration{Email: "me@example.com", Time: int64(i), SHA: fmt.Sprint(i)}); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if decls, err := Load(path); err != nil || len(decls) != 20 {
		t.Fatalf("kept %d entries, %v", len(decls), err)
	}
}

func TestDropRemovesOnlyTheNamedCommitsAndKeepsLaterRecords(t *testing.T) {
	path := storePath(t)
	for _, sha := range []string{"a", "b", "c"} {
		if err := Record(path, Declaration{Email: "me@example.com", Time: 1, SHA: sha, Items: []int{2}}); err != nil {
			t.Fatal(err)
		}
	}
	snapshot, _ := Load(path)
	if err := Record(path, Declaration{Email: "me@example.com", Time: 2, SHA: "d"}); err != nil {
		t.Fatal(err)
	}
	if err := Drop(path, []string{snapshot[0].SHA, snapshot[2].SHA, "gone"}); err != nil {
		t.Fatal(err)
	}
	decls, err := Load(path)
	var shas []string
	for _, d := range decls {
		shas = append(shas, d.SHA)
	}
	if err != nil || !slices.Equal(shas, []string{"b", "d"}) {
		t.Fatalf("after Drop the store holds %v, %v; want [b d]", shas, err)
	}
}

func TestACorruptStoreIsReportedAndLeftAlone(t *testing.T) {
	path := storePath(t)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err == nil {
		t.Error("Load of a corrupt store returned no error")
	}
	if err := Record(path, Declaration{Email: "me@example.com", Time: 1, SHA: "a"}); err == nil {
		t.Error("Record over a corrupt store returned no error")
	}
	if b, _ := os.ReadFile(path); string(b) != "{not json" {
		t.Errorf("corrupt store rewritten: %q", b)
	}
}

func TestAnAmendReplacesTheDeclarationOfTheCommitItRewrites(t *testing.T) {
	path := storePath(t)
	_ = Record(path, Declaration{Email: "me@example.com", Time: 100, SHA: "a1", Items: []int{1, 2}})
	_ = Record(path, Declaration{Email: "me@example.com", Time: 100, SHA: "c3", Items: []int{5}})
	if err := Amend(path, "a1", Declaration{Email: "me@example.com", Time: 100, SHA: "b2", Items: []int{3}}); err != nil {
		t.Fatal(err)
	}
	decls, _ := Load(path)
	if len(decls) != 2 {
		t.Fatalf("entries = %v", decls)
	}
	if items, _ := Lookup(decls, "me@example.com", 100); !slices.Equal(items, []int{3, 5}) {
		t.Errorf("items = %v", items)
	}
}

func TestAStoreOfAnotherShapeIsReportedAndLeftAlone(t *testing.T) {
	for _, c := range []string{"null", "{}", `{"declarations":[]}}`, `{"declarations":[]}]`, `{"decls":[{"email":"a","time":1,"sha":"z","items":[2]}]}`} {
		path := storePath(t)
		_ = os.MkdirAll(filepath.Dir(path), 0o755)
		_ = os.WriteFile(path, []byte(c), 0o644)
		if _, err := Load(path); err == nil {
			t.Errorf("%s: Load returned no error", c)
		}
		if err := Record(path, Declaration{Email: "me@example.com", Time: 1, SHA: "a"}); err == nil {
			t.Errorf("%s: Record returned no error", c)
		}
		if b, _ := os.ReadFile(path); string(b) != c {
			t.Errorf("%s: rewritten to %q", c, b)
		}
	}
}

func TestADeclarationWithoutACommitIsRefused(t *testing.T) {
	path := storePath(t)
	if err := Record(path, Declaration{Email: "me@example.com", Time: 1}); err == nil {
		t.Error("Record without a sha returned no error")
	}
	if err := Amend(path, "", Declaration{Email: "me@example.com", Time: 1, SHA: "b"}); err == nil {
		t.Error("Amend without the rewritten sha returned no error")
	}
}

func TestAnAmendOfAnAmendKeepsOnlyTheLatestDeclaration(t *testing.T) {
	path := storePath(t)
	_ = Record(path, Declaration{Email: "me@example.com", Time: 100, SHA: "a1", Items: []int{1, 2}})
	_ = Record(path, Declaration{Email: "me@example.com", Time: 100, SHA: "c3", Items: []int{5}})
	_ = Amend(path, "a1", Declaration{Email: "me@example.com", Time: 100, SHA: "b2", Items: []int{3}})
	_ = Amend(path, "b2", Declaration{Email: "me@example.com", Time: 100, SHA: "d4"})
	decls, _ := Load(path)
	if items, ok := Lookup(decls, "me@example.com", 100); len(decls) != 2 || !ok || !slices.Equal(items, []int{5}) {
		t.Errorf("entries %v, items %v %v", decls, items, ok)
	}
}

func TestTheUnionIsSortedWithoutDuplicatesAcrossEmailCase(t *testing.T) {
	path := storePath(t)
	_ = Record(path, Declaration{Email: "me@x", Time: 7, SHA: "a", Items: []int{6, 2}})
	_ = Record(path, Declaration{Email: "ME@x", Time: 7, SHA: "b", Items: []int{2, 1}})
	_ = Record(path, Declaration{Email: "me@x", Time: 7, SHA: "c"})
	decls, _ := Load(path)
	if items, ok := Lookup(decls, "me@x", 7); !ok || !slices.Equal(items, []int{1, 2, 6}) {
		t.Errorf("items = %v %v", items, ok)
	}
}

func TestRecordWaitsForTheStoreLockAndLoadDoesNot(t *testing.T) {
	path := storePath(t)
	_ = Record(path, Declaration{Email: "me@example.com", Time: 1, SHA: "a"})
	unlock, err := atomicfile.Lock(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := Load(path); err != nil {
		t.Fatal(err)
	}
	done := make(chan error)
	go func() { done <- Record(path, Declaration{Email: "me@example.com", Time: 2, SHA: "b"}) }()
	select {
	case <-done:
		t.Fatal("Record wrote while the lock was held")
	case <-time.After(200 * time.Millisecond):
	}
	unlock()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if decls, _ := Load(path); len(decls) != 2 {
		t.Errorf("entries = %v", decls)
	}
}

func TestACommitIsFoundByItsShaOrByItsAuthorEmailAndTime(t *testing.T) {
	decls := []Declaration{
		{Email: "me@example.com", Time: 100, SHA: "a1", Items: []int{2}},
		{Email: "me@example.com", Time: 200, SHA: "b2"},
		{Email: "me@example.com", Time: 300, SHA: "c3", Items: []int{6}},
	}
	for _, c := range []struct {
		name, sha, email string
		time             int64
		items            []int
		found            bool
	}{
		{"by the key after a rewrite", "new", "ME@example.com", 100, []int{2}, true},
		{"by the sha when the author time changed", "a1", "me@example.com", 999, []int{2}, true},
		{"a none", "b2", "me@example.com", 200, nil, true},
		{"the union of both", "a1", "me@example.com", 300, []int{2, 6}, true},
		{"neither", "zz", "you@example.com", 100, nil, false},
	} {
		items, found := LookupCommit(decls, c.sha, c.email, c.time)
		if found != c.found || !slices.Equal(items, c.items) {
			t.Errorf("%s: %v %v, want %v %v", c.name, items, found, c.items, c.found)
		}
	}
}
