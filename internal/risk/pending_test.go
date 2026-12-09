package risk

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestPendingDeclarationsAreKeptUntilTaken(t *testing.T) {
	path := PendingPath(filepath.Join(t.TempDir(), ".git"))
	if got, err := LoadPending(path); err != nil || len(got) != 0 {
		t.Fatalf("empty: %v %v", got, err)
	}
	for _, p := range []Pending{{Parent: "a1", Commits: 1, Items: []int{2}}, {Parent: "b2", Commits: 2}} {
		if err := AddPending(path, p); err != nil {
			t.Fatal(err)
		}
	}
	got, err := LoadPending(path)
	if err != nil || len(got) != 2 || got[0].Parent != "a1" || !slices.Equal(got[0].Items, []int{2}) || got[1].Commits != 2 {
		t.Fatalf("pending = %+v, %v", got, err)
	}
}

func TestRemovedPendingDeclarationsLeaveTheOthers(t *testing.T) {
	path := PendingPath(filepath.Join(t.TempDir(), ".git"))
	a, b, c := Pending{Parent: "a1", Since: 3, Commits: 1, Items: []int{2}}, Pending{Parent: "a1", Commits: 1}, Pending{Parent: "c3", Commits: 2}
	later := a
	later.Since = 4
	for _, p := range []Pending{a, b, c, later} {
		if err := AddPending(path, p); err != nil {
			t.Fatal(err)
		}
	}
	if err := RemovePending(path, a, c, Pending{Parent: "zz", Commits: 1}); err != nil {
		t.Fatal(err)
	}
	got, err := LoadPending(path)
	if err != nil || len(got) != 2 || got[0].Parent != "a1" || len(got[0].Items) != 0 || got[1].Since != 4 || !slices.Equal(got[1].Items, []int{2}) {
		t.Fatalf("pending = %+v, %v", got, err)
	}
	if err := RemovePending(path, b, later); err != nil {
		t.Fatal(err)
	}
	if got, _ := LoadPending(path); len(got) != 0 {
		t.Errorf("pending = %+v", got)
	}
}

func TestRemovingAnUndeclaredPendingLeavesADeclaredOne(t *testing.T) {
	path := PendingPath(filepath.Join(t.TempDir(), ".git"))
	declared, undeclared := Pending{Parent: "a1", Commits: 1}, Pending{Parent: "a1", Commits: 1, Undeclared: true}
	for _, p := range []Pending{declared, undeclared} {
		if err := AddPending(path, p); err != nil {
			t.Fatal(err)
		}
	}
	if err := RemovePending(path, undeclared); err != nil {
		t.Fatal(err)
	}
	if got, err := LoadPending(path); err != nil || len(got) != 1 || got[0].Undeclared {
		t.Fatalf("pending = %+v, %v", got, err)
	}
}

func TestAPendingFileOfAnotherShapeIsLeftAloneByARemoval(t *testing.T) {
	path := PendingPath(filepath.Join(t.TempDir(), ".git"))
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	_ = os.WriteFile(path, []byte("{}"), 0o644)
	if err := RemovePending(path, Pending{Parent: "a1", Commits: 1}); err == nil {
		t.Error("RemovePending over another shape returned no error")
	}
	if b, _ := os.ReadFile(path); string(b) != "{}" {
		t.Errorf("rewritten to %q", b)
	}
}

func TestAPendingFileOfAnotherShapeIsReportedAndLeftAlone(t *testing.T) {
	path := PendingPath(filepath.Join(t.TempDir(), ".git"))
	_ = os.MkdirAll(filepath.Dir(path), 0o755)
	_ = os.WriteFile(path, []byte("{}"), 0o644)
	if err := AddPending(path, Pending{Parent: "a1", Commits: 1}); err == nil {
		t.Error("AddPending over another shape returned no error")
	}
	if b, _ := os.ReadFile(path); string(b) != "{}" {
		t.Errorf("rewritten to %q", b)
	}
}
