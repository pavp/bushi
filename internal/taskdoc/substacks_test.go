package taskdoc

import (
	"fmt"
	"strings"
	"testing"
)

// planWith returns a valid document with n slice rows and, unless substacks is "-", a substacks line holding it.
func planWith(n int, substacks string) []byte {
	var rows strings.Builder
	for i := 1; i <= n; i++ {
		fmt.Fprintf(&rows, "  - %d part%d T1 10-20\n", i, i)
	}
	line := ""
	if substacks != "-" {
		line = strings.TrimRight("substacks: "+substacks, " ") + "\n"
	}
	fm := strings.Replace(validFrontmatter, "slices:\n  - 1 parse T1 100-200\n  - 2 rules T2,T3 1a2b3c4\n", line+"slices:\n"+rows.String(), 1)
	return with(fm, validBody)
}

func substackFindings(fs []Finding) []string {
	var out []string
	for _, f := range fs {
		if strings.Contains(f.Text, "substacks") {
			out = append(out, f.Text)
		}
	}
	return out
}

func TestSubstacksKeyIsOptional(t *testing.T) {
	for _, n := range []int{2, 5} {
		r := Check("demo", planWith(n, "-"))
		if len(r.Errors) != 0 || len(r.Warnings) != 0 {
			t.Errorf("%d slices without substacks: errors %v, warnings %v", n, r.Errors, r.Warnings)
		}
	}
}

func TestSubstacksAcceptsNoneAndAscendingCuts(t *testing.T) {
	for _, v := range []string{"none", "2", "2,4", "1,3,5"} {
		r := Check("demo", planWith(6, v))
		if len(r.Errors) != 0 || len(r.Warnings) != 0 {
			t.Errorf("substacks: %s: errors %v, warnings %v", v, r.Errors, r.Warnings)
		}
	}
}

func TestSubstacksRejectsCutsThatAreNotSlicesBeforeTheLast(t *testing.T) {
	for _, v := range []string{"4,2", "2,2", "0", "6", "7", "two", "2, 4", "none,2"} {
		got := substackFindings(Check("demo", planWith(6, v)).Errors)
		if len(got) != 1 || !strings.Contains(got[0], "none") || !strings.Contains(got[0], "ascending") {
			t.Errorf("substacks: %s: errors %v, want one naming none and ascending cuts", v, got)
		}
	}
}

func TestLongPlanWithoutASubstackAnswerWarns(t *testing.T) {
	for _, v := range []string{"-", ""} {
		r := Check("demo", planWith(6, v))
		got := substackFindings(r.Warnings)
		if len(r.Errors) != 0 || len(got) != 1 || !strings.Contains(got[0], "more than 5 slices") || !strings.Contains(got[0], "## Log") {
			t.Errorf("6 slices, substacks %q: errors %v, warnings %v", v, r.Errors, got)
		}
	}
	if got := substackFindings(Check("demo", planWith(5, "")).Warnings); len(got) != 0 {
		t.Errorf("5 slices: warnings %v, want none", got)
	}
}

func TestLongPlanWarningNamesTheSkill(t *testing.T) {
	got := substackFindings(Check("demo", planWith(6, "")).Warnings)
	if len(got) != 1 || !strings.Contains(got[0], "load bushi-slice-plan and answer by its substack rule; write substacks:") {
		t.Errorf("warnings %v, want one sending the reader to bushi-slice-plan before writing substacks", got)
	}
}

func TestScaffoldExplainsSubstacks(t *testing.T) {
	src := Scaffold{Name: "demo"}.Render()
	if !strings.Contains(src, "\nsubstacks:\n") || !strings.Contains(src, "more than 5 rows, write none or the slices each substack ends after") || strings.Contains(src, "%!") {
		t.Errorf("scaffold does not explain substacks:\n%s", src)
	}
	if !strings.Contains(src, "load bushi-slice-plan and answer by its substack rule; once slices has more than 5 rows, write none") {
		t.Errorf("scaffold does not send the reader to bushi-slice-plan:\n%s", src)
	}
}

func TestSubstacksSitsBetweenDeliveryAndSlices(t *testing.T) {
	src := strings.Replace(string(planWith(2, "none")), "delivery: chain\nsubstacks: none\n", "substacks: none\ndelivery: chain\n", 1)
	r := Check("demo", []byte(src))
	if len(r.Errors) != 1 || !strings.Contains(r.Errors[0].Text, "out of order") {
		t.Errorf("errors %v, want one out-of-order error", r.Errors)
	}
}

// readyDoc returns a document with three slices, one task each, cut after slice 1; done marks T1-T3.
func readyDoc(publish, substacks, done string) []byte {
	var tasks strings.Builder
	for i, mark := range done {
		fmt.Fprintf(&tasks, "- [%c] T%d S1 t%d: t. Route: inline.\n", mark, i+1, i+1)
	}
	fm := "---\ntask: x\nbranch: feat/x\nbase-commit:\nbudget: 400\n" + publish + "substacks: " + substacks + "\nslices:\n  - 1 a T1\n  - 2 b T2\n  - 3 c T3\n---\n"
	return []byte(fm + "\n## Tasks\n\n" + tasks.String())
}

func TestReadySubstack(t *testing.T) {
	for _, c := range []struct {
		name, publish, substacks, done string
		want                           Substack
		ok                             bool
	}{
		{"no substacks", "", "", "xxx", Substack{}, false},
		{"none", "", "none", "xxx", Substack{}, false},
		{"invalid cuts", "", "3", "xxx", Substack{}, false},
		{"cuts with no substack done", "", "1", "  x", Substack{}, false},
		{"first substack done", "", "1", "xx ", Substack{1, 1}, true},
		{"first substack done, publish substack", "publish: substack\n", "1", "x  ", Substack{1, 1}, true},
		{"all done", "", "1", "xxx", Substack{2, 3}, true},
		{"publish end", "publish: end\n", "1", "xxx", Substack{}, false},
		{"publish slice", "publish: slice\n", "1", "x  ", Substack{}, false},
		{"open task in no row holds the last substack", "", "1", "xxx ", Substack{1, 1}, true},
		{"parked task in no row holds the last substack", "", "1", "xxx?", Substack{1, 1}, true},
		{"done task in no row", "", "1", "xxxx", Substack{2, 3}, true},
		{"dropped task in no row", "", "1", "xxx-", Substack{2, 3}, true},
		{"open task in no row, first substack open", "", "1", " xx ", Substack{}, false},
	} {
		got, ok := ReadySubstack(readyDoc(c.publish, c.substacks, c.done))
		if got != c.want || ok != c.ok {
			t.Errorf("%s: ReadySubstack = %v, %v; want %v, %v", c.name, got, ok, c.want, c.ok)
		}
	}
}

func TestSubstacksSplitsTheSlicesAtTheCuts(t *testing.T) {
	got, ok := Substacks(planWith(6, "2,4"))
	if want := []Substack{{1, 2}, {3, 4}, {5, 6}}; !ok || fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("Substacks = %v, %v; want %v, true", got, ok, want)
	}
	if got := fmt.Sprint(Substack{3, 4}); got != "3-4" {
		t.Errorf("Substack{3, 4} prints %q, want 3-4", got)
	}
	for _, v := range []string{"-", "", "none", "4,2"} {
		if got, ok := Substacks(planWith(6, v)); ok || got != nil {
			t.Errorf("substacks %q: Substacks = %v, %v; want nil, false", v, got, ok)
		}
	}
}
