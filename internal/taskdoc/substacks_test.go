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
		fmt.Fprintf(&rows, "  - %d part%d T1\n", i, i)
	}
	line := ""
	if substacks != "-" {
		line = strings.TrimRight("substacks: "+substacks, " ") + "\n"
	}
	fm := strings.Replace(validFrontmatter, "slices:\n  - 1 parse T1\n  - 2 rules T2,T3 1a2b3c4\n", line+"slices:\n"+rows.String(), 1)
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
