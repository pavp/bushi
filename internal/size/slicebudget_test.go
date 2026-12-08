package size

import (
	"strings"
	"testing"
)

func TestObserveMeasuresTheSliceAgainstItsRowBudget(t *testing.T) {
	dir, git := repo(t)
	base := git("rev-parse", "--short", "HEAD")
	d := func(budget, row string) []byte {
		return []byte(strings.ReplaceAll(string(doc(budget, row)), "BASE", base))
	}
	commit := func(name string, n int) {
		writeFile(t, dir, name, lines(n))
		git("add", "-A")
		git("commit", "-q", "-m", name)
	}
	commit("a.go", 60)
	if r, ok, err := Observe(dir, d("50", "1 a T1 BASE budget=100"), "feat/x"); err != nil || ok {
		t.Errorf("60 lines against the row's budget of 100 reported: %+v, %v, %v", r, ok, err)
	}
	commit("b.go", 50)
	r, ok, err := Observe(dir, d("50", "1 a T1 BASE budget=100"), "feat/x")
	if err != nil || !ok || r.Budget != 100 || r.Lines != 110 {
		t.Errorf("110 lines against the row's budget of 100: %+v, %v, %v", r, ok, err)
	}
	commit("c.go", 5)
	if r, ok, err := Observe(dir, d("50", "1 a T1 BASE budget=exception"), "feat/x"); err != nil || !ok || !r.Exception || r.New {
		t.Errorf("the row's budget=exception is a landed line, never an overrun: %+v, %v, %v", r, ok, err)
	}
	commit("d.go", 5)
	if r, ok, err := Observe(dir, d("50", "1 a T1 BASE"), "feat/x"); err != nil || !ok || r.Budget != 50 {
		t.Errorf("a row without a budget did not use the document's: %+v, %v, %v", r, ok, err)
	}
}

func TestSliceReturnsTheResolvedRow(t *testing.T) {
	dir, git := repo(t)
	base := git("rev-parse", "--short", "HEAD")
	src := []byte(strings.ReplaceAll(string(doc("50", "1 a T1 BASE budget=100")), "BASE", base))
	row, _, err := Slice(dir, src, "feat/x", nil)
	if err != nil || row.Number != 1 || row.Start != base || row.Budget != "100" {
		t.Errorf("Slice row = %+v, %v", row, err)
	}
}

func TestARowBudgetReachesOnlyTheCurrentSliceAndNeverTheTracker(t *testing.T) {
	dir, git := repo(t)
	base := git("rev-parse", "--short", "HEAD")
	writeFile(t, dir, "a.go", lines(6))
	git("add", "-A")
	git("commit", "-q", "-m", "a")
	c1 := git("rev-parse", "--short", "HEAD")
	writeFile(t, dir, "b.go", lines(3))
	git("add", "-A")
	git("commit", "-q", "-m", "b")
	for _, tt := range []struct {
		name, budget, delivery string
		rows                   []string
		lines, want            int
	}{
		{"slice 2 after slice 1's exception", "2", "", []string{"1 a T1 BASE budget=exception", "2 b T2 C1"}, 3, 2},
		{"slice 2's budget under the document's exception", "exception", "", []string{"1 a T1 BASE", "2 b T2 C1 budget=2"}, 3, 2},
		{"slice 2's budget under a larger document budget", "100", "", []string{"1 a T1 BASE", "2 b T2 C1 budget=2"}, 3, 2},
		{"the chain tracker with a row exception", "2", "chain", []string{"1 a T1 BASE budget=exception"}, 9, 2},
		{"two slices without budgets", "2", "", []string{"1 a T1 BASE", "2 b T2 C1"}, 3, 2},
		{"one slice without a budget", "8", "", []string{"1 a T1 BASE"}, 9, 8},
		{"no slices", "2", "", nil, 9, 2},
	} {
		src := strings.NewReplacer("BASE", base, "C1", c1, "delivery:\n", "delivery: "+tt.delivery+"\n").Replace(string(doc(tt.budget, tt.rows...)))
		r, ok, err := measureReport(dir, []byte(src), "feat/x", nil)
		if err != nil || !ok || !r.New || r.Lines != tt.lines || r.Budget != tt.want {
			t.Errorf("%s: %+v, %v, %v; want %d lines over %d", tt.name, r, ok, err, tt.lines, tt.want)
		}
	}
	r, ok, err := measureReport(dir, []byte(strings.ReplaceAll(string(doc("exception", "1 a T1 BASE")), "BASE", base)), "feat/x", nil)
	if err != nil || !ok || r.New || !r.Exception {
		t.Errorf("the document's exception is an overrun: %+v, %v, %v", r, ok, err)
	}
}

func TestASliceTwoBranchBeforeAnyStartShaIsNotSliceOne(t *testing.T) {
	dir, git := repo(t)
	git("checkout", "-q", "-b", "feat/x")
	base := git("rev-parse", "--short", "HEAD")
	writeFile(t, dir, "a.go", lines(6))
	git("add", "-A")
	git("commit", "-q", "-m", "a")
	git("switch", "-q", "-c", "feat/x-2-second")
	writeFile(t, dir, "b.go", lines(15))
	git("add", "-A")
	git("commit", "-q", "-m", "b")
	src := []byte(strings.ReplaceAll(string(doc("400", "1 first T1 5-8 budget=10", "2 second T2 100-200")), "BASE", base))
	row, got, err := Slice(dir, src, "feat/x-2-second", nil)
	if err != nil || got != 21 || row.Number != 0 || row.Budget != "" || row.Forecast != "" || row.Start != base {
		t.Errorf("Slice = %+v, %d, %v", row, got, err)
	}
}

func TestSliceBeforeAnyStartShaIsSliceOneFromBaseCommit(t *testing.T) {
	dir, git := repo(t)
	base := git("rev-parse", "--short", "HEAD")
	writeFile(t, dir, "a.go", lines(12))
	git("add", "-A")
	git("commit", "-q", "-m", "a")
	src := []byte(strings.ReplaceAll(string(doc("50", "1 a T1 10-20 budget=100", "2 b T2")), "BASE", base))
	row, got, err := Slice(dir, src, "feat/x", nil)
	if err != nil || got != 12 || row.Number != 1 || row.Name != "a" || row.Start != base || row.Forecast != "10-20" || row.Budget != "100" {
		t.Errorf("Slice = %+v, %d, %v", row, got, err)
	}
	row, got, err = Slice(dir, []byte(strings.ReplaceAll(string(doc("50")), "BASE", base)), "feat/x", nil)
	if err != nil || got != 12 || row.Number != 0 || row.Name != "" {
		t.Errorf("a document without rows: %+v, %d, %v", row, got, err)
	}
}
