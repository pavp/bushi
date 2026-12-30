package install

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/agents/claude"
	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/jsonedit"
	"github.com/pavp/bushi/internal/manifest"
)

const fixtureSettings = `{
  "theme": "auto",
  "outputStyle": "Neutral",
  "permissions": {
    "allow": ["Bash(ls)"]
  }
}
`

func setup(t *testing.T) Options {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(fixtureSettings), 0o644); err != nil {
		t.Fatal(err)
	}
	return Options{Adapter: claude.Adapter{Root: claude.Root{Dir: dir, ClaudeJSON: filepath.Join(dir, ".claude.json")}}, BushiPath: "/opt/bin/bushi", Out: &bytes.Buffer{}}
}

var wantIDs = []string{
	"agent.bushi-explorer",
	"agent.bushi-review-lens",
	"agent.bushi-reviewer",
	"agent.bushi-verifier",
	"agent.bushi-writer",
	"claude.mcpServers.context7",
	"output-style",
	"settings.attribution",
	"settings.hooks.PostToolBatch",
	"settings.hooks.PostToolUse",
	"settings.hooks.PostToolUse.Bash",
	"settings.hooks.PostToolUse.EnterWorktree",
	"settings.hooks.PreCompact",
	"settings.hooks.PreToolUse.Agent",
	"settings.hooks.PreToolUse.Bash",
	"settings.hooks.PreToolUse.Edit",
	"settings.hooks.SessionStart",
	"settings.hooks.Stop",
	"settings.hooks.SubagentStart",
	"settings.hooks.SubagentStop",
	"settings.hooks.UserPromptSubmit",
	"settings.outputStyle",
	"settings.permissions.defaultMode",
	"skill.bushi-browser-safety/SKILL.md",
	"skill.bushi-browser-safety/references/resource-limits.md",
	"skill.bushi-evidence/SKILL.md",
	"skill.bushi-evidence/references/capture-web.md",
	"skill.bushi-evidence/references/media-by-type.md",
	"skill.bushi-evidence/references/placement.md",
	"skill.bushi-evidence/references/same.md",
	"skill.bushi-evidence/references/walking.md",
	"skill.bushi-evidence/scripts/capture-web.mjs",
	"skill.bushi-evidence/scripts/same-compare.sh",
	"skill.bushi-evidence/scripts/same-pixels.mjs",
	"skill.bushi-pr-description/SKILL.md",
	"skill.bushi-pr-description/assets/pr-template.md",
	"skill.bushi-slice-diff/SKILL.md",
	"skill.bushi-slice-diff/references/slicing-details.md",
	"skill.bushi-slice-plan/SKILL.md",
	"skill.bushi-slice-plan/references/placement.md",
	"skill.bushi-ui/SKILL.md",
	"skill.bushi-review/SKILL.md",
	"skill.bushi-review/references/coordinate.md",
	"skill.bushi-review/references/dispatch.md",
	"skill.bushi-review/references/finding-shape.md",
	"skill.bushi-review/references/output-contract.md",
	"skill.bushi-review/references/refute.md",
	"skill.bushi-review/references/review-architecture.md",
	"skill.bushi-review/references/review-readability.md",
	"skill.bushi-review/references/review-reliability.md",
	"skill.bushi-review/references/review-resilience.md",
	"skill.bushi-review/references/review-risk.md",
	"skill.bushi-review/references/review-spec.md",
	"skill.bushi-work-unit-commits/SKILL.md",
}

func init() {
	deny := content.BaseDeny()
	for _, c := range deny.Commands {
		wantIDs = append(wantIDs, "settings.permissions.deny.Bash("+c+")")
	}
	for _, p := range deny.Paths {
		wantIDs = append(wantIDs, "settings.permissions.deny.Read("+p+")", "settings.permissions.deny.Edit("+p+")")
	}
	sort.Strings(wantIDs)
}

func read(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestInstallWritesArtifactsAndRecordsThem(t *testing.T) {
	t.Parallel()
	opts := setup(t)
	if err := Install(opts); err != nil {
		t.Fatalf("Install: %v", err)
	}
	dir := opts.Adapter.ConfigDir()
	for _, f := range []string{"output-styles/bushi.md", "agents/bushi-writer.md", "agents/bushi-explorer.md", "agents/bushi-verifier.md", "agents/bushi-reviewer.md", "agents/bushi-review-lens.md", "skills/bushi-slice-plan/SKILL.md", "skills/bushi-slice-diff/references/slicing-details.md", "skills/bushi-work-unit-commits/SKILL.md"} {
		if _, err := os.Stat(filepath.Join(dir, f)); err != nil {
			t.Errorf("%s not written: %v", f, err)
		}
	}
	settings := read(t, filepath.Join(dir, "settings.json"))
	if v, _, _ := jsonedit.Get(settings, []string{"outputStyle"}); string(v) != `"Bushi"` {
		t.Errorf("outputStyle = %s", v)
	}
	if !bytes.Contains(settings, []byte(`"/opt/bin/bushi hook session-start"`)) {
		t.Error("SessionStart hook missing")
	}
	post, _, _ := jsonedit.Get(settings, []string{"hooks", "PostToolUse"})
	if !bytes.Contains(post, []byte(`"matcher": "Edit|Write|NotebookEdit"`)) || !bytes.Contains(post, []byte(`"/opt/bin/bushi hook post-tool-use"`)) || !bytes.Contains(post, []byte(`"timeout": 5`)) {
		t.Errorf("PostToolUse hook = %s", post)
	}
	if start, _, _ := jsonedit.Get(settings, []string{"hooks", "SessionStart"}); !bytes.Contains(start, []byte(`"timeout": 10`)) {
		t.Errorf("SessionStart hook = %s", start)
	}
	if !bytes.HasPrefix(settings, []byte("{\n  \"theme\": \"auto\",\n")) || !bytes.Contains(settings, []byte("\"allow\": [\"Bash(ls)\"]")) {
		t.Errorf("unrelated bytes changed:\n%s", settings)
	}
	m, err := manifest.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if m.Pending != nil || m.Runtime != "claude-code" {
		t.Fatalf("manifest = %+v", m)
	}
	var ids []string
	for _, e := range m.Artifacts {
		ids = append(ids, e.ID)
	}
	sort.Strings(ids)
	if strings.Join(ids, ",") != strings.Join(wantIDs, ",") {
		t.Fatalf("manifest artifacts = %v, want %v", ids, wantIDs)
	}
	for _, e := range m.Artifacts {
		if e.ID == "settings.outputStyle" && (e.Previous == nil || string(e.Previous.Value) != `"Neutral"`) {
			t.Errorf("previous outputStyle not recorded: %+v", e.Previous)
		}
	}
}

func TestInstallTwiceIsUnchanged(t *testing.T) {
	t.Parallel()
	opts := setup(t)
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	before := read(t, filepath.Join(opts.Adapter.ConfigDir(), "settings.json"))
	out := &bytes.Buffer{}
	opts.Out = out
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if after := read(t, filepath.Join(opts.Adapter.ConfigDir(), "settings.json")); !bytes.Equal(before, after) {
		t.Errorf("second install changed settings.json:\n%s", after)
	}
	if strings.Count(out.String(), "unchanged") != len(wantIDs) {
		t.Errorf("second run report:\n%s", out)
	}
}

func TestDryRunPrintsPlanAndWritesNothing(t *testing.T) {
	t.Parallel()
	opts := setup(t)
	out := &bytes.Buffer{}
	opts.Out, opts.DryRun = out, true
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(opts.Adapter.ConfigDir(), "settings.json")); string(got) != fixtureSettings {
		t.Error("dry run changed settings.json")
	}
	if _, err := os.Stat(filepath.Join(opts.Adapter.ConfigDir(), "bushi")); !errors.Is(err, os.ErrNotExist) {
		t.Error("dry run created Bushi's directory")
	}
	for _, want := range []string{"create", "output-style", "overwrite", "settings.outputStyle"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("plan lacks %q:\n%s", want, out)
		}
	}
}

func TestUserModifiedArtifactIsSkippedAndKept(t *testing.T) {
	t.Parallel()
	opts := setup(t)
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	agent := filepath.Join(opts.Adapter.ConfigDir(), "agents", "bushi-explorer.md")
	os.WriteFile(agent, []byte("my edit"), 0o644)
	out := &bytes.Buffer{}
	opts.Out = out
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if string(read(t, agent)) != "my edit" {
		t.Error("user edit overwritten")
	}
	if !strings.Contains(out.String(), "modified") {
		t.Errorf("report does not mention the modified artifact:\n%s", out)
	}
}

func TestMalformedSettingsFailsBeforeAnyWrite(t *testing.T) {
	t.Parallel()
	opts := setup(t)
	os.WriteFile(filepath.Join(opts.Adapter.ConfigDir(), "settings.json"), []byte(`{"theme":`), 0o644)
	if err := Install(opts); !errors.Is(err, jsonedit.ErrMalformed) {
		t.Fatalf("err = %v, want ErrMalformed", err)
	}
	for _, d := range []string{"output-styles", "bushi"} {
		if _, err := os.Stat(filepath.Join(opts.Adapter.ConfigDir(), d)); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s/ left behind although settings.json is malformed", d)
		}
	}
}

func TestConcurrentInstallIsRefused(t *testing.T) {
	t.Parallel()
	opts := setup(t)
	release, _, _, err := lock(opts.Adapter.ConfigDir())
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	if err := Install(opts); !errors.Is(err, ErrLocked) {
		t.Errorf("err = %v, want ErrLocked", err)
	}
}

func TestInstallConvergesTheUntimedSessionStartHook(t *testing.T) {
	t.Parallel()
	opts := setup(t)
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	dir := opts.Adapter.ConfigDir()
	settingsPath := filepath.Join(dir, "settings.json")
	old := []byte(`{"hooks":[{"type":"command","command":"/opt/bin/bushi hook session-start"}]}`)
	updated, err := jsonedit.Apply(read(t, settingsPath), []jsonedit.Op{jsonedit.SetOp([]string{"hooks", "SessionStart"}, append(append([]byte("["), old...), ']'))})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settingsPath, updated, 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := manifest.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	hash, err := manifest.HashJSON(old)
	if err != nil {
		t.Fatal(err)
	}
	for i := range m.Artifacts {
		if m.Artifacts[i].ID == "settings.hooks.SessionStart" {
			m.Artifacts[i].Hash = hash
		}
	}
	if err := manifest.Save(dir, m); err != nil {
		t.Fatal(err)
	}
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	start, _, _ := jsonedit.Get(read(t, settingsPath), []string{"hooks", "SessionStart"})
	if bytes.Count(start, []byte("hook session-start")) != 1 || !bytes.Contains(start, []byte(`"timeout": 10`)) {
		t.Errorf("SessionStart after converging = %s", start)
	}
}

func TestUpgradeKeepsAHandEditedSessionStartHook(t *testing.T) {
	t.Parallel()
	opts := setup(t)
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	dir := opts.Adapter.ConfigDir()
	settingsPath := filepath.Join(dir, "settings.json")
	untimed := []byte(`{"hooks":[{"type":"command","command":"/opt/bin/bushi hook session-start"}]}`)
	edited := `[{"hooks":[{"type":"command","command":"/opt/bin/bushi hook session-start","timeout":30}]}]`
	updated, err := jsonedit.Apply(read(t, settingsPath), []jsonedit.Op{
		jsonedit.SetOp([]string{"hooks", "SessionStart"}, []byte(edited)),
		jsonedit.DeleteOp([]string{"hooks", "PostToolUse"}),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settingsPath, updated, 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := manifest.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	hash, err := manifest.HashJSON(untimed)
	if err != nil {
		t.Fatal(err)
	}
	var kept []manifest.Entry
	for _, e := range m.Artifacts {
		if e.ID == "settings.hooks.SessionStart" {
			e.Hash = hash
		}
		if e.ID != "settings.hooks.PostToolUse" {
			kept = append(kept, e)
		}
	}
	m.Artifacts = kept
	if err := manifest.Save(dir, m); err != nil {
		t.Fatal(err)
	}
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	settings := read(t, settingsPath)
	if start, _, _ := jsonedit.Get(settings, []string{"hooks", "SessionStart"}); !bytes.Contains(start, []byte(`"timeout": 30`)) {
		t.Errorf("the hand-edited SessionStart hook was overwritten: %s", start)
	}
	if post, _, _ := jsonedit.Get(settings, []string{"hooks", "PostToolUse"}); !bytes.Contains(post, []byte("hook post-tool-use")) {
		t.Errorf("PostToolUse hook not created: %s", post)
	}
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	settings = read(t, settingsPath)
	if start, _, _ := jsonedit.Get(settings, []string{"hooks", "SessionStart"}); !bytes.Contains(start, []byte(`"timeout": 30`)) {
		t.Errorf("uninstall removed the hand-edited SessionStart hook: %s", settings)
	}
	if bytes.Contains(settings, []byte("hook post-tool-use")) {
		t.Errorf("uninstall left the PostToolUse hook: %s", settings)
	}
}

func TestUninstallRestoresSettingsWithUserHooks(t *testing.T) {
	t.Parallel()
	opts := setup(t)
	settingsPath := filepath.Join(opts.Adapter.ConfigDir(), "settings.json")
	seeded, err := jsonedit.Apply([]byte(fixtureSettings), []jsonedit.Op{jsonedit.SetOp([]string{"hooks"}, []byte(`{"PostToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"mine"}]}],"SessionStart":[{"hooks":[{"type":"command","command":"also-mine"}]}]}`))})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(settingsPath, seeded, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if got := read(t, settingsPath); !bytes.Equal(got, seeded) {
		t.Errorf("settings.json after install and uninstall:\n%s\nwant:\n%s", got, seeded)
	}
}
