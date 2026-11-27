package claude

import (
	"encoding/json"
	"flag"
	"os"
	"path/filepath"
	"testing"

	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/manifest"
)

var update = flag.Bool("update", false, "rewrite golden files")

func defaultState(t *testing.T) content.DesiredState {
	t.Helper()
	s, err := content.Desired(content.DefaultThresholds)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func TestRenderGolden(t *testing.T) {
	got, err := Render(Root{Dir: "/cfg", ClaudeJSON: "/cfg/.claude.json"}, defaultState(t), "/opt/bin/bushi")
	if err != nil {
		t.Fatal(err)
	}
	type view struct {
		ID, Kind, File, Match, Hash, OnForeign string
		JSONPath                               []string
		Content                                string
	}
	var views []view
	for _, d := range got {
		content := string(d.Content)
		if d.Kind == manifest.KindFile {
			content = ""
		}
		views = append(views, view{d.ID, string(d.Kind), d.File, d.Match, d.Hash, string(d.OnForeign), d.JSONPath, content})
	}
	data, _ := json.MarshalIndent(views, "", "  ")
	golden := filepath.Join("testdata", "render.golden")
	if *update {
		os.MkdirAll("testdata", 0o755)
		os.WriteFile(golden, data, 0o644)
	}
	want, err := os.ReadFile(golden)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != string(want) {
		t.Errorf("render differs from %s; run go test -update and review the diff\n%s", golden, data)
	}
}

func TestRenderOrdersOwnedFilesBeforeSettings(t *testing.T) {
	got, err := Render(Root{Dir: "/cfg"}, defaultState(t), "/opt/bin/bushi")
	if err != nil {
		t.Fatal(err)
	}
	seenJSON := false
	for _, d := range got {
		if d.Kind == manifest.KindFile && seenJSON {
			t.Errorf("file %s rendered after a settings entry", d.ID)
		}
		if d.Kind != manifest.KindFile {
			seenJSON = true
		}
	}
}

func TestRenderHashesMatchContent(t *testing.T) {
	got, _ := Render(Root{Dir: "/cfg"}, defaultState(t), "/opt/bin/bushi")
	for _, d := range got {
		want := manifest.HashBytes(d.Content)
		if d.Kind != manifest.KindFile {
			want, _ = manifest.HashJSON(d.Content)
		}
		if d.Hash != want {
			t.Errorf("%s: hash does not match its content", d.ID)
		}
	}
}

func TestRenderIsDeterministic(t *testing.T) {
	a, _ := Render(Root{Dir: "/cfg"}, defaultState(t), "/opt/bin/bushi")
	b, _ := Render(Root{Dir: "/cfg"}, defaultState(t), "/opt/bin/bushi")
	ja, _ := json.Marshal(a)
	jb, _ := json.Marshal(b)
	if string(ja) != string(jb) {
		t.Error("two renders differ")
	}
}
