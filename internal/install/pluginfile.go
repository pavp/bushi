package install

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/pavp/bushi/internal/engram"
	"github.com/pavp/bushi/internal/manifest"
)

const pluginFileID = "engram.plugin"

func ownedPluginFile(m *manifest.Manifest) *manifest.Entry {
	if m.Engram == nil {
		return nil
	}
	if i := slices.IndexFunc(m.Engram.Keys, func(e manifest.Entry) bool { return e.ID == pluginFileID }); i >= 0 {
		return &m.Engram.Keys[i]
	}
	return nil
}

// pluginFileAction is what install does with the plugin at target: create, update, keep for one of Bushi's changed by
// hand, or nothing for a current one and for the user's own.
func pluginFileAction(target string, b engram.Binary, m *manifest.Manifest) (string, error) {
	obs, err := observe(manifest.Entry{Kind: manifest.KindFile, File: target})
	owned := ownedPluginFile(m)
	switch {
	case err != nil:
		return "", err
	case !obs.Present:
		return "create", nil
	case owned == nil || obs.Hash == owned.Hash && m.Engram.SetupVersion == b.Version:
		return "", nil
	case obs.Hash != owned.Hash:
		return "keep", nil
	}
	return "update", nil
}

func planPluginFile(opts Options, target string, b engram.Binary, m *manifest.Manifest) {
	if action, err := pluginFileAction(target, b, m); err == nil && action != "" {
		fmt.Fprintf(opts.Out, "%-16s %-28s %s\n", action, pluginFileID, target)
	}
}

// ensurePluginFile never fails the install, as every Engram step.
func ensurePluginFile(ctx context.Context, opts Options, target string, b engram.Binary, m *manifest.Manifest) {
	action, err := pluginFileAction(target, b, m)
	if err == nil && action == "keep" {
		fmt.Fprintf(opts.Out, "warning: %s was changed by hand, so it stays as it is; delete it and run %s to get the one of engram %s\n", target, opts.Adapter.InstallCommand(), b.Version)
	}
	if err == nil && (action == "" || action == "keep") {
		return
	}
	var plugin []byte
	if err == nil {
		plugin, err = fetchPluginFile(ctx, opts, b)
	}
	if err == nil {
		err = writeOwnedFile(target, plugin)
	}
	if err != nil {
		fmt.Fprintf(opts.Out, "warning: could not add the Engram plugin (%v); memory stays unavailable until it succeeds: run %s again\n", err, opts.Adapter.InstallCommand())
		return
	}
	if m.Engram == nil {
		m.Engram = &manifest.Engram{}
	}
	m.Engram.SetupVersion = b.Version
	hash := manifest.HashBytes(plugin)
	if owned := ownedPluginFile(m); owned != nil {
		owned.Hash = hash
		return
	}
	m.Engram.Keys = append(m.Engram.Keys, manifest.Entry{ID: pluginFileID, Kind: manifest.KindFile, File: target, Hash: hash, NewDirs: newParents(target, m)})
}

func fetchPluginFile(ctx context.Context, opts Options, b engram.Binary) ([]byte, error) {
	scratch, err := os.MkdirTemp("", "bushi-engram-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(scratch)
	_, setup, copied := opts.Adapter.EngramPluginFile(b.Path, scratch)
	if _, err := opts.Engram.Run(ctx, setup, setupTimeout); err != nil {
		return nil, err
	}
	return os.ReadFile(copied)
}

// newParents is 1 when this install or an earlier one created target's directory for a file of Bushi's, whose own
// removal leaves it while target is there.
func newParents(target string, m *manifest.Manifest) int {
	dir := filepath.Dir(target)
	for _, e := range m.Known() {
		rel, err := filepath.Rel(dir, filepath.Dir(e.File))
		if e.Kind == manifest.KindFile && err == nil && rel != "." && !strings.HasPrefix(rel, "..") && e.NewDirs > strings.Count(rel, string(filepath.Separator))+1 {
			return 1
		}
	}
	return 0
}
