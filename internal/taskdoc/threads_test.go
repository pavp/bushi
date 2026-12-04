package taskdoc

import (
	"strings"
	"testing"
)

// planThreads returns a valid document with n slice rows, the given substacks (or "-") and after (or
// "") lines, and a threads line holding val.
func planThreads(n int, substacks, after, val string) []byte {
	doc := string(planWith(n, substacks))
	extra := ""
	if after != "" {
		extra += "after: " + after + "\n"
	}
	extra += strings.TrimRight("threads: "+val, " ") + "\n"
	return []byte(strings.Replace(doc, "slices:\n", extra+"slices:\n", 1))
}

func threadsErrors(fs []Finding) []string {
	var out []string
	for _, f := range fs {
		if strings.Contains(f.Text, "threads:") {
			out = append(out, f.Text)
		}
	}
	return out
}

func TestThreadsAcceptsDisjointSetsInsideOneSubstack(t *testing.T) {
	cases := []struct{ substacks, after, val string }{
		{"-", "", ""},
		{"-", "", "1,2 3 4,5"},
		{"-", "3:1 4:2", "1,3 2,4"},
		{"2", "", "1,2 3,4"},
		{"-", "5:4", "1 2 4,5"},
	}
	for _, c := range cases {
		r := Check("demo", planThreads(5, c.substacks, c.after, c.val))
		if len(r.Errors) != 0 || len(r.Warnings) != 0 {
			t.Errorf("substacks %s after %q threads %q: errors %v, warnings %v", c.substacks, c.after, c.val, r.Errors, r.Warnings)
		}
	}
}

func TestThreadsRejectsSetsThatAreNotDisjointSlices(t *testing.T) {
	cases := map[string]string{
		"1,2 2,3": "slice 2",
		"1,6":     "slice 6",
		"0":       "\"0\"",
		"2,1":     "\"2,1\"",
		"1,,2":    "\"1,,2\"",
		"1  2":    "\"\"",
		"a":       "\"a\"",
		"1,1":     "\"1,1\"",
	}
	for v, want := range cases {
		got := threadsErrors(Check("demo", planThreads(5, "-", "", v)).Errors)
		if len(got) != 1 || !strings.Contains(got[0], want) {
			t.Errorf("threads: %s: errors %v, want one naming %s", v, got, want)
		}
	}
}

func TestThreadsRejectsASetAcrossTwoSubstacks(t *testing.T) {
	got := threadsErrors(Check("demo", planThreads(5, "2", "", "1 2,3")).Errors)
	if len(got) != 1 || !strings.Contains(got[0], "\"2,3\"") || !strings.Contains(got[0], "substack") {
		t.Fatalf("errors %v, want one naming set 2,3 and its substack", got)
	}
}

func TestThreadsRejectsSetsThatNeedEachOther(t *testing.T) {
	for _, c := range []struct{ after, val string }{
		{"3:1 4:2", "1,4 2,3"},
		{"3:1 4:3 5:2", "1,5 2,4"},
	} {
		got := threadsErrors(Check("demo", planThreads(5, "-", c.after, c.val)).Errors)
		if len(got) != 1 || !strings.Contains(got[0], "need each other") {
			t.Errorf("after %q threads %q: errors %v, want one saying the sets need each other", c.after, c.val, got)
		}
	}
}

func TestThreadSetsParsesEachSet(t *testing.T) {
	got, err := ThreadSets("1,2 3", 3)
	if err != nil || len(got) != 2 || len(got[0]) != 2 || got[1][0] != 3 {
		t.Fatalf("got %v, %v", got, err)
	}
}
