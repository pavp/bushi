package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/pavp/bushi/internal/config"
	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/doctor"
	"github.com/pavp/bushi/internal/globalrecord"
	"github.com/pavp/bushi/internal/install"
	"github.com/pavp/bushi/internal/manifest"
	"github.com/pavp/bushi/internal/ops"
	"github.com/pavp/bushi/internal/selfupdate"
	"github.com/pavp/bushi/internal/tui"
)

type call struct {
	op      string
	opts    install.Options
	offline bool
}

type fakeOps struct{ calls []call }

func (f *fakeOps) Status() (ops.Status, error) { return ops.Status{}, nil }
func (f *fakeOps) Install(o install.Options) error {
	f.calls = append(f.calls, call{op: "install", opts: o})
	return nil
}
func (f *fakeOps) Uninstall(o install.Options) error {
	f.calls = append(f.calls, call{op: "uninstall", opts: o})
	return nil
}
func (f *fakeOps) Doctor(offline bool) (doctor.Report, error) {
	f.calls = append(f.calls, call{op: "doctor", offline: offline})
	return doctor.Report{}, nil
}
func (f *fakeOps) CheckUpdate(context.Context) (selfupdate.Report, error) {
	f.calls = append(f.calls, call{op: "check-update"})
	return selfupdate.Report{}, errors.New("offline")
}
func (f *fakeOps) Models() (ops.Models, error) { return ops.Models{}, nil }
func (f *fakeOps) Select(string) error         { return nil }
func (f *fakeOps) DoctorAll(offline bool) (ops.DoctorAll, error) {
	f.calls = append(f.calls, call{op: "doctor-all", offline: offline})
	return ops.DoctorAll{}, nil
}

func withFakeOps(t *testing.T) *fakeOps {
	t.Helper()
	f := &fakeOps{}
	prev := operations
	operations = f
	t.Cleanup(func() { operations = prev })
	return f
}

// anyCode skips the exit-code check for rows whose exit depends on the fake's report, not on the wiring.
const anyCode = -1

func TestCommandsCallTheirOperation(t *testing.T) {
	verifier := install.AgentChange{Name: "bushi-verifier", Override: config.AgentOverride{Model: "opus", Effort: "high"}}
	tests := []struct {
		args []string
		want call
		code int
	}{
		{[]string{"install", "--no-engram", "--dry-run"}, call{op: "install", opts: install.Options{DryRun: true, NoEngram: true}}, 0},
		{[]string{"install", "--no-context7"}, call{op: "install", opts: install.Options{NoContext7: true}}, 0},
		{[]string{"install", "--no-plan-gate"}, call{op: "install", opts: install.Options{NoPlanGate: true}}, 0},
		{[]string{"uninstall", "--yes", "--remove-engram"}, call{op: "uninstall", opts: install.Options{RemoveEngram: true}}, 0},
		{[]string{"uninstall", "--dry-run"}, call{op: "uninstall", opts: install.Options{DryRun: true}}, 0},
		{[]string{"doctor", "--offline"}, call{op: "doctor", offline: true}, 0},
		{[]string{"doctor"}, call{op: "doctor"}, 0},
		{[]string{"doctor", "--all", "--offline"}, call{op: "doctor-all", offline: true}, 0},
		{[]string{"upgrade", "--check"}, call{op: "check-update"}, anyCode},
		{[]string{"upgrade", "--dry-run"}, call{op: "check-update"}, anyCode},
		{[]string{"config", "set", "verifier", "--model", "opus", "--effort", "high"}, call{op: "install", opts: install.Options{Agents: []install.AgentChange{verifier}}}, 0},
		{[]string{"config", "reset", "verifier", "--dry-run"}, call{op: "install", opts: install.Options{DryRun: true, Agents: []install.AgentChange{{Name: "bushi-verifier"}}}}, 0},
	}
	for _, tt := range tests {
		f := withFakeOps(t)
		var stdout, stderr bytes.Buffer
		if code := run(tt.args, &stdout, &stderr); tt.code != anyCode && code != tt.code {
			t.Fatalf("%v: exit %d, stderr %q", tt.args, code, stderr.String())
		}
		if len(f.calls) != 1 {
			t.Fatalf("%v: %d operation calls, want 1", tt.args, len(f.calls))
		}
		got := f.calls[0]
		if got.op != tt.want.op || got.offline != tt.want.offline || got.opts.DryRun != tt.want.opts.DryRun ||
			got.opts.NoEngram != tt.want.opts.NoEngram || got.opts.NoContext7 != tt.want.opts.NoContext7 || got.opts.NoPlanGate != tt.want.opts.NoPlanGate ||
			got.opts.RemoveEngram != tt.want.opts.RemoveEngram || (got.op == "install" || got.op == "uninstall") != (got.opts.Out == &stdout) {
			t.Errorf("%v: called %s %+v offline=%v, want %s %+v offline=%v", tt.args, got.op, got.opts, got.offline, tt.want.op, tt.want.opts, tt.want.offline)
		}
		if !slices.Equal(got.opts.Agents, tt.want.opts.Agents) {
			t.Errorf("%v: agent changes %+v, want %+v", tt.args, got.opts.Agents, tt.want.opts.Agents)
		}
		if got.opts.Confirm != nil {
			t.Errorf("%v: confirm callback set without a terminal prompt", tt.args)
		}
	}
}

func TestStatusReportsTheConfigDirectoryVersionAndInstallState(t *testing.T) {
	t.Setenv(globalrecord.HomeEnv, t.TempDir())
	configDir := filepath.Join(t.TempDir(), "claude")
	t.Setenv("CLAUDE_CONFIG_DIR", configDir)
	before, err := cliOps{}.Status()
	if err != nil {
		t.Fatal(err)
	}
	if before.Installed || before.Version != version {
		t.Errorf("before install: %+v, want not installed, version %s", before, version)
	}
	installIn(t, configDir)
	after, err := cliOps{}.Status()
	if err != nil {
		t.Fatal(err)
	}
	want, _ := filepath.EvalSymlinks(configDir)
	if !after.Installed || !after.Current || after.ConfigDir != want {
		t.Errorf("after install: %+v, want installed and current in %s", after, want)
	}
	m, err := manifest.Load(want)
	if err != nil {
		t.Fatal(err)
	}
	m.Digest = "written-by-another-bushi"
	if err := manifest.Save(want, m); err != nil {
		t.Fatal(err)
	}
	if skewed, err := (cliOps{}).Status(); err != nil || !skewed.Installed || skewed.Current {
		t.Errorf("another digest: %+v %v, want installed and not current", skewed, err)
	}
}

func TestStatusListsTheRecordedInstallsOtherThanTheTarget(t *testing.T) {
	recordDir := t.TempDir()
	t.Setenv(globalrecord.HomeEnv, recordDir)
	configDir, _ := filepath.EvalSymlinks(t.TempDir())
	t.Setenv("CLAUDE_CONFIG_DIR", configDir)
	if s, err := (cliOps{}).Status(); err != nil || len(s.Recorded) != 0 {
		t.Errorf("no record: %+v %v, want nothing recorded", s, err)
	}
	r := globalrecord.New()
	r.Add("/elsewhere/.claude-bushi", "claude-code")
	r.Add(configDir, "claude-code")
	if err := globalrecord.Save(recordDir, r); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(globalrecord.Path(recordDir))
	s, err := cliOps{}.Status()
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(s.Recorded, []string{"/elsewhere/.claude-bushi"}) {
		t.Errorf("Recorded = %q, want only the install outside the target", s.Recorded)
	}
	if after, _ := os.ReadFile(globalrecord.Path(recordDir)); !bytes.Equal(before, after) {
		t.Errorf("Status rewrote the record:\n%s\nwas\n%s", after, before)
	}
}

func TestUpgradeFromTheTUIRunsTheUpgradeCommandAfterItExits(t *testing.T) {
	prev := applyUpgrade
	t.Cleanup(func() { applyUpgrade = prev })
	applied := 0
	applyUpgrade = func(stdout, stderr io.Writer) int { applied++; return 4 }
	m := tea.Model(tui.New(&fakeOps{}))
	for _, k := range []tea.KeyPressMsg{{Code: tea.KeyDown}, {Code: tea.KeyEnter}, {Code: tea.KeyEnter}} {
		m, _ = m.Update(k)
	}
	var stdout, stderr bytes.Buffer
	if code := afterTUI(m, &stdout, &stderr); code != 4 || applied != 1 {
		t.Errorf("after Upgrade: exit %d, applied %d; want the upgrade's 4, once", code, applied)
	}
	if code := afterTUI(tui.New(&fakeOps{}), &stdout, &stderr); code != 0 || applied != 1 {
		t.Errorf("after quit: exit %d, applied %d; want 0 and no upgrade", code, applied)
	}
}

func TestModelsListsEveryAgentTheCatalogAndTheEnvWarning(t *testing.T) {
	t.Setenv(globalrecord.HomeEnv, t.TempDir())
	configDir := filepath.Join(t.TempDir(), "claude")
	installIn(t, configDir)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"config", "set", "verifier", "--model", "opus", "--effort", "high"}, &stdout, &stderr); code != 0 {
		t.Fatalf("config set: exit %d: %s", code, stderr.String())
	}
	got, err := cliOps{}.Models()
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]config.AgentOverride{}
	for _, a := range got.Agents {
		names[a.Name] = a.Override
		if a.Role == "" {
			t.Errorf("%s has no role", a.Name)
		}
	}
	if len(got.Agents) != len(content.AgentNames()) || names["bushi-verifier"] != (config.AgentOverride{Model: "opus", Effort: "high"}) || names["bushi-writer"] != (config.AgentOverride{}) {
		t.Errorf("agents %+v, want every agent with the verifier pinned", got.Agents)
	}
	if len(got.Catalog) == 0 || got.Catalog[0].ID != "sonnet" || got.Warning != "" {
		t.Errorf("catalog %d entries starting %v, warning %q; want the adapter catalog and no warning", len(got.Catalog), got.Catalog, got.Warning)
	}
	settings := filepath.Join(configDir, "settings.json")
	data, err := os.ReadFile(settings)
	if err != nil {
		t.Fatal(err)
	}
	var s map[string]any
	if err := json.Unmarshal(data, &s); err != nil {
		t.Fatal(err)
	}
	s["env"] = map[string]any{"CLAUDE_CODE_EFFORT_LEVEL": "low"}
	data, _ = json.Marshal(s)
	if err := os.WriteFile(settings, data, 0o600); err != nil {
		t.Fatal(err)
	}
	got, err = cliOps{}.Models()
	if err != nil || !strings.Contains(got.Warning, "CLAUDE_CODE_EFFORT_LEVEL") {
		t.Errorf("warning %q (%v), want the CLAUDE_CODE_EFFORT_LEVEL warning", got.Warning, err)
	}
}
