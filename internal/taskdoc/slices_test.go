package taskdoc

import (
	"slices"
	"testing"
)

func TestSliceRows(t *testing.T) {
	src := []byte("---\ntask: x\nslices:\n  - 1 a T1 aaaaaaa\n  - 2 b T2,T3\n  - 3 c T4 not-a-sha\n  - bad\n---\n  - 9 z T9 bbbbbbb\n")
	want := []SliceRow{{Number: 1, Name: "a", Start: "aaaaaaa"}, {Number: 2, Name: "b"}, {Number: 3, Name: "c"}}
	if got := SliceRows(src); !slices.Equal(got, want) {
		t.Errorf("SliceRows = %+v, want %+v", got, want)
	}
	if got, want := SliceTaskOrder(src), []string{"T1", "T2", "T3", "T4"}; !slices.Equal(got, want) {
		t.Errorf("SliceTaskOrder = %v, want %v", got, want)
	}
}

func TestSliceNumber(t *testing.T) {
	for _, tt := range []struct {
		current string
		want    int
		ok      bool
	}{{"feat/x-2-size", 2, true}, {"feat/x-12-a-b", 12, true}, {"feat/x", 0, false}, {"feat/xy-2-a", 0, false}, {"feat/x-a-2", 0, false}} {
		if n, ok := SliceNumber("feat/x", tt.current); n != tt.want || ok != tt.ok {
			t.Errorf("SliceNumber(%q) = %d, %v", tt.current, n, ok)
		}
	}
}
