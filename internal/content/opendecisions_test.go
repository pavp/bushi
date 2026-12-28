package content

import (
	"strings"
	"testing"
)

func TestOpenDecisionsReachTheUserInOneMessageBeforeTheFirstEdit(t *testing.T) {
	style, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	before := section(t, style, "### Before writing")
	for _, w := range []string{
		"Before the first edit of any change, whatever its size, look for open decisions",
		"results the user would notice in ordinary use, their own mistakes included, that a reasonable person could want otherwise and neither the request nor the repository (docs, tests, how its siblings behave) settles.",
		"show them all in one short plain-text message, the most visible first, one or two lines each with the choice you recommend, and end the turn; a plain yes takes every recommendation.",
		"With none open, go on without mentioning it.",
		"Settle rare cases and how it is built or stored yourself. A choice you would point out to the user when closing is an open decision: ask it now, not then.",
	} {
		if !strings.Contains(before, w) {
			t.Errorf("before writing section lacks %q", w)
		}
	}
	if w := "a menu you relay, a plan's approval stop and a message of open decisions keep every question they hold."; !strings.Contains(style, w) {
		t.Errorf("output style lacks %q", w)
	}
	if w := "a one-slice plan is shown, and only its open decisions are asked."; !strings.Contains(section(t, style, "### Task document"), w) {
		t.Errorf("task document section lacks %q", w)
	}
}
