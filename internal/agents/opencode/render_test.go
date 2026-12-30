package opencode

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/manifest"
	"github.com/pavp/bushi/internal/plan"
)

func desiredState(t *testing.T, f content.Features) content.DesiredState {
	t.Helper()
	state, err := content.Desired(content.DefaultThresholds, f)
	if err != nil {
		t.Fatal(err)
	}
	return state
}

func render(t *testing.T, state content.DesiredState) []plan.Desired {
	t.Helper()
	got, err := Adapter{Dir: "/cfg"}.Render(state, "/opt/bin/bushi")
	if err != nil {
		t.Fatal(err)
	}
	if len(got) == 0 {
		t.Fatal("Render returned no files")
	}
	return got
}

func instructions(t *testing.T, got []plan.Desired) string {
	t.Helper()
	path := filepath.Join("/cfg", "plugins", "bushi", "instructions.md")
	i := slices.IndexFunc(got, func(d plan.Desired) bool { return d.File == path })
	if i < 0 {
		t.Fatalf("Render returned no %s", path)
	}
	return string(got[i].Content)
}

func TestRenderWritesThePluginEveryAgentAndEverySkillFile(t *testing.T) {
	state := desiredState(t, Adapter{}.Features())
	want := map[string]string{
		filepath.Join("/cfg", "plugins", "bushi", "instructions.md"): "instructions",
		filepath.Join("/cfg", "plugins", "bushi", "settings.json"):   "plugin.settings",
		filepath.Join("/cfg", "plugins", "bushi", "index.js"):        "plugin",
		filepath.Join("/cfg", "plugins", "bushi", "tui.js"):          "plugin.tui",
	}
	for _, a := range state.Agents {
		want[filepath.Join("/cfg", "agents", a.Name+".md")] = "agent." + a.Name
	}
	for _, s := range state.Skills {
		for _, f := range s.Files {
			want[filepath.Join("/cfg", "skills", s.Name, filepath.FromSlash(f.Path))] = "skill." + s.Name + "/" + f.Path
		}
	}
	got := map[string]string{}
	for _, d := range render(t, state) {
		got[d.File] = d.ID
		if d.Kind != manifest.KindFile || len(d.JSONPath) != 0 {
			t.Errorf("%s is not a whole file: %+v", d.ID, d.Entry)
		}
		if d.Hash != manifest.HashBytes(d.Content) {
			t.Errorf("%s records a hash that is not its content's", d.ID)
		}
	}
	for path, id := range want {
		if got[path] != id {
			t.Errorf("%s has id %q, want %q", path, got[path], id)
		}
	}
	if len(got) != len(want) {
		t.Errorf("rendered %d files, want %d", len(got), len(want))
	}
}

func TestRenderKeepsSkillContentUnchanged(t *testing.T) {
	state := desiredState(t, Adapter{}.Features())
	content := map[string]string{}
	for _, d := range render(t, state) {
		content[d.ID] = string(d.Content)
	}
	for _, s := range state.Skills {
		for _, f := range s.Files {
			if content["skill."+s.Name+"/"+f.Path] != f.Content {
				t.Errorf("%s/%s differs from the desired content", s.Name, f.Path)
			}
		}
	}
}

func TestTheInstructionsEndWithWhatIsDifferentOnOpenCode(t *testing.T) {
	state := desiredState(t, Adapter{}.Features())
	block, ok := strings.CutPrefix(instructions(t, render(t, state)), state.OutputStyle)
	if !ok {
		t.Fatal("the instructions do not start with the shared ones")
	}
	if !strings.HasPrefix(block, "\n## On OpenCode\n") {
		t.Errorf("the added block starts with %q", block[:min(len(block), 40)])
	}
	for _, want := range []string{
		"`OPENCODE_CONFIG_DIR`",
		"always run in the background",
		"call subagent again with its sessionID",
		"reaches you only when the running call ends",
		"over 30 seconds",
		"`background: true` and no `timeout`",
		"Never put a commit in it",
	} {
		if !strings.Contains(block, want) {
			t.Errorf("the block does not say %q", want)
		}
	}
	for _, gone := range []string{"Task document format", "Plan approval", "Context zones", "Verification record", "do not run on OpenCode yet"} {
		if strings.Contains(block, gone) {
			t.Errorf("the block still asks for %q, which Bushi does", gone)
		}
	}
}

func TestTheInstructionsLeaveTheTaskDocumentRulesToTheHooks(t *testing.T) {
	rules, err := content.TaskDocumentRules()
	if err != nil {
		t.Fatal(err)
	}
	if got := instructions(t, render(t, desiredState(t, Adapter{}.Features()))); strings.Contains(got, rules) || !strings.Contains(got, "Bushi sends the rules for keeping the document") {
		t.Error("the instructions carry the rules, or do not say that Bushi sends them")
	}
}

func TestRenderNamesNoClaudeCodeTool(t *testing.T) {
	for _, d := range render(t, desiredState(t, Adapter{}.Features())) {
		for _, claude := range []string{"Claude Code", "Agent tool", "Skill tool", "Bash", "AskUserQuestion", "Edit, Write", "general-purpose"} {
			if strings.Contains(string(d.Content), claude) {
				t.Errorf("%s names %q", d.ID, claude)
			}
		}
	}
}

func TestRenderWithoutContext7NamesItNowhere(t *testing.T) {
	names := func(f content.Features) bool {
		return slices.ContainsFunc(render(t, desiredState(t, f)), func(d plan.Desired) bool {
			return strings.Contains(strings.ToLower(string(d.Content)), "context7")
		})
	}
	f := Adapter{}.Features()
	if !names(f) {
		t.Error("with Context7 on, no file names it")
	}
	f.NoDocsLookup = true
	if names(f) {
		t.Error("with Context7 off, a file still names it")
	}
}

// OpenCode loads the plugin again only when index.js changes.
func TestThePluginFileChangesWithTheFilesItReads(t *testing.T) {
	indexOf := func(state content.DesiredState, bushi string) string {
		got, err := Adapter{Dir: "/cfg"}.Render(state, bushi)
		if err != nil {
			t.Fatal(err)
		}
		i := slices.IndexFunc(got, func(d plan.Desired) bool { return d.ID == "plugin" })
		return string(got[i].Content)
	}
	state := desiredState(t, Adapter{}.Features())
	first := indexOf(state, "/opt/bin/bushi")
	if again := indexOf(state, "/opt/bin/bushi"); again != first {
		t.Error("the plugin file differs between two renders of one state")
	}
	if indexOf(state, "/usr/bin/bushi") == first {
		t.Error("new settings leave the plugin file as it was")
	}
	state.OutputStyle += "one more rule\n"
	if indexOf(state, "/opt/bin/bushi") == first {
		t.Error("new instructions leave the plugin file as it was")
	}
}

// A running OpenCode loads the plugin as soon as index.js changes, so what it reads must be there by then.
func TestThePluginIsWrittenAfterTheFilesItReads(t *testing.T) {
	got := render(t, desiredState(t, Adapter{}.Features()))
	at := func(id string) int { return slices.IndexFunc(got, func(d plan.Desired) bool { return d.ID == id }) }
	if at("instructions") < 0 || at("plugin.settings") < 0 || at("plugin") < max(at("instructions"), at("plugin.settings")) {
		t.Errorf("index.js is file %d, its instructions %d and its settings %d", at("plugin"), at("instructions"), at("plugin.settings"))
	}
}
