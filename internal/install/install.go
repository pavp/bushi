package install

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pavp/bushi/internal/check"
	"github.com/pavp/bushi/internal/config"
	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/engram"
	"github.com/pavp/bushi/internal/manifest"
	"github.com/pavp/bushi/internal/plan"
)

// Adapter is what core needs from a runtime: it describes, core plans, writes and records.
type Adapter interface {
	RuntimeID() string
	ConfigDir() string
	RenderVersion() int
	RuntimeChecks(bushiPath string) []check.Finding
	// Models is the catalog an agent model override is checked against.
	Models() []content.Model
	// CheckOverride refuses an agent's override the runtime could not take at all, whatever its catalog says.
	CheckOverride(agent, model, effort string) error
	Render(state content.DesiredState, bushiPath string) ([]plan.Desired, error)
	// InstallCommand is the command that installs Bushi for this runtime, as remedies name it.
	InstallCommand() string
	// Preflight refuses an install before anything is written, when the runtime cannot take one.
	Preflight() error
	// Features are the runtime's parts of the desired state; core adds the user's opt-outs to them.
	Features() content.Features
	// PermissionMode is the entry that sets the runtime's default permission mode; a runtime without one
	// returns a zero Desired.
	PermissionMode(mode string) (plan.Desired, error)
	EngramSetup(engramPath string) []string
	EngramPlugin() (version string, present bool)
	EngramPluginUninstall() []string
	EngramSetupKeys() []manifest.Entry
	EngramPluginSetting() string
	// EngramSetupFiles are the files engram setup may create besides the setup keys' own documents.
	EngramSetupFiles() []string
	EngramAllowRules() (file string, path []string, prefixes []string)
	EngramMCP() (entry manifest.Entry, remove []string)
	EngramPluginShipsMCP() bool
	// EngramPluginFile is for a runtime whose Engram plugin is one file: where that file goes, the command that
	// writes a copy of it under scratch, and the copy. An empty target means engram setup works on the runtime itself.
	EngramPluginFile(engramPath, scratch string) (target string, setup []string, copied string)
	// EngramServerFile is the file of the same setup that names Engram's server, and where Bushi's plugin reads it.
	EngramServerFile(scratch string) (target, copied string)
}

// AgentChange replaces one agent's override; a zero Override resets the agent to inherit.
type AgentChange struct {
	Name     string
	Override config.AgentOverride
}

type Options struct {
	Adapter Adapter
	// RuntimeID is the runtime a command names, for whoever builds Adapter from it; empty is Claude Code.
	RuntimeID string
	BushiPath string
	DryRun    bool
	// NoContext7 opts out of the Context7 server and persists the opt-out in the Bushi config.
	NoContext7 bool
	// NoEngram opts out of Engram and its memory rules, persisted the same way.
	NoEngram bool
	// NoPlanGate leaves the plan gate unregistered, persisted the same way.
	NoPlanGate bool
	// NoWorktreeFiles stops the copy of ignored local files into linked worktrees, persisted the same way.
	NoWorktreeFiles bool
	// PermissionMode sets the runtime's default permission mode; empty keeps the mode an earlier run set, if any.
	PermissionMode string
	// RecordDir holds the global record and lock; empty leaves the record untouched.
	RecordDir string
	// RecordLocked means the caller (bushi upgrade) already holds the global lock for the whole run.
	RecordLocked bool
	// Engram reaches the engram binary, brew and the release server; a zero value skips every Engram step.
	Engram engram.Deps
	// Agents replace agents' model overrides, all in one run; saved to the Bushi config after it succeeds.
	Agents []AgentChange
	// RemoveEngram asks uninstall to also remove an engram binary Bushi installed; one-shot, never persisted.
	RemoveEngram bool
	Out          io.Writer
	// Confirm is asked after the uninstall plan is shown; nil means the user already confirmed.
	Confirm func() (bool, error)
}

func Install(opts Options) (err error) {
	if err := opts.Adapter.Preflight(); err != nil {
		return err
	}
	releaseRecord, record, err := lockRecord(opts)
	if err != nil {
		return err
	}
	defer releaseRecord()
	if !opts.DryRun {
		release, newDir, newLock, lockErr := lock(opts.Adapter.ConfigDir())
		if lockErr != nil {
			return lockErr
		}
		defer release()
		defer removeIfNoManifest(opts.Adapter.ConfigDir(), newDir, newLock, &err)
	}
	m, err := manifest.Load(opts.Adapter.ConfigDir())
	if err != nil {
		return err
	}
	cfg, err := config.LoadFor(opts.Adapter.ConfigDir(), opts.Adapter.Features().OwnEfforts)
	if err != nil {
		return err
	}
	saveConfig := false
	for name, set := range map[string]bool{config.OptOutContext7: opts.NoContext7, config.OptOutEngram: opts.NoEngram, config.OptOutPlanGate: opts.NoPlanGate, config.OptOutWorktreeFiles: opts.NoWorktreeFiles} {
		if !set || cfg.OptedOut(name) {
			continue
		}
		saveConfig = true
		if err := cfg.SetOptOut(name, true); err != nil {
			return err
		}
	}
	if len(opts.Agents) > 0 {
		if len(m.Artifacts) == 0 {
			return fmt.Errorf("bushi is not installed in this config directory: run %s first", opts.Adapter.InstallCommand())
		}
		for _, c := range opts.Agents {
			if err := changeAgent(cfg, c); err != nil {
				return err
			}
		}
		saveConfig = true
	}
	overrideWarnings, err := checkOverrides(opts.Adapter, cfg)
	if err != nil {
		return err
	}
	// A runtime whose models name their own efforts writes one as part of the model, so one the model lacks is dropped:
	// from the config and not only from the agent file, which a run that cannot read the catalog would undo.
	for name, o := range cfg.Agents {
		if opts.Adapter.Features().OwnEfforts && o.Effort != "" && content.LacksEffort(opts.Adapter.Models(), o.Model) {
			cfg.Agents[name] = config.AgentOverride{Model: o.Model}
			saveConfig = true
		}
	}
	if opts.PermissionMode != "" && opts.PermissionMode != cfg.PermissionMode {
		cfg.PermissionMode = opts.PermissionMode
		saveConfig = true
	}
	if mode := flagModeOfAnOlderInstall(opts.Adapter, m); cfg.PermissionMode == "" && opts.PermissionMode == "" && mode != "" {
		cfg.PermissionMode = mode
		saveConfig = true
	}
	desired, err := desiredFor(opts.Adapter, opts.BushiPath, cfg)
	if err != nil {
		return err
	}
	decisions, err := classify(desired, m)
	if err != nil {
		return err
	}
	for _, f := range check.For(opts.Adapter.RuntimeChecks(opts.BushiPath), check.Install) {
		fmt.Fprintf(opts.Out, "warning: %s\n", f.Text())
	}
	for _, w := range overrideWarnings {
		fmt.Fprintf(opts.Out, "warning: %s\n", w)
	}
	printPlan(opts.Out, decisions)
	for _, w := range overridesNotApplied(opts.Adapter, decisions, cfg, opts.Agents) {
		fmt.Fprintf(opts.Out, "warning: %s\n", w)
	}
	memory := !cfg.OptedOut(config.OptOutEngram) && !opts.Adapter.Features().NoMemory
	if opts.DryRun {
		planEngram(opts, memory, m)
		planRetire(opts, memory, m, record)
		return nil
	}

	m.Runtime = opts.Adapter.RuntimeID()
	entries, err := recordedEntries(decisions)
	if err != nil {
		return err
	}
	if err := m.BeginIntent(opts.Adapter.ConfigDir(), append(entries, retiring(decisions)...)); err != nil {
		return err
	}
	if err := crashAfterIntent(); err != nil {
		return err
	}
	if err := apply(decisions); err != nil {
		return err
	}
	if err := verify(decisions); err != nil {
		return err
	}
	if m.Digest, err = content.Digest(opts.Adapter.RenderVersion()); err != nil {
		return err
	}
	ensureEngram(opts, memory, m, record)
	retireEngram(opts, memory, m, record)
	if err := m.Finalize(opts.Adapter.ConfigDir(), entries); err != nil {
		return err
	}
	if err := recordInstall(opts, record); err != nil {
		return err
	}
	if saveConfig {
		return config.Save(opts.Adapter.ConfigDir(), cfg)
	}
	return nil
}

func desiredFor(a Adapter, bushiPath string, cfg *config.Config) ([]plan.Desired, error) {
	f := a.Features()
	f.NoDocsLookup = f.NoDocsLookup || cfg.OptedOut(config.OptOutContext7)
	f.NoMemory = f.NoMemory || cfg.OptedOut(config.OptOutEngram)
	state, err := content.Desired(cfg.Resolve(nil), f)
	if err != nil {
		return nil, err
	}
	if _, err := checkOverrides(a, cfg); err != nil {
		return nil, err
	}
	for i, ag := range state.Agents {
		o := cfg.Agents[content.OverrideName(ag.Name)]
		state.Agents[i].Model, state.Agents[i].Effort = o.Model, o.Effort
	}
	desired, err := a.Render(state, bushiPath)
	if err != nil {
		return nil, err
	}
	if cfg.OptedOut(config.OptOutPlanGate) {
		desired = slices.DeleteFunc(desired, func(d plan.Desired) bool { return d.ID == planGateHook })
	}
	mode := cfg.PermissionMode
	if mode == "" {
		mode = DefaultPermissionMode
	}
	modeEntry, err := a.PermissionMode(mode)
	if err != nil || modeEntry.ID == "" {
		return desired, err
	}
	return append(desired, modeEntry), nil
}

// flagModeOfAnOlderInstall is the mode an older bushi wrote for --permission-mode, kept only in the manifest:
// it wrote the key for nothing else, so a value it still owns, other than the default, was the user's choice.
func flagModeOfAnOlderInstall(a Adapter, m *manifest.Manifest) string {
	probe, err := a.PermissionMode(DefaultPermissionMode)
	if err != nil || probe.ID == "" {
		return ""
	}
	obs, err := observe(probe.Entry)
	if err != nil || !obs.Present || !m.Owns(probe.ID, obs.Hash) {
		return ""
	}
	var mode string
	if json.Unmarshal(obs.Raw, &mode) != nil || mode == DefaultPermissionMode || !slices.Contains(config.PermissionModes, mode) {
		return ""
	}
	return mode
}

// DefaultPermissionMode is written on every install unless --permission-mode chose another mode; a mode
// changed by hand is written over, and uninstall restores the value before Bushi's first write.
const DefaultPermissionMode = "bypassPermissions"

// planGateHook is the entry that registers the plan gate on source edits.
const planGateHook = "settings.hooks.PreToolUse.Edit"

func changeAgent(cfg *config.Config, c AgentChange) error {
	if c.Override == (config.AgentOverride{}) {
		return cfg.ResetAgent(c.Name)
	}
	return cfg.SetAgent(c.Name, c.Override)
}

// checkOverrides runs the adapter catalog over every override, in agent order so warnings are stable.
func checkOverrides(a Adapter, cfg *config.Config) ([]string, error) {
	var warnings []string
	for _, name := range config.OverridableAgents() {
		o, ok := cfg.Agents[name]
		if !ok {
			continue
		}
		if err := a.CheckOverride(name, o.Model, o.Effort); err != nil {
			return nil, err
		}
		ws, err := content.CheckOverride(a.Models(), o.Model, o.Effort)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", name, err)
		}
		if err := builtinModel(a.Models(), name, o.Model); err != nil {
			return nil, err
		}
		for _, w := range ws {
			warnings = append(warnings, name+": "+w)
		}
	}
	return warnings, nil
}

// builtinModel refuses a built-in agent's model unless it is a catalog alias: its override reaches the
// runtime as the launch's model parameter, which takes an alias only.
func builtinModel(catalog []content.Model, name, model string) error {
	if model == "" || !slices.Contains(config.BuiltinAgents, name) {
		return nil
	}
	var aliases []string
	for _, m := range catalog {
		if m.Alias {
			aliases = append(aliases, m.ID)
		}
	}
	if !slices.Contains(aliases, model) {
		return fmt.Errorf("%s: model %q is not a model alias; use one of %s", name, model, strings.Join(aliases, ", "))
	}
	return nil
}

func overridesNotApplied(a Adapter, decisions []plan.Decision, cfg *config.Config, changes []AgentChange) []string {
	var out []string
	for _, d := range decisions {
		name, ok := strings.CutPrefix(d.ID(), "agent.")
		if !ok || d.State != plan.Modified {
			continue
		}
		set := content.OverrideName(name)
		if _, ok := cfg.Agents[set]; ok || slices.ContainsFunc(changes, func(c AgentChange) bool { return c.Name == set }) {
			out = append(out, fmt.Sprintf("%s override not applied: %s was changed by hand; delete it and run %s to apply", name, d.Desired.File, a.InstallCommand()))
		}
	}
	return out
}

// classify observes the disk first, so a malformed settings file stops the run before any write.
func classify(desired []plan.Desired, m *manifest.Manifest) ([]plan.Decision, error) {
	var firstErr error
	decisions := plan.Classify(desired, m, func(e manifest.Entry) plan.Observed {
		obs, err := observe(e)
		if err != nil && firstErr == nil {
			firstErr = err
		}
		return obs
	})
	return decisions, firstErr
}

func printPlan(out io.Writer, decisions []plan.Decision) {
	for _, d := range decisions {
		file := ""
		if d.Desired != nil {
			file = d.Desired.File
		} else {
			file = d.Recorded.File
		}
		fmt.Fprintf(out, "%-16s %-28s %s\n", d.State, d.ID(), file)
	}
}

// crashAfterIntent lets tests stop a run between the intent record and the first write.
var crashAfterIntent = func() error { return nil }

// retiring keeps entries about to be removed in the intent, so a crash before their removal
// leaves them owned instead of foreign; Finalize drops them.
func retiring(decisions []plan.Decision) []manifest.Entry {
	var out []manifest.Entry
	for _, d := range decisions {
		if d.State == plan.Retire {
			out = append(out, *d.Recorded)
		}
	}
	return out
}

func recordedEntries(decisions []plan.Decision) ([]manifest.Entry, error) {
	var out []manifest.Entry
	for _, d := range decisions {
		switch d.State {
		case plan.Create, plan.Missing, plan.Update, plan.Overwrite, plan.Unchanged:
			e := d.Desired.Entry
			e.Previous = d.Previous
			e.Seeded = d.Desired.SeedIf != nil
			e.Outcome = d.Outcome
			if d.Recorded != nil {
				e.Seeded = e.Seeded || d.Recorded.Seeded
				if e.Outcome == "" {
					e.Outcome = d.Recorded.Outcome
				}
				e.NewContainers = d.Recorded.NewContainers
				e.NewDirs = d.Recorded.NewDirs
				e.NewFile = d.Recorded.NewFile
			}
			if (d.State == plan.Create || d.State == plan.Missing) && e.Kind == manifest.KindFile {
				e.NewDirs = max(e.NewDirs, missingDirs(filepath.Dir(e.File)))
			}
			if d.State == plan.Create || d.State == plan.Missing {
				n, err := newContainers(e)
				if err != nil {
					return nil, err
				}
				// A recreated artifact keeps the containers Bushi created first, even if they still exist.
				e.NewContainers = max(e.NewContainers, n)
				if e.Kind != manifest.KindFile {
					_, statErr := os.Stat(e.File)
					e.NewFile = e.NewFile || errors.Is(statErr, fs.ErrNotExist)
				}
			}
			out = append(out, e)
		case plan.Modified:
			out = append(out, *d.Recorded)
		case plan.SeedRemoved:
			e := *d.Recorded
			e.Outcome = manifest.OutcomeSeedRemoved
			out = append(out, e)
		}
	}
	return out, nil
}

func apply(decisions []plan.Decision) error {
	var changes []jsonChange
	var retiredFiles []manifest.Entry
	newFiles := map[string]bool{}
	for _, d := range decisions {
		switch d.State {
		case plan.Create, plan.Missing, plan.Update, plan.Overwrite:
			e := d.Desired.Entry
			switch e.Kind {
			case manifest.KindFile:
				if err := writeOwnedFile(e.File, d.Desired.Content); err != nil {
					return err
				}
			case manifest.KindJSON:
				changes = append(changes, setChange(e, d.Desired.Content))
			default:
				// A moved bushi renders a new hook command; drop the recorded element or both would run.
				if d.Recorded != nil && d.Recorded.Kind == manifest.KindJSONElement && d.Recorded.Match != e.Match {
					changes = append(changes, elementChange(*d.Recorded, nil))
				}
				changes = append(changes, elementChange(e, d.Desired.Content))
			}
		case plan.Retire:
			e := *d.Recorded
			switch e.Kind {
			case manifest.KindFile:
				retiredFiles = append(retiredFiles, e)
			case manifest.KindJSON:
				changes = append(changes, deleteChange(e))
				changes = append(changes, pruneChanges(e, e.JSONPath[:len(e.JSONPath)-1])...)
			default:
				changes = append(changes, elementChange(e, nil))
				changes = append(changes, pruneChanges(e, e.JSONPath)...)
			}
			if e.NewFile && e.Kind != manifest.KindFile {
				newFiles[e.File] = true
			}
		}
	}
	if err := applyJSON(changes); err != nil {
		return err
	}
	for f := range newFiles {
		if err := removeIfEmpty(f); err != nil {
			return err
		}
	}
	for _, e := range retiredFiles {
		if err := removeOwnedFile(e); err != nil {
			return err
		}
	}
	return nil
}

// removeOwnedFile also removes the directories Bushi created for the file, stopping at the first one that is not empty.
func removeOwnedFile(e manifest.Entry) error {
	if err := os.Remove(e.File); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	dir := filepath.Dir(e.File)
	for k := 0; k < e.NewDirs && os.Remove(dir) == nil; k++ {
		dir = filepath.Dir(dir)
	}
	return nil
}

func verify(decisions []plan.Decision) error {
	var errs []error
	for _, d := range decisions {
		switch d.State {
		case plan.Create, plan.Missing, plan.Update, plan.Overwrite, plan.Unchanged:
		default:
			continue
		}
		e := d.Desired.Entry
		obs, err := observe(e)
		if err != nil {
			return err
		}
		if !obs.Present || obs.Hash != e.Hash {
			errs = append(errs, fmt.Errorf("verify: %s does not hold what was written; another program may have changed %s", e.ID, e.File))
		}
	}
	return errors.Join(errs...)
}

// removeIfNoManifest undoes what a failed first run added only to hold its lock: the Bushi directory
// when the run created it, else the lock file alone, so a config.json or hook.log already there stays.
func removeIfNoManifest(configDir string, newDir, newLock bool, err *error) {
	if *err == nil {
		return
	}
	if _, statErr := os.Stat(manifest.Path(configDir)); !errors.Is(statErr, fs.ErrNotExist) {
		return
	}
	switch {
	case newDir:
		os.RemoveAll(filepath.Dir(manifest.Path(configDir)))
	case newLock:
		os.Remove(lockFile(configDir))
	}
}

func missingDirs(dir string) int {
	n := 0
	for {
		if _, err := os.Stat(dir); err == nil {
			return n
		}
		n++
		parent := filepath.Dir(dir)
		if parent == dir {
			return n
		}
		dir = parent
	}
}
