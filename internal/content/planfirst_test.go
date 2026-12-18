package content

import (
	"fmt"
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

func TestThePlanStopFollowsTheSliceCount(t *testing.T) {
	style, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	taskdoc := section(t, style, "### Task document")
	for _, w := range []string{
		"Plan one slice unless the total exceeds `budget` or the user asked for deliverables kept apart; a one-slice plan is shown, never asked.",
		"Show a plan of two or more slices asking, in plain text, for approval and Stacked or Chain",
	} {
		if !strings.Contains(taskdoc, w) {
			t.Errorf("task document section lacks %q", w)
		}
	}
	for _, w := range []string{
		"a slice plan that waits for approval,",
		"or a plan of two or more slices, before the user confirms its slice plan",
		"Ask at most one question of your own at a time, then stop and wait for the answer; a menu you relay and a plan's approval stop keep every question they hold.",
	} {
		if !strings.Contains(style, w) {
			t.Errorf("output style lacks %q", w)
		}
	}
	skills, err := Skills(DefaultThresholds)
	if err != nil {
		t.Fatal(err)
	}
	text := skillText(skillByName(t, skills, "bushi-slice-plan"))
	for _, w := range []string{
		"under the budget it never justifies slicing; only the user asking for deliverables kept apart does.",
		"| Total within budget, no deliverables asked apart |",
		"| Within budget, the user asked for deliverables kept apart | Slice plan, one slice per deliverable; ask Stacked or Chain; stop. |",
		"The stop follows the slice count: one slice row within budget never waits; two or more wait for approval and `Stacked` or `Chain`, under budget too.",
		"never remove rows to pass the gate",
	} {
		if !strings.Contains(text, w) {
			t.Errorf("bushi-slice-plan lacks %q", w)
		}
	}
}

func TestTheWriterTriggerCountsChangedLinesAndPastZoneHighIsAJudgment(t *testing.T) {
	style, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	floor := fmt.Sprint(DefaultThresholds.InlineWriteFloorLines)
	for _, w := range []string{
		"each needs about " + floor + "+ changed lines, launch one `bushi-writer` per unit, all in one turn, in any zone, once a plan that waits is approved.",
		"size alone, a large task, file count or cost is never a reason to delegate a writer.",
		"From zone high on, delegating a single unit is a judgment, not a trigger.",
		"keep working inline when the rest is short or depends on what you hold.",
	} {
		if !strings.Contains(style, w) {
			t.Errorf("output style lacks %q", w)
		}
	}
	if strings.Contains(style, "several files or about") {
		t.Error("the writer trigger still counts files")
	}
}
