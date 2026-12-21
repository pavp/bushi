package pi

import (
	"encoding/json"
	"path/filepath"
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
			Skills []string `json:"skills"`
		} `json:"pi"`
	}
	if err := json.Unmarshal([]byte(files[filepath.Join(pkg, "package.json")]), &manifestJSON); err != nil {
		t.Fatalf("package.json: %v", err)
	}
	if manifestJSON.Name != "bushi" || len(manifestJSON.Pi.Skills) != 1 || manifestJSON.Pi.Skills[0] != "./skills" {
		t.Errorf("package.json = %+v, want name bushi with skills ./skills", manifestJSON)
	}
	if files[filepath.Join(pkg, "skills", "bushi-x", "SKILL.md")] == "" || files[filepath.Join(pkg, "skills", "bushi-x", "references", "a.md")] != "a" {
		t.Errorf("skill files missing: %v", files)
	}
}
