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
