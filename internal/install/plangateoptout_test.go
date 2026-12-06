package install

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/check"
	"github.com/pavp/bushi/internal/config"
	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/manifest"
	"github.com/pavp/bushi/internal/plan"
)

const planGate = "/opt/bin/bushi hook pre-tool-use-edit"

func TestNoPlanGateUnregistersTheGateKeepsTheOtherHooksAndUninstallRestores(t *testing.T) {
	t.Parallel()
	opts := setup(t)
	dir := opts.Adapter.ConfigDir()
	seed := []byte(`{"hooks":{"PreToolUse":[{"matcher":"Edit","hooks":[{"type":"command","command":"/u/edit-audit"}]}]}}
`)
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), seed, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	if got := hookCommands(t, dir, "PreToolUse"); !slices.Contains(got, planGate) {
		t.Fatalf("default install PreToolUse = %q; want the plan gate", got)
	}
	optedOut := opts
	optedOut.NoPlanGate = true
	for _, o := range []Options{optedOut, opts} {
		if err := Install(o); err != nil {
			t.Fatal(err)
		}
		got := hookCommands(t, dir, "PreToolUse")
		if slices.Contains(got, planGate) || !slices.Contains(got, "/u/edit-audit") || !slices.Contains(got, "/opt/bin/bushi hook pre-tool-use-agent") || !slices.Contains(got, "/opt/bin/bushi hook pre-tool-use-bash") {
			t.Errorf("after an install opted out of the plan gate (NoPlanGate %v) PreToolUse = %q", o.NoPlanGate, got)
		}
	}
	if cfg, err := config.Load(dir); err != nil || !cfg.OptedOut(config.OptOutPlanGate) {
		t.Errorf("opt-out not persisted: %v", err)
	}
	for _, f := range Check(opts.Adapter, opts.BushiPath) {
		if f.ID == "artifacts" && f.Level != check.OK {
			t.Errorf("doctor with the plan gate opted out: %s", f.Text())
		}
	}
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(dir, "settings.json")); !bytes.Equal(got, seed) {
		t.Errorf("uninstall did not restore the seeded settings:\n%s", got)
	}
}

func TestDefaultInstallSettingsMatchWithoutTheOptOut(t *testing.T) {
	t.Parallel()
	opts := setup(t)
	dir := opts.Adapter.ConfigDir()
	if err := Install(opts); err != nil {
		t.Fatal(err)
	}
	m, err := manifest.Load(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(m.Artifacts, func(e manifest.Entry) bool { return e.ID == "settings.hooks.PreToolUse.Edit" }) {
		t.Error("default install did not register settings.hooks.PreToolUse.Edit")
	}
	if got := hookCommands(t, dir, "PreToolUse"); !slices.Contains(got, planGate) {
		t.Errorf("default install PreToolUse = %q; want the plan gate", got)
	}
	if cfg, err := config.Load(dir); err != nil || cfg.OptedOut(config.OptOutPlanGate) {
		t.Errorf("default install saved the plan-gate opt-out (err %v)", err)
	}
}

func TestDoctorReportsAPlanGateLeftAfterTheOptOutWasSavedByHand(t *testing.T) {
	t.Parallel()
	opts := installed(t)
	cfg, err := config.Load(opts.Adapter.ConfigDir())
	if err != nil {
		t.Fatal(err)
	}
	if err := cfg.SetOptOut(config.OptOutPlanGate, true); err != nil {
		t.Fatal(err)
	}
	if err := config.Save(opts.Adapter.ConfigDir(), cfg); err != nil {
		t.Fatal(err)
	}
	wantOne(t, Check(opts.Adapter, opts.BushiPath), "artifacts", check.Warn, "settings.hooks.PreToolUse.Edit")
}

// eightBashEntriesAdapter renders what RenderVersion 12 did: the commit hook behind eight if conditions.
type eightBashEntriesAdapter struct{ Adapter }

func (a eightBashEntriesAdapter) RenderVersion() int { return 12 }
func (a eightBashEntriesAdapter) Render(state content.DesiredState, bushiPath string) ([]plan.Desired, error) {
	all, err := a.Adapter.Render(state, bushiPath)
	if err != nil {
		return nil, err
	}
	command := bushiPath + " hook pre-tool-use-bash"
	var hooks []map[string]any
	for _, cond := range []string{"Bash(git *)", "Bash(gh pr create*)", "Bash(gh pr merge*)", "Bash(env *)", "Bash(command *)", "Bash(bash *)", "Bash(sh *)", "Bash(zsh *)"} {
		hooks = append(hooks, map[string]any{"type": "command", "command": command, "timeout": 5, "if": cond})
	}
	old, err := json.Marshal(map[string]any{"matcher": "Bash", "hooks": hooks})
	if err != nil {
		return nil, err
	}
	for i, d := range all {
		if d.ID == "settings.hooks.PreToolUse.Bash" {
			if all[i].Hash, err = manifest.HashJSON(old); err != nil {
				return nil, err
			}
			all[i].Content = old
		}
	}
	return all, nil
}

func TestAnUpgradeLeavesOneUnconditionalBashCommitHook(t *testing.T) {
	t.Parallel()
	opts := setup(t)
	dir := opts.Adapter.ConfigDir()
	seed := []byte(`{"hooks":{"PreToolUse":[{"matcher":"Bash","hooks":[{"type":"command","command":"/u/bash-audit"}]}]}}
`)
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), seed, 0o644); err != nil {
		t.Fatal(err)
	}
	older := opts
	older.Adapter = eightBashEntriesAdapter{opts.Adapter}
	if err := Install(older); err != nil {
		t.Fatal(err)
	}
	if got := hookCommands(t, dir, "PreToolUse"); !slices.Contains(got, "/opt/bin/bushi hook pre-tool-use-bash Bash(zsh *)") {
		t.Fatalf("the older install lacks the eight entries: %q", got)
	}
	for range 2 {
		if err := Install(opts); err != nil {
			t.Fatal(err)
		}
	}
	var bash []string
	for _, c := range hookCommands(t, dir, "PreToolUse") {
		if strings.Contains(c, "pre-tool-use-bash") {
			bash = append(bash, c)
		}
	}
	if got := hookCommands(t, dir, "PreToolUse"); !slices.Equal(bash, []string{"/opt/bin/bushi hook pre-tool-use-bash"}) || !slices.Contains(got, "/u/bash-audit") {
		t.Errorf("after the upgrade PreToolUse = %q; want the user hook and one pre-tool-use-bash without a condition", got)
	}
	if err := Uninstall(opts); err != nil {
		t.Fatal(err)
	}
	if got := read(t, filepath.Join(dir, "settings.json")); !bytes.Equal(got, seed) {
		t.Errorf("uninstall did not restore the seeded settings:\n%s", got)
	}
}
