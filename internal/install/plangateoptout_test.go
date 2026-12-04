package install

import (
	"bytes"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/pavp/bushi/internal/check"
	"github.com/pavp/bushi/internal/config"
	"github.com/pavp/bushi/internal/manifest"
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
		if slices.Contains(got, planGate) || !slices.Contains(got, "/u/edit-audit") || !slices.Contains(got, "/opt/bin/bushi hook pre-tool-use-agent") || !slices.Contains(got, "/opt/bin/bushi hook pre-tool-use-bash Bash(git *)") {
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
