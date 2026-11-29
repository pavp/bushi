package install

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/pavp/bushi/internal/engram"
	"github.com/pavp/bushi/internal/globalrecord"
	"github.com/pavp/bushi/internal/manifest"
)

const pluginUninstallTimeout = 2 * time.Minute

func ownsPlugin(opts Options, m *manifest.Manifest) bool {
	return opts.Engram.Run != nil && m.Engram != nil && m.Engram.PluginOwned
}

// lastInstall reports whether no other install with a manifest remains in the record.
func lastInstall(opts Options, record *globalrecord.Record) bool {
	for _, i := range record.Installs {
		if !globalrecord.SameDir(i.ConfigDir, opts.Adapter.ConfigDir()) && manifestExists(i.ConfigDir) {
			return false
		}
	}
	return true
}

// modeToRestore returns the previous mode when this uninstall is the last one and the record holds it.
func modeToRestore(opts Options, record *globalrecord.Record) (string, bool) {
	if opts.Engram.Run == nil || opts.Engram.ModeFile == "" || record == nil || !lastInstall(opts, record) {
		return "", false
	}
	prev, ok := record.Engram.PreviousProtocolMode[opts.Adapter.RuntimeID()]
	return prev, ok
}

func planEngramUninstall(opts Options, m *manifest.Manifest, record *globalrecord.Record) {
	if ownsPlugin(opts, m) {
		fmt.Fprintf(opts.Out, "%-16s %-28s %s\n", "uninstall", "engram.plugin", strings.Join(opts.Adapter.EngramPluginUninstall(), " "))
	}
	planSetupKeys(opts, m)
	if prev, ok := modeToRestore(opts, record); ok {
		fmt.Fprintf(opts.Out, "%-16s %-28s %s\n", "restore", "engram.protocol-mode."+opts.Adapter.RuntimeID(), prev)
	}
	planRemoveEngram(opts, m, record)
}

// uninstallEngram never fails the uninstall: a failure is a warning with the command to finish by hand.
func uninstallEngram(opts Options, m *manifest.Manifest, record *globalrecord.Record) {
	pluginOK, modeOK := releaseEngram(opts, m, record)
	removeEngramBinary(opts, record, pluginOK, modeOK)
}

// releaseEngram undoes what setup did in this config directory. A plugin that could not be uninstalled
// still runs, so its enabledPlugins entry, the slim mode and the recorded previous mode stay.
func releaseEngram(opts Options, m *manifest.Manifest, record *globalrecord.Record) (pluginOK, modeOK bool) {
	pluginOK = uninstallPlugin(opts, m)
	removeSetupKeys(opts, m, pluginOK)
	if !pluginOK {
		if prev, ok := modeToRestore(opts, record); ok {
			slug := opts.Adapter.RuntimeID()
			fmt.Fprintf(opts.Out, "the Engram protocol mode for %s stays slim while the Engram plugin is installed; after removing the plugin, run: engram setup %s --protocol=%s\n", slug, slug, prev)
		}
		return false, false
	}
	return true, restoreMode(opts, record)
}

// restoreMode runs last because the plugin uninstall and key removal need the mode left alone until then.
func restoreMode(opts Options, record *globalrecord.Record) bool {
	prev, ok := modeToRestore(opts, record)
	if !ok {
		return true
	}
	slug := opts.Adapter.RuntimeID()
	restored, current, err := engram.RestoreMode(opts.Engram.ModeFile, slug, prev)
	switch {
	case err != nil:
		fmt.Fprintf(opts.Out, "warning: could not restore the Engram protocol mode (%v); run: engram setup %s --protocol=%s\n", err, slug, prev)
		return false
	case !restored && current != "":
		fmt.Fprintf(opts.Out, "the Engram protocol mode for %s is no longer slim; left as it is (%s)\n", slug, current)
	case !restored:
		fmt.Fprintf(opts.Out, "warning: %s holds no Engram protocol mode for %s, so it was not restored to %s; run: engram setup %s --protocol=%s\n", opts.Engram.ModeFile, slug, prev, slug, prev)
	}
	delete(record.Engram.PreviousProtocolMode, slug)
	return true
}

func uninstallPlugin(opts Options, m *manifest.Manifest) bool {
	if !ownsPlugin(opts, m) {
		return true
	}
	argv := opts.Adapter.EngramPluginUninstall()
	if _, err := opts.Engram.Run(context.Background(), argv, pluginUninstallTimeout); err != nil {
		fmt.Fprintf(opts.Out, "warning: could not uninstall the Engram plugin (%v); run: CLAUDE_CONFIG_DIR=%s %s\n", err, opts.Adapter.ConfigDir(), strings.Join(argv, " "))
		return false
	}
	return true
}
