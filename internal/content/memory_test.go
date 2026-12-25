package content

import (
	"strings"
	"testing"
)

func TestOutputStyleCarriesTheMemoryRulesUnlessOptedOut(t *testing.T) {
	on, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"### Memory", "`mem_current_project`", "`ambiguous_project`", "Memory never overrides the task document", "not Claude Code's file memory", "Save in the turn it happens, before you reply", "approves or rejects a proposal", "One observation per decision or finding", "skip silently when Engram is unavailable", "a title in the session-start Engram index names, call `mem_get_observation` on its ID, even when the request only adds to it", "If the request contradicts it, say so before acting"} {
		if !strings.Contains(on, want) {
			t.Errorf("style lacks %q", want)
		}
	}
	off, err := OutputStyle(DefaultThresholds, Features{NoMemory: true})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(off, "### Memory") || strings.Contains(off, "mem_") {
		t.Error("opted-out style still carries memory rules")
	}
}

func TestOutputStyleCarriesTheGentleMemoryRules(t *testing.T) {
	style, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"call `mem_save` for it then",
		"Before a save, `mem_search` the topic",
		"`mem_update` by ID keeping its `topic_key`",
		"never claim a save that was not confirmed",
		"`mem_context`, then `mem_search`, then `mem_get_observation`",
		"search in the memories' language",
		"Call `mem_session_summary` only when a hook asks or work pauses with something to resume that the task document does not show: the user will clear the context, continue later or close the session, or you hand off. Say where it stopped and the next step, not saved decisions.",
		"Memory never overrides the task document",
	} {
		if !strings.Contains(style, want) {
			t.Errorf("style lacks %q", want)
		}
	}
	if strings.Contains(style, "Before saying done, call `mem_session_summary`") {
		t.Error("style still asks for a session summary at every done")
	}
	if strings.Contains(style, "when a tracked task closes") {
		t.Error("style keeps the task-close-only summary line")
	}
}

func TestOnlyTheWriterIsToldToLeaveMemoryToTheParent(t *testing.T) {
	for _, f := range []Features{{}, {NoMemory: true}} {
		agents, err := Agents(DefaultThresholds, f)
		if err != nil {
			t.Fatal(err)
		}
		for _, a := range agents {
			told := strings.Contains(a.Body, "Make no memory writes")
			if want := a.Name == "bushi-writer" && !f.NoMemory; told != want {
				t.Errorf("%s with %+v: memory line present = %v, want %v", a.Name, f, told, want)
			}
		}
	}
}

func TestDesiredStateCarriesTheMemoryCapabilityUnlessOptedOut(t *testing.T) {
	on, err := Desired(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	off, err := Desired(DefaultThresholds, Features{NoMemory: true})
	if err != nil {
		t.Fatal(err)
	}
	if !on.Memory || off.Memory {
		t.Errorf("memory on = %v, off = %v", on.Memory, off.Memory)
	}
}

func TestTheMemoryRuleSavesBlockedFindingsAndWinsOverEngramGrouping(t *testing.T) {
	style, err := OutputStyle(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"do not wait to be asked, for a commit, for the task to end or for a blocked change to go through: a cause you found is saved even when its fix cannot be applied yet.",
		"One observation per decision or finding, saved when it happens rather than batched, even where Engram's own instructions say to group related conclusions:",
	} {
		if !strings.Contains(style, want) {
			t.Errorf("style lacks %q", want)
		}
	}
	if strings.Contains(style, "not grouped with others or folded into an earlier one") {
		t.Error("style keeps the no-folding clause that contradicts mem_update")
	}
}
