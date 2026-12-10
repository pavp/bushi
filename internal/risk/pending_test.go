package risk

import (
	"fmt"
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
	if err := ClosePending(path, "a", 6, "line 6"); err != nil {
		t.Fatal(err)
	}
	got, _ := LoadPending(path)
	if got[0].Until != 6 || got[1].Until != 0 || got[2].Until != 2 || got[3].Until != 6 {
		t.Errorf("pending = %+v", got)
	}
	if got[0].UntilAnchor != "line 6" || got[2].UntilAnchor != "" || got[3].UntilAnchor != "line 6" {
		t.Errorf("anchors = %+v", got)
	}
}

func TestAnEntryClosedAtAnEmptyReflogIsNotOpen(t *testing.T) {
	path := pendingFile(t)
	_ = AddPending(path, Pending{ID: "a"})
	if err := ClosePending(path, "a", 0, ""); err != nil {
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
	if err := MarkBound(path, Bound{4, "line 4"}, false, []Pending{{ID: "closed", Until: 3}}); err != nil {
		t.Fatal(err)
	}
	got, _ := LoadPending(path)
	if len(got) != 2 || got[0].ID != "open" || got[1].ID != "later" {
		t.Fatalf("pending = %+v", got)
	}
	var bound Bound
	_ = ViewPending(path, func(_ []Pending, b Bound) error { bound = b; return nil })
	if bound != (Bound{4, "line 4"}) {
		t.Errorf("bound = %+v", bound)
	}
}

func TestMarkingBoundSettlesOnlyTheEntriesAsTheyWereRead(t *testing.T) {
	path := pendingFile(t)
	for _, p := range []Pending{{ID: "lost", Since: 9, SinceAnchor: "gone"}, {ID: "closed", Until: 3}, {ID: "closedLater", Until: 3}} {
		if err := AddPending(path, p); err != nil {
			t.Fatal(err)
		}
	}
	// closedLater was closed after the settle read it open.
	read := []Pending{{ID: "lost", Since: 9, SinceAnchor: "gone"}, {ID: "closed", Until: 3}, {ID: "closedLater"}}
	if err := MarkBound(path, Bound{5, "line 5"}, false, read); err != nil {
		t.Fatal(err)
	}
	got, _ := LoadPending(path)
	if len(got) != 2 || got[0].ID != "lost" || got[0].Since != 5 || got[0].SinceAnchor != "line 5" || got[1].ID != "closedLater" || got[1].Until != 3 {
		t.Errorf("pending = %+v", got)
	}
}

func TestTheWatermarkOnlyMovesBackOnAReset(t *testing.T) {
	path := pendingFile(t)
	if err := AddPending(path, Pending{ID: "open"}); err != nil {
		t.Fatal(err)
	}
	boundAfter := func(n int, reset bool) Bound {
		t.Helper()
		if err := MarkBound(path, Bound{n, fmt.Sprintf("line %d", n)}, reset, nil); err != nil {
			t.Fatal(err)
		}
		var bound Bound
		_ = ViewPending(path, func(_ []Pending, b Bound) error { bound = b; return nil })
		return bound
	}
	if got := boundAfter(5, false); got != (Bound{5, "line 5"}) {
		t.Errorf("first = %+v", got)
	}
	if got := boundAfter(3, false); got != (Bound{5, "line 5"}) {
		t.Errorf("a smaller bound moved it to %+v", got)
	}
	if got := boundAfter(2, true); got != (Bound{2, "line 2"}) {
		t.Errorf("a reset left it at %+v", got)
	}
}

func TestAPendingFileOfAnotherShapeIsReportedAndLeftAlone(t *testing.T) {
	for name, act := range map[string]func(string) error{
		"add":   func(p string) error { return AddPending(p, Pending{ID: "a"}) },
		"close": func(p string) error { return ClosePending(p, "a", 1, "") },
		"mark":  func(p string) error { return MarkBound(p, Bound{N: 1}, false, nil) },
		"view":  func(p string) error { return ViewPending(p, func([]Pending, Bound) error { return nil }) },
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
