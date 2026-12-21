package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"slices"

	"github.com/pavp/bushi/internal/agents/claude"
	"github.com/pavp/bushi/internal/check"
	"github.com/pavp/bushi/internal/config"
	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/doctor"
	"github.com/pavp/bushi/internal/engram"
	"github.com/pavp/bushi/internal/globalrecord"
	"github.com/pavp/bushi/internal/install"
	"github.com/pavp/bushi/internal/manifest"
	"github.com/pavp/bushi/internal/ops"
	"github.com/pavp/bushi/internal/selfupdate"
)

var operations ops.Ops = cliOps{}

// shellConfigDir is CLAUDE_CONFIG_DIR as the shell set it, read before Select can change it.
var shellConfigDir = os.Getenv("CLAUDE_CONFIG_DIR")

type cliOps struct {
	// runtime is what install, uninstall and doctor target; empty means Claude Code.
	runtime string
}

func (o cliOps) resolve() (install.Adapter, string, error) {
	if o.runtime == "" {
		return resolve()
	}
	return resolveRuntime(o.runtime)
}

func (cliOps) Status() (ops.Status, error) {
	s := ops.Status{Version: version}
	adapter, self, err := resolve()
	if err != nil {
		return s, err
	}
	s.Binary = self
	s.ConfigDir = adapter.ConfigDir()
	var recorded []globalrecord.Install
	s.RecordPath, recorded = recordedInstalls()
	// The menu manages Claude Code installs only until it can show another runtime's.
	recorded = slices.DeleteFunc(recorded, func(i globalrecord.Install) bool { return i.Runtime != claude.RuntimeID })
	for _, i := range recorded {
		if !globalrecord.SameDir(i.ConfigDir, s.ConfigDir) {
			s.Recorded = append(s.Recorded, i.ConfigDir)
		}
	}
	home, _ := os.UserHomeDir()
	shell, err := newAdapter(adapter.RuntimeID(), shellGetenv, home, false)
	if err != nil {
		return s, err
	}
	s.ShellDir, s.ShellNamesDir = shell.ConfigDir(), shellConfigDir != ""
	m, err := manifest.Load(s.ConfigDir)
	if err != nil {
		return s, err
	}
	digest, digestErr := content.Digest(adapter.RenderVersion())
	s.Installed = len(m.Artifacts) > 0
	s.Current = digestErr == nil && digest == m.Digest
	s.Foreign = install.ForeignHooks(s.ConfigDir, self)
	s.Candidates = candidates(recorded, s.ShellDir, adapter.RuntimeID(), func(dir string) (c ops.Candidate) {
		m, err := manifest.Load(dir)
		if err != nil {
			return c
		}
		c.Installed, c.Current = len(m.Artifacts) > 0, digestErr == nil && digest == m.Digest
		c.Foreign = install.ForeignHooks(dir, self)
		return c
	})
	return s, nil
}

// candidates lists every recorded install, then the shell's target, of runtime shellRuntime, unless the
// record holds it; state fills each one's install state.
func candidates(recorded []globalrecord.Install, shellDir, shellRuntime string, state func(dir string) ops.Candidate) []ops.Candidate {
	var list []ops.Candidate
	shellListed := false
	for _, i := range recorded {
		c := state(i.ConfigDir)
		c.Dir, c.Runtime, c.Recorded, c.Shell = i.ConfigDir, i.Runtime, true, globalrecord.SameDir(i.ConfigDir, shellDir)
		shellListed = shellListed || c.Shell
		list = append(list, c)
	}
	if !shellListed {
		c := state(shellDir)
		c.Dir, c.Runtime, c.Shell = shellDir, shellRuntime, true
		list = append(list, c)
	}
	return list
}

func shellGetenv(k string) string {
	if k == "CLAUDE_CONFIG_DIR" {
		return shellConfigDir
	}
	return os.Getenv(k)
}

// Select sets the variable that names the directory of configDir's recorded runtime in this process, so
// install's subprocesses (engram setup, claude plugin) target the same directory; the default directory
// unsets it, since Claude Code keys its login by the variable's spelling. An unrecorded directory or a
// runtime this bushi does not know is Claude Code's.
func (cliOps) Select(configDir string) error {
	runtimeID := claude.RuntimeID
	_, recorded := recordedInstalls()
	if k := slices.IndexFunc(recorded, func(i globalrecord.Install) bool { return globalrecord.SameDir(i.ConfigDir, configDir) }); k >= 0 && dirEnv(recorded[k].Runtime) != "" {
		runtimeID = recorded[k].Runtime
	}
	home, _ := os.UserHomeDir()
	def, err := newAdapter(runtimeID, func(string) string { return "" }, home, false)
	if err != nil {
		return err
	}
	if globalrecord.SameDir(configDir, def.ConfigDir()) {
		return os.Unsetenv(dirEnv(runtimeID))
	}
	return os.Setenv(dirEnv(runtimeID), configDir)
}

// restoreShellConfigDir puts back the shell's CLAUDE_CONFIG_DIR after the menu chose another directory.
func restoreShellConfigDir() {
	if shellConfigDir == "" {
		os.Unsetenv("CLAUDE_CONFIG_DIR")
		return
	}
	os.Setenv("CLAUDE_CONFIG_DIR", shellConfigDir)
}

// recordedInstalls is the global record's file and the installs it lists. It reads without the lock and
// lists none when the record is unreadable, so home still shows the target's own state.
func recordedInstalls() (path string, installs []globalrecord.Install) {
	home, _ := os.UserHomeDir()
	dir, err := globalrecord.Dir(os.Getenv, home)
	if err != nil {
		return "", nil
	}
	record, err := globalrecord.Load(dir)
	if err != nil {
		return globalrecord.Path(dir), nil
	}
	return globalrecord.Path(dir), record.Installs
}

func (o cliOps) Install(opts install.Options) error   { return o.wired(install.Install, opts) }
func (o cliOps) Uninstall(opts install.Options) error { return o.wired(install.Uninstall, opts) }

func (o cliOps) wired(op func(install.Options) error, opts install.Options) error {
	adapter, self, err := o.resolve()
	home, _ := os.UserHomeDir()
	if err == nil {
		opts.RecordDir, err = globalrecord.Dir(os.Getenv, home)
	}
	if err != nil {
		return err
	}
	opts.Adapter, opts.BushiPath, opts.Engram = adapter, self, engramDeps(home)
	return op(opts)
}

func (o cliOps) Doctor(offline bool) (doctor.Report, error) {
	base, self, err := o.resolve()
	if err != nil {
		return doctor.Report{}, err
	}
	home, _ := os.UserHomeDir()
	adapter, err := newAdapter(base.RuntimeID(), os.Getenv, home, !offline)
	if err != nil {
		return doctor.Report{}, err
	}
	recordDir, _ := globalrecord.Dir(os.Getenv, home)
	cwd, _ := os.Getwd()
	return doctor.Run(doctor.Options{Adapter: adapter, BushiPath: self, Path: os.Getenv("PATH"), Engram: engramDeps(home), RecordDir: recordDir, Upgrade: doctorUpgrade(), Dir: cwd})
}

// Models reads the overrides and reuses doctor's model-override finding for the warning.
func (cliOps) Models() (ops.Models, error) {
	adapter, self, err := resolve()
	if err != nil {
		return ops.Models{}, err
	}
	cfg, err := config.Load(adapter.ConfigDir())
	if err != nil {
		return ops.Models{}, err
	}
	m := ops.Models{Catalog: adapter.Models()}
	for _, name := range config.OverridableAgents() {
		role := content.AgentRole(name)
		if role == "" {
			role = "Claude Code's built-in agent; a launch that names no model or effort gets these."
		}
		m.Agents = append(m.Agents, ops.Agent{Name: name, Override: cfg.Agents[name], Role: role})
	}
	for _, f := range adapter.RuntimeChecks(self) {
		if f.ID == "model-override" && f.Level == check.Warn {
			m.Warning = f.Text()
		}
	}
	return m, nil
}

func (cliOps) CheckUpdate(ctx context.Context) (selfupdate.Report, error) {
	r, err := selfupdate.Check(ctx, upgradeDeps())
	if from, to, ok := engramNewer(ctx); ok {
		r.Engram = &selfupdate.EngramUpdate{From: from, To: to}
	}
	return r, err
}

func (cliOps) EngramRestartPlan(ctx context.Context) engram.Plan { return planEngramRestart(ctx) }

func (cliOps) RestartEngram(p engram.Plan, out io.Writer) error {
	if err := restartEngram(context.Background(), p); err != nil {
		return err
	}
	fmt.Fprintf(out, "restarted the Engram server: %s -> %s on port %s\n", p.ServerVersion, p.CLIVersion, p.Port)
	return nil
}

// engramNewer is replaced in tests, which must not reach engram's release server.
var engramNewer = func(ctx context.Context) (from, to string, ok bool) {
	home, _ := os.UserHomeDir()
	return engram.Newer(ctx, engramDeps(home))
}

// DoctorAll checks every install the global record lists, each with its own config directory.
func (cliOps) DoctorAll(offline bool) (ops.DoctorAll, error) {
	home, _ := os.UserHomeDir()
	recordDir, err := globalrecord.Dir(os.Getenv, home)
	var record *globalrecord.Record
	if err == nil {
		record, err = globalrecord.Load(recordDir)
	}
	if err != nil {
		return ops.DoctorAll{}, err
	}
	base, self, err := resolve()
	if err != nil {
		return ops.DoctorAll{}, err
	}
	all := ops.DoctorAll{RecordPath: globalrecord.Path(recordDir)}
	for _, i := range record.Installs {
		a, err := adapterFor(base, i, home, !offline)
		if err != nil {
			return ops.DoctorAll{}, err
		}
		report, _ := doctor.Run(doctor.Options{Adapter: a, BushiPath: self, Path: os.Getenv("PATH"), Engram: engramDeps(home), RecordDir: recordDir, Upgrade: doctorUpgrade()})
		all.Reports = append(all.Reports, doctor.InstallReport{ConfigDir: i.ConfigDir, Report: report})
	}
	return all, nil
}
