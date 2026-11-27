package content

import (
	"strings"
	"testing"
)

func agentByName(t *testing.T, name string) Agent {
	t.Helper()
	agents, err := Agents()
	if err != nil {
		t.Fatal(err)
	}
	for _, a := range agents {
		if a.Name == name {
			return a
		}
	}
	t.Fatalf("agent %s not rendered", name)
	return Agent{}
}

func TestSkillsSectionNameIsPinned(t *testing.T) {
	if Sections.SkillsToLoad != "Skills to load" {
		t.Errorf("skills section renamed to %q; parent prompts and agent contracts depend on it", Sections.SkillsToLoad)
	}
}

func TestWriterLoadsAndReportsSkills(t *testing.T) {
	body := agentByName(t, "bushi-writer").Body
	for _, want := range []string{"`## Skills to load`", "Skills: loaded [...]; unavailable [...]", "never search for it on disk"} {
		if !strings.Contains(body, want) {
			t.Errorf("writer body lacks %q", want)
		}
	}
}

func TestWriterCannotDelegate(t *testing.T) {
	if a := agentByName(t, "bushi-writer"); a.Access != AccessWrite {
		t.Errorf("writer access = %q", a.Access)
	}
}

func TestAgentBodiesAreResolvedAndSelfContained(t *testing.T) {
	agents, err := Agents()
	if err != nil {
		t.Fatal(err)
	}
	unshipped := []string{"bushi task", "bushi risk", "PostToolUse", "PreToolUse", "SessionStart"}
	for _, a := range agents {
		if strings.Contains(a.Body, "{{") || strings.Contains(a.Body, "}}") {
			t.Errorf("%s keeps template syntax", a.Name)
		}
		if strings.ContainsAny(a.Description, "\n") || a.Description == "" {
			t.Errorf("%s description must be one line", a.Name)
		}
		for _, m := range unshipped {
			if strings.Contains(a.Body, m) {
				t.Errorf("%s references unshipped mechanism %q", a.Name, m)
			}
		}
		assertEachRuleOnce(t, a.Name, a.Body)
	}
}
