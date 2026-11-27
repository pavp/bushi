package install

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/pavp/bushi/internal/jsonedit"
	"github.com/pavp/bushi/internal/manifest"
)

// Uninstall removes only what the manifest proves Bushi wrote and still holds Bushi's content.
func Uninstall(opts Options) error {
	if _, err := os.Stat(manifest.Path(opts.Root.Dir)); errors.Is(err, fs.ErrNotExist) {
		fmt.Fprintf(opts.Out, "no Bushi install found in %s\n", opts.Root.Dir)
		return nil
	}
	if !opts.DryRun {
		release, _, err := lock(opts.Root.Dir)
		if err != nil {
			return err
		}
		defer release()
	}
	m, err := manifest.Load(opts.Root.Dir)
	if err != nil {
		return err
	}

	var changes []jsonChange
	var files []manifest.Entry
	for i := len(m.Artifacts) - 1; i >= 0; i-- {
		e := m.Artifacts[i]
		obs, err := observe(e)
		if err != nil {
			return err
		}
		action := "keep"
		switch {
		case !obs.Present:
			action = "gone"
		case !m.Owns(e.ID, obs.Hash):
		case e.Kind == manifest.KindFile:
			action = "remove"
			files = append(files, e)
		case e.Kind == manifest.KindJSON && e.Previous != nil && e.Previous.Present:
			action = "restore"
			changes = append(changes, setChange(e, e.Previous.Value))
		case e.Kind == manifest.KindJSON:
			action = "remove"
			changes = append(changes, deleteChange(e))
			changes = append(changes, pruneChanges(e, e.JSONPath[:len(e.JSONPath)-1])...)
		default:
			action = "remove"
			changes = append(changes, elementChange(e, nil))
			changes = append(changes, pruneChanges(e, e.JSONPath)...)
		}
		fmt.Fprintf(opts.Out, "%-16s %-28s %s\n", action, e.ID, e.File)
	}
	if opts.DryRun {
		return nil
	}
	if err := applyJSON(changes); err != nil {
		return err
	}
	for _, e := range files {
		if err := os.Remove(e.File); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		dir := filepath.Dir(e.File)
		for k := 0; k < e.NewDirs && os.Remove(dir) == nil; k++ {
			dir = filepath.Dir(dir)
		}
	}
	if err := os.RemoveAll(filepath.Dir(manifest.Path(opts.Root.Dir))); err != nil {
		return err
	}
	fmt.Fprintln(opts.Out, "Restart running Claude Code sessions so they drop Bushi's settings and output style.")
	return nil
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
