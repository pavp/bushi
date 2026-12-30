package install

import (
	"bytes"
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/config"
	"github.com/pavp/bushi/internal/manifest"
)

func agentPath(opts Options, name string) string {
	return filepath.Join(opts.Adapter.ConfigDir(), "agents", name+".md")
}

func frontmatter(t *testing.T, path string) string {
	t.Helper()
	parts := strings.SplitN(string(read(t, path)), "---\n", 3)
	if len(parts) < 3 {
		t.Fatalf("%s has no frontmatter", path)
	}
	return parts[1]
}

func TestInstallPinsAnAgentModelFromConfig(t *testing.T) {
	t.Parallel()
	opts := setup(t)
	writeBushiConfig(t, opts.Adapter.ConfigDir(), `{"schema": 3, "agents": {"bushi-verifier": {"model": "opus", "effort": "high"}}}`)
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if fm := frontmatter(t, agentPath(opts, "bushi-verifier")); !strings.HasSuffix(fm, "model: opus\neffort: high\n") {
		t.Errorf("verifier frontmatter lacks the override:\n%s", fm)
	}
	if fm := frontmatter(t, agentPath(opts, "bushi-writer")); strings.Contains(fm, "model:") || strings.Contains(fm, "effort:") {
		t.Errorf("writer without an override pins a model:\n%s", fm)
	}
}

func TestInstallRejectsAPinnedModelWithoutEffortBeforeAnyWrite(t *testing.T) {
	t.Parallel()
	opts := setup(t)
	writeBushiConfig(t, opts.Adapter.ConfigDir(), `{"schema": 3, "agents": {"bushi-writer": {"model": "opus"}}}`)
	err := Install(opts)
	if err == nil || !strings.Contains(err.Error(), "bushi-writer") || !strings.Contains(err.Error(), "needs an effort") {
		t.Fatalf("Install err = %v, want the agent and the missing effort named", err)
	}
	if _, err := os.Stat(manifest.Path(opts.Adapter.ConfigDir())); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("manifest written despite the invalid override: %v", err)
	}
}

func TestInstallWarnsAndWritesAnUnknownModel(t *testing.T) {
	t.Parallel()
	opts := setup(t)
	out := &bytes.Buffer{}
	opts.Out = out
	writeBushiConfig(t, opts.Adapter.ConfigDir(), `{"schema": 3, "agents": {"bushi-explorer": {"model": "gateway-model", "effort": "low"}}}`)
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "warning: bushi-explorer: model \"gateway-model\" is not in the catalog") {
		t.Errorf("no catalog warning:\n%s", out)
	}
	if fm := frontmatter(t, agentPath(opts, "bushi-explorer")); !strings.Contains(fm, "model: gateway-model\n") {
		t.Errorf("unknown model not written:\n%s", fm)
	}
}

func TestAgentChangeAppliesThenSavesAndResets(t *testing.T) {
	t.Parallel()
	opts := setup(t)
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	opts.Agents = []AgentChange{{Name: "bushi-verifier", Override: config.AgentOverride{Model: "claude-opus-5-5", Effort: "max"}}}
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if fm := frontmatter(t, agentPath(opts, "bushi-verifier")); !strings.Contains(fm, "model: claude-opus-5-5\neffort: max\n") {
		t.Errorf("override not rendered:\n%s", fm)
	}
	cfg, err := config.Load(opts.Adapter.ConfigDir())
	if err != nil || cfg.Agents["bushi-verifier"] != opts.Agents[0].Override {
		t.Fatalf("saved config = %+v, err %v", cfg, err)
	}

	opts.Agents = []AgentChange{{Name: "bushi-verifier"}}
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if fm := frontmatter(t, agentPath(opts, "bushi-verifier")); strings.Contains(fm, "model:") {
		t.Errorf("reset left the model pinned:\n%s", fm)
	}
	cfg, err = config.Load(opts.Adapter.ConfigDir())
	if err != nil || len(cfg.Agents) != 0 {
		t.Errorf("reset config = %+v, err %v", cfg, err)
	}
}

func TestAgentChangeDryRunWritesNothing(t *testing.T) {
	t.Parallel()
	opts := setup(t)
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	before := read(t, agentPath(opts, "bushi-verifier"))
	out := &bytes.Buffer{}
	opts.Out, opts.DryRun = out, true
	opts.Agents = []AgentChange{{Name: "bushi-verifier", Override: config.AgentOverride{Effort: "low"}}}
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "agent.bushi-verifier") {
		t.Errorf("plan does not show the agent:\n%s", out)
	}
	if !bytes.Equal(read(t, agentPath(opts, "bushi-verifier")), before) {
		t.Error("dry run rewrote the agent")
	}
	if _, err := os.Stat(config.Path(opts.Adapter.ConfigDir())); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("dry run wrote the config: %v", err)
	}
}

func TestAgentChangeNeedsAnInstall(t *testing.T) {
	t.Parallel()
	opts := setup(t)
	opts.Agents = []AgentChange{{Name: "bushi-verifier", Override: config.AgentOverride{Effort: "low"}}}
	err := Install(opts)
	if err == nil || !strings.Contains(err.Error(), "bushi install") {
		t.Fatalf("err = %v, want a pointer to bushi install", err)
	}
	for _, p := range []string{manifest.Path(opts.Adapter.ConfigDir()), config.Path(opts.Adapter.ConfigDir()), agentPath(opts, "bushi-verifier")} {
		if _, err := os.Stat(p); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("%s written without a prior install", p)
		}
	}
}

func TestAgentChangeToAHandEditedAgentIsSavedButNotApplied(t *testing.T) {
	t.Parallel()
	opts := setup(t)
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(agentPath(opts, "bushi-verifier"), []byte("my edit"), 0o644)
	out := &bytes.Buffer{}
	opts.Out = out
	opts.Agents = []AgentChange{{Name: "bushi-verifier", Override: config.AgentOverride{Model: "haiku", Effort: "low"}}}
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if string(read(t, agentPath(opts, "bushi-verifier"))) != "my edit" {
		t.Error("hand edit overwritten")
	}
	if !strings.Contains(out.String(), "bushi-verifier override not applied") {
		t.Errorf("result does not say the override was not applied:\n%s", out)
	}
	if cfg, err := config.Load(opts.Adapter.ConfigDir()); err != nil || cfg.Agents["bushi-verifier"] != opts.Agents[0].Override {
		t.Errorf("override not saved: %+v, err %v", cfg, err)
	}
}

func TestInvalidAgentChangeKeepsTheConfig(t *testing.T) {
	t.Parallel()
	opts := setup(t)
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	opts.Agents = []AgentChange{{Name: "bushi-writer", Override: config.AgentOverride{Model: "sonnet"}}}
	if err := Install(opts); err == nil || !strings.Contains(err.Error(), "needs an effort") {
		t.Fatalf("err = %v, want the missing effort", err)
	}
	if _, err := os.Stat(config.Path(opts.Adapter.ConfigDir())); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("invalid change wrote the config: %v", err)
	}
}

func TestAgentChangesApplyTogetherInOneRun(t *testing.T) {
	t.Parallel()
	opts := setup(t)
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	opts.Agents = []AgentChange{
		{Name: "bushi-verifier", Override: config.AgentOverride{Model: "opus", Effort: "high"}},
		{Name: "bushi-writer", Override: config.AgentOverride{Model: "sonnet", Effort: "low"}},
	}
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	cfg, err := config.Load(opts.Adapter.ConfigDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range opts.Agents {
		want := "model: " + c.Override.Model + "\neffort: " + c.Override.Effort + "\n"
		if fm := frontmatter(t, agentPath(opts, c.Name)); !strings.Contains(fm, want) {
			t.Errorf("%s not rendered with %q:\n%s", c.Name, want, fm)
		}
		if cfg.Agents[c.Name] != c.Override {
			t.Errorf("%s saved as %+v, want %+v", c.Name, cfg.Agents[c.Name], c.Override)
		}
	}
}

func TestOneInvalidChangeKeepsEveryAgent(t *testing.T) {
	t.Parallel()
	opts := setup(t)
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	before := read(t, agentPath(opts, "bushi-verifier"))
	opts.Agents = []AgentChange{
		{Name: "bushi-verifier", Override: config.AgentOverride{Model: "opus", Effort: "high"}},
		{Name: "bushi-writer", Override: config.AgentOverride{Model: "sonnet"}},
	}
	if err := Install(opts); err == nil || !strings.Contains(err.Error(), "needs an effort") {
		t.Fatalf("err = %v, want the missing effort", err)
	}
	if !bytes.Equal(read(t, agentPath(opts, "bushi-verifier")), before) {
		t.Error("the valid change was applied although another one failed")
	}
	if _, err := os.Stat(config.Path(opts.Adapter.ConfigDir())); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("a failed batch wrote the config: %v", err)
	}
}

// tree maps every file under dir to its content.
func tree(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(p)
		out[p] = string(data)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestARejectedBatchWritesNothing(t *testing.T) {
	t.Parallel()
	opts := setup(t)
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	opts.Agents = []AgentChange{{Name: "bushi-explorer", Override: config.AgentOverride{Effort: "low"}}}
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	ok := AgentChange{Name: "bushi-verifier", Override: config.AgentOverride{Model: "opus", Effort: "high"}}
	for _, tc := range []struct {
		batch []AgentChange
		want  string
	}{
		{[]AgentChange{ok, {Name: "bushi-writer", Override: config.AgentOverride{Effort: "ultra"}}}, "ultra"},
		{[]AgentChange{{Name: "bushi-nosuch", Override: config.AgentOverride{Effort: "low"}}, ok}, "bushi-nosuch"},
		{[]AgentChange{ok, {Name: "bushi-writer", Override: config.AgentOverride{Model: "sonnet"}}}, "needs an effort"},
	} {
		before := tree(t, opts.Adapter.ConfigDir())
		opts.Agents = tc.batch
		if err := Install(opts); err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("batch %+v: err = %v, want %q", tc.batch, err, tc.want)
		}
		if after := tree(t, opts.Adapter.ConfigDir()); !maps.Equal(before, after) {
			t.Errorf("batch %+v changed the config directory", tc.batch)
		}
	}
}

func TestTheReviewersModelReachesItsLenses(t *testing.T) {
	t.Parallel()
	opts := setup(t)
	writeBushiConfig(t, opts.Adapter.ConfigDir(), `{"schema": 9, "agents": {"bushi-reviewer": {"model": "sonnet", "effort": "medium"}}}`)
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"bushi-reviewer", "bushi-review-lens"} {
		if fm := frontmatter(t, agentPath(opts, name)); !strings.HasSuffix(fm, "model: sonnet\neffort: medium\n") {
			t.Errorf("%s lacks the review's model and effort:\n%s", name, fm)
		}
	}
}
