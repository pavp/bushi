package content

import (
	"fmt"
	"strings"
	"testing"
)

func TestSlicePlanWritesThePlanBeforeAskingAndStopsOnce(t *testing.T) {
	skills, err := Skills(DefaultThresholds)
	if err != nil {
		t.Fatal(err)
	}
	s := skillByName(t, skills, "bushi-slice-plan")
	text := skillText(s)
	for _, w := range []string{
		"Write the plan, or the delta of an approved plan, into the task document before you ask for its approval",
		"opens with any reply the user types while the plan waits, and stays open when the plan changes later.",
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
		"Plan one slice unless the total exceeds `budget` or the user asked for deliverables kept apart; a one-slice plan is shown, and only its open decisions are asked.",
		"Show a plan of two or more slices asking once, in plain text, for approval and Stacked or Chain",
		"An approval naming neither takes the one you recommended.",
		"What the user then asks to add is approved: tell the delta and build; only growth you propose waits.",
	} {
		if !strings.Contains(taskdoc, w) {
			t.Errorf("task document section lacks %q", w)
		}
	}
	for _, w := range []string{
		"a slice plan that waits for approval,",
		"or a plan of two or more slices, before the user confirms its slice plan",
		"Ask at most one question of your own at a time, then stop and wait for the answer; a menu you relay, a plan's approval stop and a message of open decisions keep every question they hold.",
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
		"The stop follows the slice count: one slice row within budget never waits; two or more wait once for approval, under budget too.",
		"A reply that approves the plan and names neither takes the recommended one: say which in one line and build, never ask again; a question or a requested change is not an approval.",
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
		"each time you write or change a plan of two or more units, estimate each unit and tell the user in one line which units can be built at once, or why none",
		"need about " + floor + "+ changed lines each get one `bushi-writer` per unit, launched in one turn, in any zone, once a plan that waits is approved",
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

func TestTheWriterComparesARefactorByRunningBothVersions(t *testing.T) {
	agents, err := Agents(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range agents {
		if a.Name != "bushi-writer" {
			continue
		}
		for _, w := range []string{"never claim equality from reading the code", "Same: <n> cases compared, <m> differ", "leaves the task incomplete"} {
			if !strings.Contains(a.Body, w) {
				t.Errorf("writer lacks %q", w)
			}
		}
		return
	}
	t.Error("no bushi-writer")
}
