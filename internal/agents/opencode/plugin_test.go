package opencode

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/plan"
)

func TestThePlugin(t *testing.T) {
	if out, err := exec.Command("node", "--version").Output(); err != nil {
		if os.Getenv("CI") != "" {
			t.Fatalf("node is needed: %q, %v", out, err)
		}
		t.Skipf("node is needed: %q, %v", out, err)
	}
	// Reading the files makes them inputs of Go's test cache, which does not see what node reads.
	for _, name := range []string{"plugin/index.js", "plugin/index.test.mjs", "plugin/tui.js", "plugin/tui.test.mjs"} {
		if _, err := os.ReadFile(name); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command("node", "--test", "--test-reporter=tap", "plugin/index.test.mjs", "plugin/tui.test.mjs")
	cmd.Env = append(os.Environ(), "TMPDIR="+t.TempDir())
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Errorf("%v\n%s", err, out)
	}
}

func renderedSettings(t *testing.T, f content.Features) map[string]any {
	t.Helper()
	got := render(t, desiredState(t, f))
	at := func(name string) []byte {
		i := slices.IndexFunc(got, func(d plan.Desired) bool { return d.File == filepath.Join("/cfg", "plugins", "bushi", name) })
		if i < 0 {
			t.Fatalf("Render wrote no plugin file %s", name)
		}
		return got[i].Content
	}
	if !strings.HasPrefix(string(at("index.js")), plugin) {
		t.Error("the installed plugin differs from the one Bushi ships")
	}
	if string(at("tui.js")) != tuiPlugin {
		t.Error("the installed TUI plugin differs from the one Bushi ships")
	}
	var settings map[string]any
	if err := json.Unmarshal(at("settings.json"), &settings); err != nil {
		t.Fatal(err)
	}
	return settings
}

func TestRenderTellsThePluginWhatItCannotFindOut(t *testing.T) {
	f := Adapter{}.Features()
	server := content.DocsServer()
	docs, _ := renderedSettings(t, f)["docs"].(map[string]any)
	if docs["name"] != server.Name || docs["url"] != server.URL {
		t.Errorf("docs = %v, want %+v", docs, server)
	}
	if settings := renderedSettings(t, f); settings["bin"] != "/opt/bin/bushi" || settings["configDir"] != "/cfg" {
		t.Errorf("settings = %v, want the installed bushi and the config directory", settings)
	}
	f.NoDocsLookup = true
	if docs, ok := renderedSettings(t, f)["docs"]; ok {
		t.Errorf("docs = %v with the documentation server turned off", docs)
	}
}
