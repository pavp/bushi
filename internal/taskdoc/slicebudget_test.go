package taskdoc

import (
	"slices"
	"strings"
	"testing"
)

func TestASliceRowCarriesItsOwnBudget(t *testing.T) {
	src := []byte("---\ntask: x\nbudget: 400\nslices:\n  - 1 a T1 aaaaaaa\n  - 2 b T2,T3 bbbbbbb budget=600\n  - 3 c T4 budget=exception\n---\n")
	rows := SliceRows(src)
	want := []SliceRow{{Number: 1, Name: "a", Start: "aaaaaaa"}, {Number: 2, Name: "b", Start: "bbbbbbb", Budget: "600"}, {Number: 3, Name: "c", Budget: "exception"}}
	if !slices.Equal(rows, want) {
		t.Fatalf("SliceRows = %+v, want %+v", rows, want)
	}
	if got, want := SliceTaskOrder(src), []string{"T1", "T2", "T3", "T4"}; !slices.Equal(got, want) {
		t.Errorf("SliceTaskOrder = %v, want %v", got, want)
	}
	for i, want := range []string{"400", "600", "exception"} {
		if got := SliceBudget(src, rows[i]); got != want {
			t.Errorf("SliceBudget(slice %d) = %q, want %q", rows[i].Number, got, want)
		}
	}
}

func TestADocumentWithoutSliceBudgetsUsesItsBudget(t *testing.T) {
	src := []byte("---\ntask: x\nbudget: exception\nslices:\n  - 1 a T1 aaaaaaa\n  - 2 b T2\n---\n")
	for _, r := range SliceRows(src) {
		if r.Budget != "" || SliceBudget(src, r) != "exception" {
			t.Errorf("slice %d: budget %q, SliceBudget %q", r.Number, r.Budget, SliceBudget(src, r))
		}
	}
	if got := SliceBudget(src, SliceRow{}); got != "exception" {
		t.Errorf("SliceBudget without a row = %q", got)
	}
}

func TestCheckAcceptsASliceBudget(t *testing.T) {
	src := strings.NewReplacer("  - 1 parse T1 100-200\n", "  - 1 parse T1 100-200 budget=exception\n", "  - 2 rules T2,T3 1a2b3c4", "  - 2 rules T2,T3 1a2b3c4 budget=600").Replace(validFrontmatter) + validBody
	if r := Check("demo", []byte(src)); len(r.Errors) != 0 {
		t.Fatalf("errors %v", r.Errors)
	}
}

func TestCheckRejectsAnInvalidSliceBudget(t *testing.T) {
	for _, tt := range []struct{ name, row, want string }{
		{"zero", "  - 2 rules T2,T3 1a2b3c4 budget=0", "budget=<n>"},
		{"word", "  - 2 rules T2,T3 1a2b3c4 budget=big", "budget=exception"},
		{"empty", "  - 2 rules T2,T3 budget=", "budget=<n>"},
		{"before the sha", "  - 2 rules T2,T3 budget=600 1a2b3c4", "budget="},
		{"six fields", "  - 2 rules T2,T3 1a2b3c4 budget=600 x", "6 fields"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			src := strings.Replace(validFrontmatter, "  - 2 rules T2,T3 1a2b3c4", tt.row, 1) + validBody
			assertError(t, Check("demo", []byte(src)), 14, tt.want)
		})
	}
}
