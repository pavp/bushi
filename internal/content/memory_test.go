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
	for _, want := range []string{"### Memory", "`mem_current_project`", "`ambiguous_project`", "Memory never overrides the task document", "not Claude Code's file memory", "with `mem_save` when it appears", "one summary when a tracked task closes", "skip silently when Engram is unavailable"} {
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
