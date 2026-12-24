package opencode

import (
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/content"
)

func TestTheInstructionsNameOpenCodesTools(t *testing.T) {
	f := Adapter{}.Features()
	if !f.NoMemory {
		t.Error("Features keeps the memory rules, which need Engram")
	}
	v := f.Vocabulary
	want := content.Vocabulary{Product: "OpenCode", Agent: "subagent", Skill: "skill", Shell: "shell", Ask: "question", FileEdit: "edit, write, patch", GeneralAgent: "general"}
	if v != want {
		t.Errorf("Vocabulary = %+v, want %+v", v, want)
	}
}

func TestTheHostTellsTheHandlersHowToInstall(t *testing.T) {
	if Host.Product != "OpenCode" || !strings.HasSuffix(Host.Install, "--runtime opencode") || Host.RenderVersion != RenderVersion {
		t.Errorf("Host = %+v", Host)
	}
}
