package taskdoc

import (
	"strings"
	"testing"
)

// planAfter returns a valid document with n slice rows and, unless after is "-", an after line holding it.
func planAfter(n int, after string) []byte {
	doc := string(planWith(n, "-"))
	if after == "-" {
		return []byte(doc)
	}
	return []byte(strings.Replace(doc, "slices:\n", strings.TrimRight("after: "+after, " ")+"\nslices:\n", 1))
}

func TestAfterAcceptsDependenciesOnLowerSlices(t *testing.T) {
	for _, v := range []string{"-", "", "2:1", "3:1 4:1,2", "4:3", "4:1,2,3"} {
		r := Check("demo", planAfter(4, v))
		if len(r.Errors) != 0 || len(r.Warnings) != 0 {
			t.Errorf("after: %s: errors %v, warnings %v", v, r.Errors, r.Warnings)
		}
	}
}

func TestAfterRejectsAnEntryThatIsNotALowerSlice(t *testing.T) {
	cases := map[string]string{
		"2:2":      "2:2",
		"2:3":      "2:3",
		"5:1":      "5:1",
		"0:1":      "0:1",
		"2:0":      "2:0",
		"3:1 3:2":  "3:2",
		"3":        "3",
		"3:":       "3:",
		"3:2,1":    "3:2,1",
		"3:1,1":    "3:1,1",
		"x:1":      "x:1",
		"3:1,,2":   "3:1,,2",
		"2:1  3:1": "",
		"3:1, 4:1": "3:1,",
	}
	for v, entry := range cases {
		var got []string
		for _, f := range Check("demo", planAfter(4, v)).Errors {
			if strings.Contains(f.Text, "after:") {
				got = append(got, f.Text)
			}
		}
		if len(got) != 1 || !strings.Contains(got[0], "lower-numbered") || !strings.Contains(got[0], "\""+entry+"\"") {
			t.Errorf("after: %s: errors %v, want one naming %q and lower-numbered slices", v, got, entry)
		}
	}
}

func TestAThreadDocumentsAfterMayNameSlicesOutsideIt(t *testing.T) {
	doc := strings.Replace(string(threadPlan("thread: 2", "3 parse T1 1a2b3c4", "4 rules T2,T3")), "thread: 2\n", "after: 3:1 4:2,3\nthread: 2\n", 1)
	if r := Check("demo", []byte(doc)); len(r.Errors) != 0 {
		t.Fatalf("errors %v", r.Errors)
	}
	doc = strings.Replace(doc, "after: 3:1 4:2,3", "after: 5:1", 1)
	if r := Check("demo", []byte(doc)); len(r.Errors) != 1 || !strings.Contains(r.Errors[0].Text, "\"5:1\"") {
		t.Fatalf("errors %v, want one naming 5:1, a slice the thread does not hold", r.Errors)
	}
}

func TestAfterDepsParsesEachSlicesDependencies(t *testing.T) {
	got, err := AfterDeps("3:1 4:1,2", []int{1, 2, 3, 4}, false)
	if err != nil || len(got) != 2 || len(got[3]) != 1 || got[3][0] != 1 || len(got[4]) != 2 || got[4][1] != 2 {
		t.Fatalf("got %v, %v", got, err)
	}
}
