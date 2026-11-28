package install

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"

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
	Render(state content.DesiredState, bushiPath string) ([]plan.Desired, error)
	EngramSetup(engramPath string) []string
	EngramPlugin() (version string, present bool)
	EngramPluginUninstall() []string
	EngramSetupKeys() []manifest.Entry
	EngramAllowRules() (file string, path []string, prefixes []string)
	EngramMCP() (entry manifest.Entry, remove []string)
	EngramPluginShipsMCP() bool
}

type Options struct {
	Adapter   Adapter
	BushiPath string
	DryRun    bool
	// NoContext7 opts out of the Context7 server and persists the opt-out in the Bushi config.
	NoContext7 bool
	// NoEngram opts out of Engram and its memory rules, persisted the same way.
	NoEngram bool
	// RecordDir holds the global record and lock; empty leaves the record untouched.
	RecordDir string
	// Engram reaches the engram binary, brew and the release server; a zero value skips every Engram step.
	Engram engram.Deps
	// RemoveEngram asks uninstall to also remove an engram binary Bushi installed; one-shot, never persisted.
	RemoveEngram bool
	Out          io.Writer
	// Confirm is asked after the uninstall plan is shown; nil means the user already confirmed.
	Confirm func() (bool, error)
}

func Install(opts Options) (err error) {
	releaseRecord, record, err := lockRecord(opts)
	if err != nil {
		return err
	}
	defer releaseRecord()
	if !opts.DryRun {
		release, created, lockErr := lock(opts.Adapter.ConfigDir())
		if lockErr != nil {
			return lockErr
		}
		defer release()
		if created {
			defer removeIfNoManifest(opts.Adapter.ConfigDir(), &err)
		}
	}
	m, err := manifest.Load(opts.Adapter.ConfigDir())
	if err != nil {
		return err
	}
	cfg, err := config.Load(opts.Adapter.ConfigDir())
	if err != nil {
		return err
	}
	persistOptOut := false
	for name, set := range map[string]bool{config.OptOutContext7: opts.NoContext7, config.OptOutEngram: opts.NoEngram} {
		if !set || cfg.OptedOut(name) {
			continue
		}
		persistOptOut = true
		if err := cfg.SetOptOut(name, true); err != nil {
			return err
		}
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
	printPlan(opts.Out, decisions)
	memory := !cfg.OptedOut(config.OptOutEngram)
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
	if persistOptOut {
		return config.Save(opts.Adapter.ConfigDir(), cfg)
	}
	return nil
}

func desiredFor(a Adapter, bushiPath string, cfg *config.Config) ([]plan.Desired, error) {
	state, err := content.Desired(cfg.Resolve(nil), content.Features{NoDocsLookup: cfg.OptedOut(config.OptOutContext7), NoMemory: cfg.OptedOut(config.OptOutEngram)})
	if err != nil {
		return nil, err
	}
	return a.Render(state, bushiPath)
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

// removeIfNoManifest drops the Bushi directory a failed first run created only to hold its lock.
func removeIfNoManifest(configDir string, err *error) {
	if *err == nil {
		return
	}
	if _, statErr := os.Stat(manifest.Path(configDir)); errors.Is(statErr, fs.ErrNotExist) {
		os.RemoveAll(filepath.Dir(manifest.Path(configDir)))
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
