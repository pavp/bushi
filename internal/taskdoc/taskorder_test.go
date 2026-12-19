package taskdoc

import (
	"strings"
	"testing"
)

const orderFrontmatter = "---\ntask: demo\nbranch: feat/demo\nbase: main\nbase-commit: b850a76\ntest: go test ./...\ncreated: 2026-11-28\nbudget: 400\nbudget-source: default\nforecast: 300-500\ndelivery: chain\nslices:\n  - 1 parse T1 100-200\n  - 2 added T4 100-200\n  - 3 rules T3,T2 100-200\n---\n"

func orderBody(tasks string) string {
	return strings.Replace(validBody, "- [ ] T1 S1 parse: parse the document. Route: inline.\n", tasks, 1)
}

func TestTasksOutOfSliceOrderWarn(t *testing.T) {
	tasks := "- [x] T1 S1 parse: parse. Route: inline. Commit abcdef1.\n- [ ] T2 S1 rules: rules. Route: inline.\n- [ ] T3 S1 more: more rules. Route: inline.\n- [ ] T4 S1 added: added later. Route: inline.\n"
	r := Check("demo", []byte(orderFrontmatter+orderBody(tasks)))
	want := "T4 is in slice 2 but follows T3 of slice 3; list ## Tasks in slice order: move T4's line up to its slice, keeping its ID (never renumber)"
	var got []string
	for _, w := range r.Warnings {
		if strings.Contains(w.Text, "slice order") {
			got = append(got, w.Text)
		}
	}
	if len(got) != 1 || got[0] != want {
		t.Errorf("slice order warnings = %q, want only %q", got, want)
	}
	if len(r.Errors) != 0 {
		t.Errorf("errors %v", r.Errors)
	}
}

func TestTasksInSliceOrderDoNotWarn(t *testing.T) {
	// T2 and T3 share slice 3 in either order; T5 is in no slice; a dropped line keeps its place.
	tasks := "- [x] T1 S1 parse: parse. Route: inline. Commit abcdef1.\n- [ ] T4 S1 added: added later. Route: inline.\n- [ ] T2 S1 rules: rules. Route: inline.\n- [-] T6 S1 gone: dropped. Route: inline.\n- [ ] T3 S1 more: more rules. Route: inline.\n- [ ] T5 S1 extra: unsliced. Route: inline.\n"
	fm := strings.Replace(orderFrontmatter, "  - 3 rules T3,T2 100-200\n", "  - 3 rules T3,T2,T1 100-200\n", 1)
	for _, w := range Check("demo", []byte(fm+orderBody(tasks))).Warnings {
		if strings.Contains(w.Text, "slice order") {
			t.Errorf("unexpected warning: %s", w.Text)
		}
	}
}

func sliceCoverageWarnings(t *testing.T, fm, tasks string) []Finding {
	t.Helper()
	r := Check("demo", []byte(fm+orderBody(tasks)))
	var got []Finding
	for _, w := range r.Warnings {
		if strings.Contains(w.Text, "no slices row") {
			got = append(got, w)
		}
	}
	return got
}

func TestTasksInNoSliceRowWarnOnce(t *testing.T) {
	// T5 is done, T7 parked, T6 dropped; T2 spans slices 2 and 3.
	fm := strings.Replace(orderFrontmatter, "  - 2 added T4 100-200\n  - 3 rules T3,T2 100-200\n", "  - 2 added T4,T2 100-200\n  - 3 rules T3,T2 100-200\n", 1)
	tasks := "- [x] T1 S1 parse: parse. Route: inline. Commit abcdef1.\n- [ ] T4 S1 added: added later. Route: inline.\n- [ ] T2 S1 rules: rules. Route: inline.\n- [ ] T3 S1 more: more rules. Route: inline.\n- [x] T5 S1 extra: unsliced. Route: inline. Commit abcdef2.\n- [-] T6 S1 gone: dropped. Route: inline.\n- [?] T7 S1 asked: parked. Route: inline.\n"
	got := sliceCoverageWarnings(t, fm, tasks)
	want := "T5, T7 are in no slices row; add each ID to the row of the slice that builds it, in the same write as its task line, since a later row change needs a new approval"
	if len(got) != 1 || got[0].Text != want || got[0].Line != 12 {
		t.Errorf("coverage warnings = %v, want only %q on line 12", got, want)
	}
}

func TestOneSliceRowWarnsForAnUnlistedTask(t *testing.T) {
	fm := strings.Replace(orderFrontmatter, "  - 2 added T4 100-200\n  - 3 rules T3,T2 100-200\n", "", 1)
	tasks := "- [x] T1 S1 parse: parse. Route: inline. Commit abcdef1.\n- [ ] T2 S1 rules: rules. Route: inline.\n"
	got := sliceCoverageWarnings(t, fm, tasks)
	want := "T2 is in no slices row; add each ID to the row of the slice that builds it, in the same write as its task line, since a later row change needs a new approval"
	if len(got) != 1 || got[0].Text != want {
		t.Errorf("coverage warnings = %v, want only %q", got, want)
	}
}

func TestNoSliceRowsOrAllListedDoNotWarnCoverage(t *testing.T) {
	noRows := strings.Replace(orderFrontmatter, "  - 1 parse T1 100-200\n  - 2 added T4 100-200\n  - 3 rules T3,T2 100-200\n", "", 1)
	tasks := "- [x] T1 S1 parse: parse. Route: inline. Commit abcdef1.\n- [ ] T2 S1 rules: rules. Route: inline.\n"
	if got := sliceCoverageWarnings(t, noRows, tasks); len(got) != 0 {
		t.Errorf("no rows: unexpected %v", got)
	}
	listed := "- [x] T1 S1 parse: parse. Route: inline. Commit abcdef1.\n- [ ] T4 S1 added: added later. Route: inline.\n- [ ] T2 S1 rules: rules. Route: inline.\n- [ ] T3 S1 more: more rules. Route: inline.\n\n```\n- [ ] T9 S1 sample: a fenced example. Route: inline.\n```\n"
	if got := sliceCoverageWarnings(t, orderFrontmatter, listed); len(got) != 0 {
		t.Errorf("all listed: unexpected %v", got)
	}
}
