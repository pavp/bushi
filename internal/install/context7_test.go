package install

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/config"
	"github.com/pavp/bushi/internal/jsonedit"
	"github.com/pavp/bushi/internal/manifest"
)

const context7Entry = `{"type":"http","url":"https://mcp.context7.com/mcp"}`

func context7Setup(t *testing.T) (Options, string) {
	t.Helper()
	opts := setup(t)
	path := filepath.Join(opts.Adapter.ConfigDir(), ".claude.json")
	if err := os.WriteFile(path, []byte(fixtureClaudeJSON), 0o600); err != nil {
		t.Fatal(err)
	}
	return opts, path
}

func context7(t *testing.T, path string) (string, bool) {
	t.Helper()
	v, ok, err := jsonedit.Get(read(t, path), []string{"mcpServers", "context7"})
	if err != nil {
		t.Fatal(err)
	}
	return string(v), ok
}

func owns(t *testing.T, opts Options, id string) bool {
	t.Helper()
	m, err := manifest.Load(opts.Adapter.ConfigDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range m.Artifacts {
		if e.ID == id {
			return true
		}
	}
	return false
}

func TestInstallAddsContext7AndUninstallRestoresClaudeJSON(t *testing.T) {
	t.Parallel()
	opts, path := context7Setup(t)
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if v, ok := context7(t, path); !ok || compactJSON(t, v) != context7Entry {
		t.Fatalf("context7 = %s (present %v)", v, ok)
	}
	if v, _, _ := jsonedit.Get(read(t, path), []string{"mcpServers", "theirs"}); !strings.Contains(string(v), "stdio") {
		t.Errorf("the user's server changed: %s", v)
	}
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if got := read(t, path); string(got) != fixtureClaudeJSON {
		t.Errorf(".claude.json after uninstall:\n%s", got)
	}
}

func TestForeignContext7EntryOfAnyShapeIsNeverTouched(t *testing.T) {
	t.Parallel()
	for _, entry := range []string{
		`{"type":"stdio","command":"npx","args":["-y","@upstash/context7-mcp"]}`,
		context7Entry,
	} {
		opts, path := context7Setup(t)
		editSettings(t, path, jsonedit.SetOp([]string{"mcpServers", "context7"}, []byte(entry)))
		before := read(t, path)
		if err := Install(opts); err != nil {
			t.Fatal(err)
		}
		if owns(t, opts, "claude.mcpServers.context7") {
			t.Errorf("claimed a foreign entry %s", entry)
		}
		if err := Uninstall(opts); err != nil {
			t.Fatal(err)
		}
		if after := read(t, path); !bytes.Equal(before, after) {
			t.Errorf("foreign entry %s changed:\n%s", entry, after)
		}
	}
}

func TestUninstallKeepsAContext7EntryTheUserModified(t *testing.T) {
	t.Parallel()
	opts, path := context7Setup(t)
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	keyed := `{"type":"http","url":"https://mcp.context7.com/mcp","headers":{"CONTEXT7_API_KEY":"k"}}`
	editSettings(t, path, jsonedit.SetOp([]string{"mcpServers", "context7"}, []byte(keyed)))
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if v, ok := context7(t, path); !ok || !strings.Contains(v, "CONTEXT7_API_KEY") {
		t.Errorf("modified entry not kept: %s", v)
	}
}

func TestNoContext7PersistsTheOptOutAndRemovesBushisEntry(t *testing.T) {
	t.Parallel()
	opts, path := context7Setup(t)
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	opts.NoContext7 = true
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if v, ok := context7(t, path); ok {
		t.Errorf("entry still present after --no-context7: %s", v)
	}
	cfg, err := config.Load(opts.Adapter.ConfigDir())
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.OptedOut(config.OptOutContext7) {
		t.Error("opt-out not persisted")
	}
	opts.NoContext7 = false
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if _, ok := context7(t, path); ok {
		t.Error("a later run without the flag re-added context7")
	}
}

func TestNoContext7DryRunPersistsNothing(t *testing.T) {
	t.Parallel()
	opts, _ := context7Setup(t)
	opts.NoContext7, opts.DryRun = true, true
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(config.Path(opts.Adapter.ConfigDir())); !os.IsNotExist(err) {
		t.Errorf("dry run wrote the config: %v", err)
	}
}

func TestOptingOutLeavesAModifiedEntryAndForgetsIt(t *testing.T) {
	t.Parallel()
	opts, path := context7Setup(t)
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	keyed := `{"type":"http","url":"https://mcp.context7.com/mcp","headers":{"CONTEXT7_API_KEY":"k"}}`
	editSettings(t, path, jsonedit.SetOp([]string{"mcpServers", "context7"}, []byte(keyed)))
	opts.NoContext7 = true
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if v, ok := context7(t, path); !ok || !strings.Contains(v, "CONTEXT7_API_KEY") {
		t.Errorf("modified entry removed on opt-out: %s", v)
	}
	if owns(t, opts, "claude.mcpServers.context7") {
		t.Error("manifest still records the modified entry after opt-out")
	}
}

func compactJSON(t *testing.T, s string) string {
	t.Helper()
	var b bytes.Buffer
	if err := json.Compact(&b, []byte(s)); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestOptingOutDeletesTheClaudeJSONBushiCreated(t *testing.T) {
	t.Parallel()
	opts := setup(t)
	path := filepath.Join(opts.Adapter.ConfigDir(), ".claude.json")
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	opts.NoContext7 = true
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf(".claude.json left behind after opt-out: %s", read(t, path))
	}
}

func TestOptingOutPrunesOnlyTheContainerBushiCreated(t *testing.T) {
	t.Parallel()
	opts := setup(t)
	path := filepath.Join(opts.Adapter.ConfigDir(), ".claude.json")
	if err := os.WriteFile(path, []byte("{\"numStartups\": 3}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	opts.NoContext7 = true
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if got := string(read(t, path)); got != "{\"numStartups\": 3}\n" {
		t.Errorf(".claude.json after opt-out:\n%s", got)
	}
}
