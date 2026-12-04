package taskdoc

import (
	"strings"
	"testing"
)

// threadPlan returns the valid document with the given thread line, when not empty, and slice rows.
func threadPlan(thread string, rows ...string) []byte {
	fm := validFrontmatter
	if thread != "" {
		fm = strings.Replace(fm, "slices:\n", thread+"\nslices:\n", 1)
	}
	fm = strings.Replace(fm, "  - 1 parse T1\n  - 2 rules T2,T3 1a2b3c4\n", "  - "+strings.Join(rows, "\n  - ")+"\n", 1)
	return with(fm, validBody)
}

func TestAThreadDocumentKeepsTheSlicesGlobalNumbers(t *testing.T) {
	r := Check("demo", threadPlan("thread: 2", "3 parse T1 1a2b3c4", "4 rules T2,T3"))
	if len(r.Errors) != 0 || len(r.Warnings) != 0 {
		t.Fatalf("errors %v, warnings %v", r.Errors, r.Warnings)
	}
}

func TestWithoutAThreadSlicesStillStartAtOne(t *testing.T) {
	r := Check("demo", threadPlan("", "3 parse T1 1a2b3c4", "4 rules T2,T3"))
	if len(r.Errors) != 2 || !strings.Contains(r.Errors[0].Text, "out of sequence") {
		t.Fatalf("errors %v, want the two rows out of sequence", r.Errors)
	}
}

func TestAThreadDocumentsSlicesAscend(t *testing.T) {
	r := Check("demo", threadPlan("thread: 2", "4 parse T1 1a2b3c4", "3 rules T2,T3"))
	if len(r.Errors) != 1 || !strings.Contains(r.Errors[0].Text, "ascending") {
		t.Fatalf("errors %v, want one error asking for ascending numbers", r.Errors)
	}
}

func TestAThreadDocumentRejectsARepeatedSliceNumber(t *testing.T) {
	r := Check("demo", threadPlan("thread: 2", "3 parse T1 1a2b3c4", "3 rules T2,T3"))
	if len(r.Errors) != 1 || !strings.Contains(r.Errors[0].Text, "ascending") {
		t.Fatalf("errors %v, want one error asking for ascending numbers", r.Errors)
	}
}

func TestThreadIsAPositiveNumber(t *testing.T) {
	for _, v := range []string{"thread: x", "thread: 0", "thread:"} {
		r := Check("demo", threadPlan(v, "1 parse T1 1a2b3c4", "2 rules T2,T3"))
		if len(r.Errors) != 1 || !strings.Contains(r.Errors[0].Text, "thread:") {
			t.Errorf("%s: errors %v, want one thread error", v, r.Errors)
		}
	}
}

func TestThreadSitsBetweenSubstacksAndSlices(t *testing.T) {
	src := strings.Replace(string(threadPlan("thread: 2", "3 parse T1", "4 rules T2,T3")), "delivery: chain\nthread: 2\n", "thread: 2\ndelivery: chain\n", 1)
	r := Check("demo", []byte(src))
	if len(r.Errors) != 1 || !strings.Contains(r.Errors[0].Text, "out of order") {
		t.Fatalf("errors %v, want one out-of-order error", r.Errors)
	}
}
