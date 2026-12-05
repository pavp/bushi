package content

import (
	"strings"
	"testing"
)

func TestSlicingSkillsWriteTheExceptionOnTheSliceRow(t *testing.T) {
	skills, err := Skills(DefaultThresholds)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string][]string{
		"bushi-slice-plan":        {"ending the row with `budget=<n>` or `budget=exception`", "at the end of its slice's row"},
		"bushi-work-unit-commits": {"its row's `budget=<n>`", "end the current slice's row in `slices` with `budget=exception`", "never flip the document's `budget`"},
		"bushi-slice-diff":        {"replaces it for that slice only", "on that slice's row as `budget=exception`"},
	} {
		text := skillText(skillByName(t, skills, name))
		for _, w := range want {
			if !strings.Contains(text, w) {
				t.Errorf("%s lacks %q", name, w)
			}
		}
	}
	for _, f := range TaskFrontmatter {
		if f.Key == "slices" && !strings.Contains(f.Value, "budget=<n> or budget=exception") {
			t.Errorf("slices value lacks the row budget: %q", f.Value)
		}
	}
}
