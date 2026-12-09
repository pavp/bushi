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
