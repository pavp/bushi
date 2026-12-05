package content

import (
	"strings"
	"testing"
)

func TestSlicePlanWritesThePlanBeforeAskingAndKeepsApprovalOnARename(t *testing.T) {
	skills, err := Skills(DefaultThresholds)
	if err != nil {
		t.Fatal(err)
	}
	s := skillByName(t, skills, "bushi-slice-plan")
	text := skillText(s)
	for _, w := range []string{
		"Write the plan, or the delta of an approved plan, into the task document before you ask for its approval",
		"a reply sent before the document held what it approves does not count, and the user is asked again",
		"Renaming a slice keeps the approval; moving a task between slices takes a new one.",
	} {
		if !strings.Contains(text, w) {
			t.Errorf("bushi-slice-plan lacks %q", w)
		}
	}
	if !strings.Contains(s.Description, "any planning request") {
		t.Errorf("bushi-slice-plan description does not trigger on a planning request: %q", s.Description)
	}
}

func TestSlicePlanLoadsOnAnyPlanningRequest(t *testing.T) {
	style, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	slicing := section(t, style, "### Delivery and slicing")
	if !strings.Contains(slicing, "on any planning request and before a large task's forecast, `bushi-slice-plan`") {
		t.Error("slicing section does not load bushi-slice-plan on a planning request")
	}
}
