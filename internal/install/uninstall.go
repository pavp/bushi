package install

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/pavp/bushi/internal/atomicfile"
	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/jsonedit"
	"github.com/pavp/bushi/internal/manifest"
	"github.com/pavp/bushi/internal/plan"
)

var (
	ErrUnrecorded = errors.New("found Bushi artifacts but no readable manifest; nothing was removed")
	ErrCancelled  = errors.New("cancelled; nothing was changed")
)

// Uninstall removes only what the manifest proves Bushi wrote and still holds Bushi's content.
func Uninstall(opts Options) error {
	if _, err := os.Stat(manifest.Path(opts.Adapter.ConfigDir())); errors.Is(err, fs.ErrNotExist) {
		return uninstallUnrecorded(opts)
	}
	if _, err := manifest.Load(opts.Adapter.ConfigDir()); errors.Is(err, manifest.ErrCorrupt) {
		return uninstallUnrecorded(opts)
	}
	releaseRecord, record, err := lockRecord(opts)
	if err != nil {
		return err
	}
	defer releaseRecord()
	if !opts.DryRun {
		release, _, _, err := lock(opts.Adapter.ConfigDir())
		if err != nil {
			return err
		}
		defer release()
	}
	m, err := manifest.Load(opts.Adapter.ConfigDir())
	if err != nil {
		return err
	}

	var changes, prunes []jsonChange
	var files []manifest.Entry
	// The permission mode is Bushi's even after a hand change, so uninstall restores the value before Bushi.
	reclaimed := ""
	if d, err := opts.Adapter.PermissionMode(DefaultPermissionMode); err == nil && d.Reclaim {
		reclaimed = d.ID
	}
	newFiles := map[string]bool{}
	bushiDir := filepath.Dir(manifest.Path(opts.Adapter.ConfigDir()))
	known := m.Known()
	for i := len(known) - 1; i >= 0; i-- {
		obs, err := observe(known[i])
		if err != nil {
			return err
		}
		rec := m.Recorded(known[i].ID, obs.Hash)
		if rec == nil {
			continue
		}
		e := *rec
		if e.NewFile {
			newFiles[e.File] = true
		}
		action := "keep"
		switch {
		case !obs.Present:
			// Containers are not pruned here: an empty one may be the user's own, recreated after the entry went.
			action = "gone"
		case e.Kind == manifest.KindFile && strings.HasPrefix(e.File, bushiDir+string(filepath.Separator)):
			// It goes with Bushi's directory, changed by the user or not.
			action = "remove"
		case e.Outcome == manifest.OutcomeSeedRemoved:
		case !m.Owns(e.ID, obs.Hash) && e.ID != reclaimed:
		case e.Kind == manifest.KindFile:
			action = "remove"
			files = append(files, e)
		case e.Kind == manifest.KindJSON && e.Previous != nil && e.Previous.Present:
			action = "restore"
			changes = append(changes, setChange(e, e.Previous.Value))
		case e.Kind == manifest.KindJSONElement && e.Previous != nil && e.Previous.Present:
			action = "restore"
			changes = append(changes, elementChange(e, e.Previous.Value))
		case e.Kind == manifest.KindJSON:
			action = "remove"
			changes = append(changes, deleteChange(e))
			prunes = append(prunes, pruneChanges(e, e.JSONPath[:len(e.JSONPath)-1])...)
		default:
			action = "remove"
			changes = append(changes, elementChange(e, nil))
			prunes = append(prunes, pruneChanges(e, e.JSONPath)...)
		}
		fmt.Fprintf(opts.Out, "%-16s %-28s %s\n", action, e.ID, e.File)
	}
	planEngramUninstall(opts, m, record)
	planCompanionUninstall(opts, m)
	planBushiDir(opts)
	if opts.DryRun {
		return nil
	}
	if opts.Confirm != nil {
		ok, err := opts.Confirm()
		if err != nil {
			return err
		}
		if !ok {
			return ErrCancelled
		}
	}
	if err := applyJSON(append(changes, prunes...)); err != nil {
		return err
	}
	if err := removeEmptyNewFiles(newFiles); err != nil {
		return err
	}
	for _, e := range files {
		if err := removeOwnedFile(e); err != nil {
			return err
		}
	}
	uninstallEngram(opts, m, record)
	uninstallCompanions(opts, m)
	if m.Engram != nil || len(m.Companions) > 0 {
		// Engram and companion entries kept some of Bushi's containers non-empty during the first pass; prune them again now.
		if err := applyJSON(existingFiles(prunes)); err != nil {
			return err
		}
		if err := removeEmptyNewFiles(newFiles); err != nil {
			return err
		}
	}
	if err := os.RemoveAll(bushiDir); err != nil {
		return err
	}
	names := opts.Adapter.Features().Vocabulary.Resolved()
	fmt.Fprintf(opts.Out, "Restart running %s sessions so they drop Bushi's settings and %s.\n", names.Product, names.Style)
	return recordUninstall(opts, record)
}

// existingFiles drops changes to files already deleted, which applying would create again.
func existingFiles(changes []jsonChange) []jsonChange {
	var out []jsonChange
	for _, c := range changes {
		if _, err := os.Stat(c.file); err == nil {
			out = append(out, c)
		}
	}
	return out
}

func removeEmptyNewFiles(newFiles map[string]bool) error {
	for f := range newFiles {
		if err := removeIfEmpty(f); err != nil {
			return err
		}
	}
	return nil
}

// reportUnrecorded lists what looks like Bushi's without a manifest to prove ownership, and deletes nothing.
func reportUnrecorded(opts Options) error {
	found, err := unrecorded(opts.Adapter, opts.BushiPath)
	if err != nil {
		return err
	}
	if len(found) == 0 {
		fmt.Fprintf(opts.Out, "no Bushi install found in %s\n", opts.Adapter.ConfigDir())
		return nil
	}
	fmt.Fprintf(opts.Out, "No readable Bushi manifest in %s, so Bushi cannot prove it owns these. Remove them by hand:\n", opts.Adapter.ConfigDir())
	for _, d := range found {
		fmt.Fprintf(opts.Out, "  %-28s %s\n", d.ID, d.File)
	}
	return ErrUnrecorded
}

func unrecorded(a Adapter, bushiPath string) ([]plan.Desired, error) {
	state, err := content.Desired(content.DefaultThresholds, a.Features())
	if err != nil {
		return nil, err
	}
	desired, err := a.Render(state, bushiPath)
	if err != nil {
		return nil, err
	}
	var found []plan.Desired
	for _, d := range desired {
		ok, err := looksLikeBushi(d)
		if err != nil {
			return nil, err
		}
		if ok {
			found = append(found, d)
		}
	}
	return found, nil
}

// looksLikeBushi matches hooks by a bushi binary running "hook", not the exact path, because the binary may have moved.
func looksLikeBushi(d plan.Desired) (bool, error) {
	data, err := readOptional(d.File)
	if err != nil || data == nil {
		return false, err
	}
	switch d.Kind {
	case manifest.KindFile:
		// A seeded file is not Bushi's alone: with other content it is the user's.
		return d.SeedIf == nil || manifest.HashBytes(data) == d.Hash, nil
	case manifest.KindJSON:
		obs, err := observe(d.Entry)
		return obs.Present && obs.Hash == d.Hash, err
	default:
		_, _, ok, err := findElementWhere(data, d.JSONPath, content.IsBushiHookCommand)
		return ok, wrap(d.File, err)
	}
}

func removeIfEmpty(path string) error {
	path, err := atomicfile.Target(path)
	if err != nil {
		return err
	}
	data, err := readOptional(path)
	if err != nil || data == nil || !emptyContainer(data) {
		return err
	}
	return os.Remove(path)
}

// pruneChanges deletes, innermost first, the containers Bushi created on path once they are empty.
func pruneChanges(e manifest.Entry, path []string) []jsonChange {
	var out []jsonChange
	for k := 0; k < e.NewContainers && k < len(path); k++ {
		p := path[:len(path)-k]
		out = append(out, jsonChange{e.File, func(doc []byte) ([]jsonedit.Op, error) {
			raw, ok, err := jsonedit.Get(doc, p)
			if err != nil || !ok || !emptyContainer(raw) {
				return nil, err
			}
			return []jsonedit.Op{jsonedit.DeleteOp(p)}, nil
		}})
	}
	return out
}

func emptyContainer(raw []byte) bool {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return false
	}
	switch x := v.(type) {
	case []any:
		return len(x) == 0
	case map[string]any:
		return len(x) == 0
	}
	return false
}

func newContainers(e manifest.Entry) (int, error) {
	containers := e.JSONPath
	switch e.Kind {
	case manifest.KindFile:
		return 0, nil
	case manifest.KindJSON:
		containers = e.JSONPath[:len(e.JSONPath)-1]
	}
	data, err := readOptional(e.File)
	if err != nil {
		return 0, err
	}
	n := 0
	for k := len(containers); k >= 1; k-- {
		if _, ok, err := jsonedit.Get(data, containers[:k]); err != nil || ok {
			return n, err
		}
		n++
	}
	return n, nil
}

// planBushiDir says uninstall deletes Bushi's whole directory, the user's config.json and hook.log included.
func planBushiDir(opts Options) {
	dir := filepath.Dir(manifest.Path(opts.Adapter.ConfigDir()))
	entries, _ := os.ReadDir(dir)
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	fmt.Fprintf(opts.Out, "%-16s %-28s %s (the whole directory: %s)\n", "remove", "bushi", dir, strings.Join(names, ", "))
}
