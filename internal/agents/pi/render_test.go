package pi

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/manifest"
)

func TestRenderWritesThePackageItsSkillsAndThenTheSettingsEntry(t *testing.T) {
	dir := t.TempDir()
	state := content.DesiredState{Skills: []content.Skill{{Name: "bushi-x", Files: []content.SkillFile{{Path: "SKILL.md", Content: "---\nname: bushi-x\n---\n"}, {Path: "references/a.md", Content: "a"}}}}}
	out, err := Adapter{Dir: dir}.Render(state, "/opt/bin/bushi")
	if err != nil {
		t.Fatal(err)
	}
	files := map[string]string{}
	for i, d := range out {
		if d.Kind == manifest.KindFile {
			files[d.File] = string(d.Content)
			continue
		}
		if i != len(out)-1 {
			t.Errorf("entry %s comes before a package file; settings must point only at files already written", d.ID)
		}
		if d.Kind != manifest.KindJSONElement || d.File != filepath.Join(dir, "settings.json") || len(d.JSONPath) != 1 || d.JSONPath[0] != "packages" || d.Match != PackageSource || string(d.Content) != `"bushi/package"` {
			t.Errorf("settings entry = %+v %s, want the packages element %q", d.Entry, d.Content, PackageSource)
		}
	}
	pkg := filepath.Join(dir, "bushi", "package")
	var manifestJSON struct {
		Name     string   `json:"name"`
		Keywords []string `json:"keywords"`
		Pi       struct {
			Extensions []string `json:"extensions"`
			Skills     []string `json:"skills"`
		} `json:"pi"`
	}
	if err := json.Unmarshal([]byte(files[filepath.Join(pkg, "package.json")]), &manifestJSON); err != nil {
		t.Fatalf("package.json: %v", err)
	}
	if manifestJSON.Name != "bushi" || len(manifestJSON.Pi.Skills) != 1 || manifestJSON.Pi.Skills[0] != "./skills" {
		t.Errorf("package.json = %+v, want name bushi with skills ./skills", manifestJSON)
	}
	if len(manifestJSON.Pi.Extensions) != 1 || manifestJSON.Pi.Extensions[0] != "./index.ts" || files[filepath.Join(pkg, "index.ts")] == "" {
		t.Errorf("package.json extensions = %v with index.ts %q, want ./index.ts on disk", manifestJSON.Pi.Extensions, files[filepath.Join(pkg, "index.ts")])
	}
	if files[filepath.Join(pkg, "jobs.ts")] == "" {
		t.Error("jobs.ts, which index.ts imports, is not in the package")
	}
	if got := files[filepath.Join(pkg, "bushi.json")]; got != "{\"bin\":\"/opt/bin/bushi\"}\n" {
		t.Errorf("bushi.json = %q, want the bushi that installed the package", got)
	}
	if files[filepath.Join(pkg, "skills", "bushi-x", "SKILL.md")] == "" || files[filepath.Join(pkg, "skills", "bushi-x", "references", "a.md")] != "a" {
		t.Errorf("skill files missing: %v", files)
	}
}

func TestThePackageCarriesTheInstructionsInPisWordsWithoutTheMemorySection(t *testing.T) {
	dir := t.TempDir()
	a := Adapter{Dir: dir}
	state, err := content.Desired(content.DefaultThresholds, a.Features())
	if err != nil {
		t.Fatal(err)
	}
	if !state.Memory {
		t.Error("leaving the Memory section out turned Engram off")
	}
	out, err := a.Render(state, "/opt/bin/bushi")
	if err != nil {
		t.Fatal(err)
	}
	var instructions string
	texts := map[string]string{}
	for _, d := range out {
		if d.Kind != manifest.KindFile {
			continue
		}
		texts[d.File] = string(d.Content)
		if d.File == filepath.Join(dir, "bushi", "package", "instructions.md") {
			instructions = string(d.Content)
		}
	}
	for _, want := range []string{"## Persona", "## Working instructions", "### Routing", "call the read tool with `bushi-evidence`"} {
		if !strings.Contains(instructions, want) {
			t.Errorf("instructions.md lacks %q", want)
		}
	}
	if strings.Contains(instructions, "### Memory") {
		t.Error("instructions.md carries Bushi's Memory section; Engram's own Pi setup teaches its protocol")
	}
	// The permission rules are the user's and in Claude Code's syntax; the model is not given them.
	delete(texts, permissionsPath(dir))
	for name, text := range texts {
		// Pi's own names, in the extension's code.
		text = strings.NewReplacer("createBashToolDefinition", "", "createLocalBashOperations", "").Replace(text)
		for _, claude := range []string{"Claude Code", "Agent tool", "Skill tool", "Bash", "AskUserQuestion", "Edit, Write"} {
			if strings.Contains(text, claude) {
				t.Errorf("%s names Claude Code's %q", name, claude)
			}
		}
	}
}

func TestContext7GoesToMcpJsonDeclaredDirectlyToTheModel(t *testing.T) {
	dir := t.TempDir()
	docs := content.DocsServer()
	out, err := Adapter{Dir: dir}.Render(content.DesiredState{DocsLookup: &docs}, "/opt/bin/bushi")
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, d := range out {
		if d.File != filepath.Join(dir, "mcp.json") {
			continue
		}
		found = true
		var server map[string]string
		if err := json.Unmarshal(d.Content, &server); err != nil {
			t.Fatal(err)
		}
		if d.Kind != manifest.KindJSON || strings.Join(d.JSONPath, ".") != "mcpServers.context7" || len(server) != 2 || server["url"] != docs.URL || server["exposure"] != "direct" {
			t.Errorf("context7 entry = %+v %s, want mcpServers.context7 with its url and direct exposure", d.Entry, d.Content)
		}
	}
	if !found {
		t.Error("no mcp.json entry for context7")
	}
	out, err = Adapter{Dir: dir}.Render(content.DesiredState{}, "/opt/bin/bushi")
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range out {
		if d.File == filepath.Join(dir, "mcp.json") {
			t.Errorf("opted out of context7, still renders %+v", d.Entry)
		}
	}
}
