package claude

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/taskdoc"
)

func TestUnknownRowTokensInAnyPositionKeepRowsSubstacksAndFingerprint(t *testing.T) {
	doc := "---\ntask: x\nbranch: feat/x\nbase: main\nbudget: 400\ndelivery: stacked\nsubstacks: 2\nslices:\n  - 1 a T1 aaaaaaa\n  - 2 b T2 ROW2\n  - 3 c T3\n---\n\n## Tasks\n\n- [x] T1 S1 a: x.\n- [ ] T2 S1 b: x.\n- [ ] T3 S1 c: x.\n"
	for _, tc := range []struct{ plain, odd string }{
		{"bbbbbbb 50-90 budget=450", "bbbbbbb 50-90 owner=pat budget=450"},
		{"bbbbbbb 50-90 budget=450", "later bbbbbbb 50-90 budget=450"},
		{"bbbbbbb 50-90", "bbbbbbb owner=pat 50-90"},
		{"50-90", "50-90 owner=pat"},
		{"bbbbbbb 50-90", "bbbbbbb 50-90 a=b c=d"},
		{"bbbbbbb 50-90", "bbbbbbb 50-90 budget=450 owner=pat"},
	} {
		p := []byte(strings.Replace(doc, "ROW2", tc.plain, 1))
		o := []byte(strings.Replace(doc, "ROW2", tc.odd, 1))
		if planFingerprint(o) != planFingerprint(p) || coreFingerprint(o) != coreFingerprint(p) {
			t.Errorf("%q changed the fingerprint", tc.odd)
		}
		if !slices.Equal(taskdoc.SliceRows(o), taskdoc.SliceRows(p)) {
			t.Errorf("%q: rows %+v, want %+v", tc.odd, taskdoc.SliceRows(o), taskdoc.SliceRows(p))
		}
		so, ok1 := taskdoc.Substacks(o)
		sp, ok2 := taskdoc.Substacks(p)
		if fmt.Sprint(so, ok1) != fmt.Sprint(sp, ok2) {
			t.Errorf("%q: substacks %v %v, want %v %v", tc.odd, so, ok1, sp, ok2)
		}
		if len(taskdoc.Check("x.md", o).Errors) <= len(taskdoc.Check("x.md", p).Errors) {
			t.Errorf("%q: check accepts the row", tc.odd)
		}
	}
}
