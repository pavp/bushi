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
	if r, ok, err := Observe(dir, d("50", "1 a T1 BASE budget=exception"), "feat/x"); err != nil || ok {
		t.Errorf("reported under the row's budget=exception: %+v, %v, %v", r, ok, err)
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
