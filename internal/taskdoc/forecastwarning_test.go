package taskdoc

import (
	"strings"
	"testing"
)

func forecastDoc(rows, tasks string) []byte {
	fm := strings.Replace(validFrontmatter, "  - 1 parse T1 100-200\n  - 2 rules T2,T3 1a2b3c4\n", rows, 1)
	body := strings.Replace(validBody, "- [ ] T1 S1 parse: parse the document. Route: inline.\n", tasks, 1)
	return with(fm, body)
}

const openT1 = "- [ ] T1 S1 parse: parse the document. Route: inline.\n"

func forecastWarnings(r Result) []Finding {
	var out []Finding
	for _, f := range r.Warnings {
		if strings.Contains(f.Text, "no forecast") {
			out = append(out, f)
		}
	}
	return out
}

func TestWarnsOnceForUnstartedRowsWithoutAForecast(t *testing.T) {
	src := forecastDoc("  - 1 parse T1 1a2b3c4\n  - 2 rules T2 \n  - 3 more T3 100-200\n  - 4 last T4\n  - 5 end T5\n", openT1)
	r := Check("demo", src)
	got := forecastWarnings(r)
	if len(r.Errors) != 0 || len(got) != 1 {
		t.Fatalf("errors %v, forecast warnings %v, want one", r.Errors, got)
	}
	if got[0].Line != 12 {
		t.Errorf("warning on line %d, want 12, the slices line", got[0].Line)
	}
	for _, want := range []string{"slices 2, 4, 5 have no forecast", "<low>-<high>", "bushi-slice-plan"} {
		if !strings.Contains(got[0].Text, want) {
			t.Errorf("warning %q lacks %q", got[0].Text, want)
		}
	}
}

func TestWarningNamesASingleRowInTheSingular(t *testing.T) {
	got := forecastWarnings(Check("demo", forecastDoc("  - 1 parse T1 1a2b3c4\n  - 2 rules T2\n", openT1)))
	if len(got) != 1 || !strings.Contains(got[0].Text, "slice 2 has no forecast") {
		t.Errorf("warnings %v, want one naming slice 2", got)
	}
}

func TestNoForecastWarningWhenEveryUnstartedRowHasOne(t *testing.T) {
	if got := forecastWarnings(Check("demo", forecastDoc("  - 1 parse T1 1a2b3c4\n  - 2 rules T2 100-200\n  - 3 more T3 5-9 budget=600\n", openT1))); len(got) != 0 {
		t.Errorf("warnings %v, want none", got)
	}
}

func TestNoForecastWarningForStartedRows(t *testing.T) {
	if got := forecastWarnings(Check("demo", forecastDoc("  - 1 parse T1 1a2b3c4\n  - 2 rules T2 2b3c4d5 budget=600\n", openT1))); len(got) != 0 {
		t.Errorf("warnings %v, want none", got)
	}
}

func TestNoForecastWarningWhenEveryTaskIsDoneOrDropped(t *testing.T) {
	rows := "  - 1 parse T1\n  - 2 rules T2\n"
	for _, task := range []string{
		"- [x] T1 S1 parse: parse the document. Route: inline. Commit 1a2b3c4.\n",
		"- [-] T1 S1 parse: parse the document. Route: inline.\n",
	} {
		if got := forecastWarnings(Check("demo", forecastDoc(rows, task))); len(got) != 0 {
			t.Errorf("%q: warnings %v, want none", task, got)
		}
	}
}

func TestForecastWarningNeverFailsTheCheck(t *testing.T) {
	r := Check("demo", forecastDoc("  - 1 parse T1\n  - 2 rules T2\n", openT1))
	if len(forecastWarnings(r)) != 1 || len(r.Errors) != 0 {
		t.Errorf("errors %v, warnings %v, want the warning and no error", r.Errors, r.Warnings)
	}
}

func TestForecastWarningCountsAParkedTaskAsOpen(t *testing.T) {
	r := Check("demo", forecastDoc("  - 1 parse T1 1a2b3c4\n  - 2 rules T2\n", "- [?] T1 S1 parse: parse the document. Route: inline.\n"))
	got := forecastWarnings(r)
	if len(r.Errors) != 0 || len(got) != 1 {
		t.Fatalf("errors %v, forecast warnings %v, want one", r.Errors, got)
	}
	if got[0].Line != 12 {
		t.Errorf("warning on line %d, want 12, the slices line", got[0].Line)
	}
}

func TestForecastWarningAcceptsAForecastBeforeABudgetToken(t *testing.T) {
	r := Check("demo", forecastDoc("  - 1 parse T1 1a2b3c4\n  - 2 x T2 40-90 budget=500\n", openT1))
	if got := forecastWarnings(r); len(r.Errors) != 0 || len(got) != 0 {
		t.Errorf("errors %v, forecast warnings %v, want none", r.Errors, got)
	}
}
