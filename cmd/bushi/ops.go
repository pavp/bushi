package main

import (
	"cmp"
	"context"
	"fmt"
	"io"
	"os"
	"slices"

	"github.com/pavp/bushi/internal/agents/claude"
	"github.com/pavp/bushi/internal/agents/opencode"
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

// shellConfigDir and shellOpenCodeDir are CLAUDE_CONFIG_DIR and OPENCODE_CONFIG_DIR as the shell set them,
// read before Select can change them.
var (
	shellConfigDir   = os.Getenv("CLAUDE_CONFIG_DIR")
	shellOpenCodeDir = os.Getenv("OPENCODE_CONFIG_DIR")
)

type cliOps struct{}

func (cliOps) Status() (ops.Status, error) {
	s := ops.Status{Version: version}
	adapter, self, err := resolve()
	if err != nil {
		return s, err
	}
	s.Binary = self
	s.ConfigDir, s.Runtime = adapter.ConfigDir(), adapter.RuntimeID()
	if a, ok := adapter.(opencode.Adapter); ok {
		s.RuntimeVersion, s.RuntimeProblem = a.Usable()
	}
	var recorded []globalrecord.Install
	s.RecordPath, recorded = recordedInstalls()
	recorded = slices.DeleteFunc(recorded, func(i globalrecord.Install) bool { return dirEnv(i.Runtime) == "" })
	inUse := []string{claude.RuntimeID}
	if s.Runtime == opencode.RuntimeID {
		inUse = append(inUse, opencode.RuntimeID)
	}
	for _, i := range recorded {
		if !globalrecord.SameDir(i.ConfigDir, s.ConfigDir) {
			s.Recorded = append(s.Recorded, i.ConfigDir)
		}
		if !slices.Contains(inUse, i.Runtime) {
			inUse = append(inUse, i.Runtime)
		}
	}
	home, _ := os.UserHomeDir()
	var shells []ops.Candidate
	for _, id := range inUse {
		a, err := newAdapter(id, shellGetenv, home, false)
		if err != nil {
			return s, err
		}
		shells = append(shells, ops.Candidate{Dir: a.ConfigDir(), Runtime: id})
		if id == s.Runtime {
			s.ShellDir, s.ShellNamesDir = a.ConfigDir(), shellGetenv(dirEnv(id)) != ""
		}
	}
	if _, err := manifest.Load(s.ConfigDir); err != nil {
		return s, err
	}
	state := func(runtimeID, dir string) ops.Candidate { return installState(runtimeID, dir, self) }
	target := state(s.Runtime, s.ConfigDir)
	s.Installed, s.Current, s.Foreign = target.Installed, target.Current, target.Foreign
	s.Candidates = candidates(recorded, shells, state)
	return s, nil
}

// installState is whether dir holds runtimeID's Bushi, written by this bushi's content, and who runs it.
func installState(runtimeID, dir, self string) (c ops.Candidate) {
	m, err := manifest.Load(dir)
	if err != nil {
		return c
	}
	home, _ := os.UserHomeDir()
	a, err := newAdapter(runtimeID, recordedEnv(runtimeID, dir), home, false)
	if err != nil {
		return c
	}
	digest, err := content.Digest(a.RenderVersion())
	c.Installed, c.Current = len(m.Artifacts) > 0, err == nil && digest == m.Digest
	c.Foreign = foreignBinary(runtimeID, dir, self)
	return c
}

// candidates lists every recorded install, then the shell's target of each runtime unless the record holds
// it; state fills each one's install state.
func candidates(recorded []globalrecord.Install, shells []ops.Candidate, state func(runtimeID, dir string) ops.Candidate) []ops.Candidate {
	var list []ops.Candidate
	isShell := func(runtimeID, dir string) func(ops.Candidate) bool {
		return func(c ops.Candidate) bool { return c.Runtime == runtimeID && globalrecord.SameDir(c.Dir, dir) }
	}
	for _, i := range recorded {
		c := state(i.Runtime, i.ConfigDir)
		c.Dir, c.Runtime, c.Recorded = i.ConfigDir, i.Runtime, true
		c.Shell = slices.ContainsFunc(shells, isShell(i.Runtime, i.ConfigDir))
		list = append(list, c)
	}
	for _, sh := range shells {
		if slices.ContainsFunc(list, isShell(sh.Runtime, sh.Dir)) {
			continue
		}
		c := state(sh.Runtime, sh.Dir)
		c.Dir, c.Runtime, c.Shell = sh.Dir, sh.Runtime, true
		list = append(list, c)
	}
	return list
}

func shellGetenv(k string) string {
	switch k {
	case "CLAUDE_CONFIG_DIR":
		return shellConfigDir
	case "OPENCODE_CONFIG_DIR":
		return shellOpenCodeDir
	}
	return os.Getenv(k)
}

// Select points this process at c's runtime and sets the variable that names its directory, so install's
// subprocesses (engram setup, claude plugin, opencode) target the same directory. The shell's directory gets the
// shell's own spelling back and the default one unsets it, since Claude Code keys its login by the variable's
// spelling. A runtime this bushi does not know is read as Claude Code.
func (cliOps) Select(c ops.Candidate) error {
	runtimeID := c.Runtime
	if dirEnv(runtimeID) == "" {
		runtimeID = claude.RuntimeID
	}
	home, _ := os.UserHomeDir()
	def, err := newAdapter(runtimeID, recordedEnv(runtimeID, ""), home, false)
	if err != nil {
		return err
	}
	selectedRuntime = runtimeID
	dir, shell := c.Dir, shellGetenv(dirEnv(runtimeID))
	switch {
	case shell != "" && globalrecord.SameDir(dir, shell):
		dir = shell
	case globalrecord.SameDir(dir, def.ConfigDir()):
		dir = ""
	}
	return setOrUnset(dirEnv(runtimeID), dir)
}

func (cliOps) OtherRuntime() (t ops.InstallTarget) {
	id := opencode.RuntimeID
	if selectedRuntime == id {
		id = claude.RuntimeID
	}
	_, self, err := resolve()
	if err != nil {
		return t
	}
	home, _ := os.UserHomeDir()
	a, err := newAdapter(id, shellGetenv, home, false)
	if err != nil {
		return t
	}
	t.Candidate = installState(id, a.ConfigDir(), self)
	t.Dir, t.Runtime, t.Shell = a.ConfigDir(), id, true
	if oc, ok := a.(opencode.Adapter); ok {
		if t.Version, t.Problem = oc.Usable(); t.Problem != "" {
			t.Command = opencode.InstallCommand
		}
	}
	return t
}

func setOrUnset(name, value string) error {
	if value == "" {
		return os.Unsetenv(name)
	}
	return os.Setenv(name, value)
}

// restoreShellConfigDir puts back the runtime and the directories the shell targets after the menu chose others.
func restoreShellConfigDir() {
	selectedRuntime = claude.RuntimeID
	for _, id := range []string{claude.RuntimeID, opencode.RuntimeID} {
		_ = setOrUnset(dirEnv(id), shellGetenv(dirEnv(id)))
	}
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

func (cliOps) Install(opts install.Options) error   { return wired(install.Install, opts) }
func (cliOps) Uninstall(opts install.Options) error { return wired(install.Uninstall, opts) }

func wired(op func(install.Options) error, opts install.Options) error {
	adapter, self, err := resolveRuntime(cmp.Or(opts.RuntimeID, selectedRuntime))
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

func (cliOps) Doctor(offline bool) (doctor.Report, error) {
	base, self, err := resolve()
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
	return doctor.Run(doctor.Options{Adapter: adapter, BushiPath: self, Path: os.Getenv("PATH"), Engram: engramDeps(home), RecordDir: recordDir, Upgrade: doctorUpgrade(), Dir: cwd, AskOrigin: !offline})
}

func (cliOps) Agents() ([]ops.Agent, error) {
	adapter, _, err := resolve()
	if err != nil {
		return nil, err
	}
	cfg, err := config.LoadFor(adapter.ConfigDir(), adapter.Features().OwnEfforts)
	if err != nil {
		return nil, err
	}
	builtin := ops.Agent{Name: adapter.Features().Vocabulary.BuiltinAgent(), Role: "Claude Code's built-in agent; a launch that names no model or effort gets these."}
	if adapter.RuntimeID() == opencode.RuntimeID {
		builtin.Role = "OpenCode's built-in agent; a model your OpenCode config gives it wins."
	}
	var agents []ops.Agent
	for _, name := range content.AgentNames() {
		agents = append(agents, ops.Agent{Name: name, Override: cfg.Agents[name], Role: content.AgentRole(name)})
	}
	builtin.Override = cfg.Agents[builtin.Name]
	return append(agents, builtin), nil
}

// Models reads the overrides and reuses doctor's model-override finding for the warning.
func (o cliOps) Models() (ops.Models, error) {
	adapter, self, err := resolve()
	if err != nil {
		return ops.Models{}, err
	}
	agents, err := o.Agents()
	if err != nil {
		return ops.Models{}, err
	}
	if a, ok := adapter.(opencode.Adapter); ok {
		catalog, err := a.Catalog()
		return ops.Models{Agents: agents, Catalog: catalog, CatalogErr: err}, nil
	}
	m := ops.Models{Agents: agents, Catalog: adapter.Models()}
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
