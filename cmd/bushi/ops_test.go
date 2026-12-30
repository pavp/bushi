package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/pavp/bushi/internal/config"
	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/doctor"
	"github.com/pavp/bushi/internal/engram"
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

type fakeOps struct {
	calls []call
	// upgraded is what Upgrade returns.
	upgraded ops.Upgraded
}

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
func (f *fakeOps) Models() (ops.Models, error)     { return ops.Models{}, nil }
func (f *fakeOps) Agents() ([]ops.Agent, error)    { return nil, nil }
func (f *fakeOps) OtherRuntime() ops.InstallTarget { return ops.InstallTarget{} }
func (f *fakeOps) Select(ops.Candidate) error      { return nil }
func (f *fakeOps) DoctorAll(offline bool) (ops.DoctorAll, error) {
	f.calls = append(f.calls, call{op: "doctor-all", offline: offline})
	return ops.DoctorAll{}, nil
}

func (f *fakeOps) EngramRestartPlan(context.Context) engram.Plan {
	return engram.Plan{Nothing: "no Engram server answered"}
}
func (f *fakeOps) RestartEngram(engram.Plan, io.Writer) error { return nil }

func (f *fakeOps) Upgrade(io.Writer) (ops.Upgraded, error) {
	f.calls = append(f.calls, call{op: "upgrade"})
	return f.upgraded, nil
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
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	verifier := install.AgentChange{Name: "bushi-verifier", Override: config.AgentOverride{Model: "opus", Effort: "high"}}
	tests := []struct {
		args []string
		want call
		code int
	}{
		{[]string{"install", "--no-engram", "--dry-run"}, call{op: "install", opts: install.Options{DryRun: true, NoEngram: true}}, 0},
		{[]string{"install", "--no-context7"}, call{op: "install", opts: install.Options{NoContext7: true}}, 0},
		{[]string{"install", "--no-plan-gate"}, call{op: "install", opts: install.Options{NoPlanGate: true}}, 0},
		{[]string{"install", "--no-worktree-files"}, call{op: "install", opts: install.Options{NoWorktreeFiles: true}}, 0},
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
			got.opts.NoEngram != tt.want.opts.NoEngram || got.opts.NoContext7 != tt.want.opts.NoContext7 || got.opts.NoPlanGate != tt.want.opts.NoPlanGate || got.opts.NoWorktreeFiles != tt.want.opts.NoWorktreeFiles ||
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

func TestStatusNamesThisBushiAndTheBushiEachInstallsHooksRun(t *testing.T) {
	home, _, own := installHome(t)
	recordDir := filepath.Join(home, ".bushi")
	foreign, adopted := filepath.Join(home, ".claude-dev"), filepath.Join(home, ".claude-old")
	dev, gone := filepath.Join(home, "dev", "bushi"), filepath.Join(home, "gone", "bushi")
	if err := os.MkdirAll(filepath.Dir(dev), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(dev, []byte("#!/bin/sh\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	installInto(t, own)
	installWithBinary(t, recordDir, foreign, dev)
	installWithBinary(t, recordDir, adopted, gone)
	s, err := operations.Status()
	if err != nil {
		t.Fatal(err)
	}
	if _, self, _ := resolve(); s.Binary != self || self == "" {
		t.Errorf("Binary = %q, want this bushi's %q", s.Binary, self)
	}
	foreignOf := map[string]string{}
	for _, c := range s.Candidates {
		foreignOf[c.Dir] = c.Foreign
	}
	if want := map[string]string{own: "", foreign: dev, adopted: "", filepath.Join(home, ".claude"): ""}; !maps.Equal(foreignOf, want) {
		t.Errorf("Foreign by install %v, want %v", foreignOf, want)
	}
	for dir, want := range map[string]string{own: "", foreign: dev} {
		t.Setenv("CLAUDE_CONFIG_DIR", dir)
		if s, err := operations.Status(); err != nil || s.Foreign != want {
			t.Errorf("target %s: Foreign = %q (%v), want %q", dir, s.Foreign, err, want)
		}
	}
}

// upgradeInTUI chooses Upgrade now in a menu on f and runs the upgrade to its end, or until the menu quits.
func upgradeInTUI(t *testing.T, f *fakeOps) tea.Model {
	t.Helper()
	m := tea.Model(tui.New(f))
	var cmd tea.Cmd
	for _, k := range []tea.KeyPressMsg{{Code: tea.KeyDown}, {Code: tea.KeyEnter}, {Code: tea.KeyEnter}} {
		m, cmd = m.Update(k)
	}
	for i := 0; cmd != nil; i++ {
		if i > 100 {
			t.Fatal("the upgrade never ends")
		}
		msg := cmd()
		if _, ok := msg.(tea.QuitMsg); ok {
			break
		}
		// The run's first command reads its output; the others turn the spinner.
		if batch, ok := msg.(tea.BatchMsg); ok {
			msg = batch[0]()
		}
		m, cmd = m.Update(msg)
	}
	return m
}

func TestAnUpgradeThatReplacedBushiHandsOverAfterTheTUIExits(t *testing.T) {
	handed := 0
	f := &fakeOps{upgraded: ops.Upgraded{From: "0.12.1", To: "0.13.0", Handoff: func() error {
		handed++
		return errors.New("bushi 0.13.0 is installed, but it could not start (exec format error); run bushi upgrade again")
	}}}
	m := upgradeInTUI(t, f)
	if handed != 0 {
		t.Fatal("the handoff ran inside the TUI")
	}
	var stderr bytes.Buffer
	if code := afterTUI(m, &stderr); code != selfupdate.ExitFailed || handed != 1 {
		t.Errorf("after Upgrade: exit %d, handed over %d times; want 1, once", code, handed)
	}
	if stderr.String() != "bushi upgrade: bushi 0.13.0 is installed, but it could not start (exec format error); run bushi upgrade again\n" {
		t.Errorf("stderr = %q", stderr.String())
	}
	stderr.Reset()
	if code := afterTUI(upgradeInTUI(t, &fakeOps{}), &stderr); code != 0 || stderr.Len() != 0 {
		t.Errorf("after an upgrade that ended in the menu: exit %d, stderr %q; want 0 and nothing", code, stderr.String())
	}
	if code := afterTUI(tui.New(&fakeOps{}), &stderr); code != 0 || handed != 1 {
		t.Errorf("after quit: exit %d, handed over %d; want 0 and no handoff", code, handed)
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
	if len(got.Agents) != len(content.AgentNames())+1 || names["bushi-verifier"] != (config.AgentOverride{Model: "opus", Effort: "high"}) || names["bushi-writer"] != (config.AgentOverride{}) {
		t.Errorf("agents %+v, want every agent with the verifier pinned", got.Agents)
	}
	if last := got.Agents[len(got.Agents)-1]; last.Name != "general-purpose" || !strings.Contains(last.Role, "built-in") {
		t.Errorf("last agent %+v, want the built-in general-purpose with its role", last)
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
