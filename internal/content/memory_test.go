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
	for _, want := range []string{"### Memory", "`mem_current_project`", "`ambiguous_project`", "Memory never overrides the task document", "not Claude Code's file memory", "Save in the turn it happens, before you reply", "approves or rejects a proposal", "One observation per decision or finding", "skip silently when Engram is unavailable"} {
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

func TestModelMemoryModeCarriesTheGentleRules(t *testing.T) {
	for _, mode := range []string{"", MemoryModeModel} {
		style, err := OutputStyle(DefaultThresholds, Features{MemoryMode: mode})
		if err != nil {
			t.Fatal(err)
		}
		for _, want := range []string{
			"call `mem_save` for it then",
			"Before a save, `mem_search` the topic",
			"`mem_update` by ID keeping its `topic_key`",
			"never claim a save that was not confirmed",
			"`mem_context`, then `mem_search`, then `mem_get_observation`",
			"Before saying done, call `mem_session_summary`",
			"bookkeeping, never the reply",
			"deliver the answer anyway",
			"Memory never overrides the task document",
		} {
			if !strings.Contains(style, want) {
				t.Errorf("mode %q: style lacks %q", mode, want)
			}
		}
		if strings.Contains(style, "when a tracked task closes") {
			t.Errorf("mode %q: style keeps the task-close-only summary line", mode)
		}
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
