package pi

import (
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/content"
)

func TestEachAgentHasOnlyTheToolsOfItsRole(t *testing.T) {
	dir := t.TempDir()
	a := Adapter{Dir: dir}
	state, err := content.Desired(content.DefaultThresholds, a.Features())
	if err != nil {
		t.Fatal(err)
	}
	out, err := a.Render(state, "/opt/bin/bushi")
	if err != nil {
		t.Fatal(err)
	}
	var agents map[string]struct {
		Description, Prompt string
		Tools               []string
		Skills              bool
		MaxTurns            int
	}
	for _, d := range out {
		if d.File == filepath.Join(dir, "bushi", "package", "agents.json") {
			if err := json.Unmarshal(d.Content, &agents); err != nil {
				t.Fatal(err)
			}
		}
	}
	reads := []string{"read", "grep", "find", "ls", "bash"}
	want := map[string][]string{"bushi-explorer": reads, "bushi-verifier": reads, "bushi-writer": append(slices.Clone(reads), "edit", "write")}
	if len(agents) != len(want) {
		t.Errorf("agents = %v", agents)
	}
	for name, tools := range want {
		got := agents[name]
		if !slices.Equal(got.Tools, tools) || got.Skills != (name == "bushi-writer") || (got.MaxTurns > 0) != (name == "bushi-explorer") {
			t.Errorf("%s: tools %v, skills %v, turns %d", name, got.Tools, got.Skills, got.MaxTurns)
		}
		if got.Description != content.AgentRole(name) || !strings.HasPrefix(got.Prompt, "You are "+name) {
			t.Errorf("%s: %q, %.40q", name, got.Description, got.Prompt)
		}
		// An agent has no documentation server, and it does have the tool that reads a skill.
		for _, wrong := range []string{"context7", "you have no read tool"} {
			if strings.Contains(got.Prompt, wrong) {
				t.Errorf("%s is told %q", name, wrong)
			}
		}
	}
}
