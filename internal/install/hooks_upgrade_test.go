package install

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/plan"
)

// olderAdapter renders what RenderVersion 3 did: no size, backstop or Stop hook entries.
type olderAdapter struct{ Adapter }

var m7Hooks = []string{"settings.hooks.PostToolUse.Bash", "settings.hooks.PostToolBatch", "settings.hooks.Stop"}

func (a olderAdapter) RenderVersion() int { return 3 }
func (a olderAdapter) Render(state content.DesiredState, bushiPath string) ([]plan.Desired, error) {
	all, err := a.Adapter.Render(state, bushiPath)
	return slices.DeleteFunc(all, func(d plan.Desired) bool { return slices.Contains(m7Hooks, d.ID) }), err
}

const userHooks = `{"hooks":{"Stop":[{"hooks":[{"type":"command","command":"/u/my-stop","timeout":3}]}],"PostToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"/u/audit"}]}]}}
`

func hookCommands(t *testing.T, dir, event string) []string {
	t.Helper()
	var s struct {
		Hooks map[string][]struct {
			Hooks []struct {
				Command string `json:"command"`
				If      string `json:"if"`
			} `json:"hooks"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(read(t, filepath.Join(dir, "settings.json")), &s); err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range s.Hooks[event] {
		for _, h := range e.Hooks {
			out = append(out, strings.TrimSpace(h.Command+" "+h.If))
		}
	}
	return out
}

func TestUpgradeAndDowngradeOfTheM7HooksKeepUserHooks(t *testing.T) {
	t.Parallel()
	opts := setup(t)
	dir := opts.Adapter.ConfigDir()
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(userHooks), 0o644); err != nil {
		t.Fatal(err)
	}
	older := opts
	older.Adapter = olderAdapter{opts.Adapter}
	for _, o := range []Options{older, opts, opts} {
		if err := Install(o); err != nil {
			t.Fatal(err)
		}
	}
	want := map[string][]string{
		"Stop":          {"/u/my-stop", "/opt/bin/bushi hook stop"},
		"PostToolBatch": {"/opt/bin/bushi hook post-tool-batch"},
		"PostToolUse":   {"/u/audit", "/opt/bin/bushi hook post-tool-use", "/opt/bin/bushi hook post-tool-use-worktree", "/opt/bin/bushi hook post-tool-use-bash"},
		"SubagentStop":  {"/opt/bin/bushi hook subagent-stop"},
	}
	for event, cmds := range want {
		if got := hookCommands(t, dir, event); !slices.Equal(got, cmds) {
			t.Errorf("after upgrade %s = %q, want %q", event, got, cmds)
		}
	}
	if err := Install(older); err != nil {
		t.Fatal(err)
	}
	if got := hookCommands(t, dir, "Stop"); !slices.Equal(got, []string{"/u/my-stop"}) {
		t.Errorf("after downgrade Stop = %q", got)
	}
	if got := hookCommands(t, dir, "PostToolBatch"); len(got) != 0 {
		t.Errorf("after downgrade PostToolBatch = %q", got)
	}
	if err := Uninstall(older); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(dir, "settings.json")); !bytes.Equal(got, []byte(userHooks)) {
		t.Errorf("uninstall did not restore the seeded settings:\n%s", got)
	}
}

// launchGuardlessAdapter renders what RenderVersion 7 did: no PreToolUse Agent entry.
type launchGuardlessAdapter struct{ Adapter }

func (a launchGuardlessAdapter) RenderVersion() int { return 7 }
func (a launchGuardlessAdapter) Render(state content.DesiredState, bushiPath string) ([]plan.Desired, error) {
	all, err := a.Adapter.Render(state, bushiPath)
	return slices.DeleteFunc(all, func(d plan.Desired) bool { return d.ID == "settings.hooks.PreToolUse.Agent" }), err
}

func TestUpgradeAndDowngradeOfTheLaunchGuardKeepAUserAgentHook(t *testing.T) {
	t.Parallel()
	opts := setup(t)
	dir := opts.Adapter.ConfigDir()
	seed := []byte(`{"hooks":{"PreToolUse":[{"matcher":"Agent","hooks":[{"type":"command","command":"/u/agent-audit"}]}]}}
`)
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), seed, 0o644); err != nil {
		t.Fatal(err)
	}
	older := opts
	older.Adapter = launchGuardlessAdapter{opts.Adapter}
	guard := "/opt/bin/bushi hook pre-tool-use-agent"
	for _, o := range []Options{older, opts, opts} {
		if err := Install(o); err != nil {
			t.Fatal(err)
		}
	}
	if got := hookCommands(t, dir, "PreToolUse"); !slices.Contains(got, "/u/agent-audit") || !slices.Contains(got, guard) {
		t.Errorf("after upgrade PreToolUse = %q; want the user hook and %q", got, guard)
	}
	if err := Install(older); err != nil {
		t.Fatal(err)
	}
	if got := hookCommands(t, dir, "PreToolUse"); !slices.Contains(got, "/u/agent-audit") || slices.Contains(got, guard) {
		t.Errorf("after downgrade PreToolUse = %q; want the user hook without the launch guard", got)
	}
	if err := Uninstall(older); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(dir, "settings.json")); !bytes.Equal(got, seed) {
		t.Errorf("uninstall did not restore the seeded settings:\n%s", got)
	}
}

func TestAHandEditedStopHookIsKept(t *testing.T) {
	t.Parallel()
	opts := setup(t)
	dir := opts.Adapter.ConfigDir()
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "settings.json")
	edited := strings.Replace(string(read(t, path)), `"command": "/opt/bin/bushi hook stop",
            "timeout": 5`, `"command": "/opt/bin/bushi hook stop",
            "timeout": 42`, 1)
	if !strings.Contains(edited, `"timeout": 42`) {
		t.Fatalf("could not edit the Stop entry:\n%s", read(t, path))
	}
	if err := os.WriteFile(path, []byte(edited), 0o644); err != nil {
		t.Fatal(err)
	}
	out := &bytes.Buffer{}
	opts.Out = out
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "modified") || !strings.Contains(string(read(t, path)), `"timeout": 42`) {
		t.Errorf("reinstall overwrote the edited Stop entry:\n%s", out)
	}
	out.Reset()
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if got := hookCommands(t, dir, "Stop"); !slices.Equal(got, []string{"/opt/bin/bushi hook stop"}) || !strings.Contains(out.String(), "keep") {
		t.Errorf("uninstall: Stop = %q\n%s", got, out)
	}
}
