package risk

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func pendingFile(t *testing.T) string {
	t.Helper()
	return PendingPath(filepath.Join(t.TempDir(), ".git"))
}

func TestPendingDeclarationsAreKeptUntilTaken(t *testing.T) {
	path := pendingFile(t)
	if got, err := LoadPending(path); err != nil || len(got) != 0 {
		t.Fatalf("empty: %v %v", got, err)
	}
	for _, p := range []Pending{{ID: "a", Items: []int{2}}, {ID: "b", Since: 3}} {
		if err := AddPending(path, p); err != nil {
			t.Fatal(err)
		}
	}
	got, err := LoadPending(path)
	if err != nil || len(got) != 2 || got[0].ID != "a" || !slices.Equal(got[0].Items, []int{2}) || got[1].Since != 3 {
		t.Fatalf("pending = %+v, %v", got, err)
	}
}

func TestClosingPendingEndsOnlyTheOpenEntriesOfThatCommand(t *testing.T) {
	path := pendingFile(t)
	for _, p := range []Pending{{ID: "a"}, {ID: "b"}, {ID: "a", Since: 1, Until: 2}, {ID: "a", Since: 4}} {
		if err := AddPending(path, p); err != nil {
			t.Fatal(err)
		}
	}
	if err := ClosePending(path, "a", 6); err != nil {
		t.Fatal(err)
	}
	got, _ := LoadPending(path)
	if got[0].Until != 6 || got[1].Until != 0 || got[2].Until != 2 || got[3].Until != 6 {
		t.Errorf("pending = %+v", got)
	}
}

func TestAnEntryClosedAtAnEmptyReflogIsNotOpen(t *testing.T) {
	path := pendingFile(t)
	_ = AddPending(path, Pending{ID: "a"})
	if err := ClosePending(path, "a", 0); err != nil {
		t.Fatal(err)
	}
	if got, _ := LoadPending(path); got[0].Until != 1 {
		t.Errorf("pending = %+v", got)
	}
}

func TestMarkingBoundDropsTheClosedEntriesItReached(t *testing.T) {
	path := pendingFile(t)
	for _, p := range []Pending{{ID: "closed", Until: 3}, {ID: "open"}, {ID: "later", Since: 3, Until: 5}} {
		if err := AddPending(path, p); err != nil {
			t.Fatal(err)
		}
	}
	if err := MarkBound(path, 4, false); err != nil {
		t.Fatal(err)
	}
	got, _ := LoadPending(path)
	if len(got) != 2 || got[0].ID != "open" || got[1].ID != "later" {
		t.Fatalf("pending = %+v", got)
	}
	var bound int
	_ = ViewPending(path, func(_ []Pending, b int) error { bound = b; return nil })
	if bound != 4 {
		t.Errorf("bound = %d", bound)
	}
}

func TestTheWatermarkOnlyMovesBackOnAReset(t *testing.T) {
	path := pendingFile(t)
	if err := AddPending(path, Pending{ID: "open"}); err != nil {
		t.Fatal(err)
	}
	boundAfter := func(n int, reset bool) int {
		t.Helper()
		if err := MarkBound(path, n, reset); err != nil {
			t.Fatal(err)
		}
		var bound int
		_ = ViewPending(path, func(_ []Pending, b int) error { bound = b; return nil })
		return bound
	}
	if got := boundAfter(5, false); got != 5 {
		t.Errorf("first = %d", got)
	}
	if got := boundAfter(3, false); got != 5 {
		t.Errorf("a smaller bound moved it to %d", got)
	}
	if got := boundAfter(2, true); got != 2 {
		t.Errorf("a reset left it at %d", got)
	}
}

func TestAPendingFileOfAnotherShapeIsReportedAndLeftAlone(t *testing.T) {
	for name, act := range map[string]func(string) error{
		"add":   func(p string) error { return AddPending(p, Pending{ID: "a"}) },
		"close": func(p string) error { return ClosePending(p, "a", 1) },
		"mark":  func(p string) error { return MarkBound(p, 1, false) },
		"view":  func(p string) error { return ViewPending(p, func([]Pending, int) error { return nil }) },
	} {
		path := pendingFile(t)
		_ = os.MkdirAll(filepath.Dir(path), 0o755)
		_ = os.WriteFile(path, []byte("{}"), 0o644)
		if err := act(path); err == nil {
			t.Errorf("%s over another shape returned no error", name)
		}
		if b, _ := os.ReadFile(path); string(b) != "{}" {
			t.Errorf("%s: rewritten to %q", name, b)
		}
	}
}
