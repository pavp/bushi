package content

import (
	"strings"
	"testing"
)

func TestVocabularyNamesEveryRuntimeToolAndTheProduct(t *testing.T) {
	v := Vocabulary{Product: "PRODUCT", Agent: "AGENT", Skill: "SKILL", Shell: "SHELL", Ask: "ASK", FileEdit: "FILEEDIT", GeneralAgent: "GENERAL"}
	state, err := Desired(DefaultThresholds, Features{Vocabulary: v})
	if err != nil {
		t.Fatal(err)
	}
	texts := map[string]string{"output style": state.OutputStyle}
	for _, a := range state.Agents {
		texts[a.Name] = a.Body
	}
	for _, s := range state.Skills {
		for _, f := range s.Files {
			texts[s.Name+"/"+f.Path] = f.Content
		}
	}
	var all strings.Builder
	for name, text := range texts {
		for _, claude := range []string{"Claude Code", "Agent tool", "Skill tool", "Bash", "AskUserQuestion", "Edit, Write", "general-purpose"} {
			if strings.Contains(text, claude) {
				t.Errorf("%s still names %q under another runtime's vocabulary", name, claude)
			}
		}
		all.WriteString(text)
	}
	for _, want := range []string{"not PRODUCT's file memory", "through the AGENT tool", "go to `GENERAL`", "the ASK tool", "call the SKILL tool", "no SKILL tool", "Use SHELL only", "Use SHELL for reading", "(FILEEDIT, shell redirection", "same SHELL command", "its own SHELL command", "a fresh GENERAL subagent"} {
		if !strings.Contains(all.String(), want) {
			t.Errorf("no rendered text contains %q", want)
		}
	}
}

func TestZeroVocabularyRendersClaudeCode(t *testing.T) {
	zero, err := Desired(DefaultThresholds, Features{})
	if err != nil {
		t.Fatal(err)
	}
	explicit, err := Desired(DefaultThresholds, Features{Vocabulary: claudeCode})
	if err != nil {
		t.Fatal(err)
	}
	a, _ := digestOf(zero, 1)
	b, _ := digestOf(explicit, 1)
	if a != b {
		t.Error("the zero vocabulary renders differently from Claude Code's")
	}
}
