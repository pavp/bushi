package install

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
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

// lastInstall reports whether no other install with a manifest remains in the record; a non-empty
// runtimeID ignores the installs of other runtimes.
func lastInstall(opts Options, record *globalrecord.Record, runtimeID string) bool {
	for _, i := range record.Installs {
		if runtimeID != "" && i.Runtime != "" && i.Runtime != runtimeID {
			continue
		}
		if !globalrecord.SameDir(i.ConfigDir, opts.Adapter.ConfigDir()) && manifestExists(i.ConfigDir) {
			return false
		}
	}
	return true
}

// modeToRestore returns the previous mode when this uninstall is its runtime's last one and the record holds it.
func modeToRestore(opts Options, record *globalrecord.Record) (string, bool) {
	if opts.Engram.Run == nil || opts.Engram.ModeFile == "" || record == nil || !lastInstall(opts, record, opts.Adapter.RuntimeID()) {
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
	planRestoreMode(opts, record)
	planRemoveEngram(opts, m, record)
}

// planRestoreMode reads the mode file as restoreMode will, so the plan names what will really happen.
func planRestoreMode(opts Options, record *globalrecord.Record) {
	prev, ok := modeToRestore(opts, record)
	if !ok {
		return
	}
	slug := opts.Adapter.RuntimeID()
	action, detail := "restore", prev
	switch current, err := engram.ReadMode(opts.Engram.ModeFile, slug); {
	case err != nil:
		action, detail = "keep", fmt.Sprintf("%v; run: engram setup %s --protocol=%s", err, slug, prev)
	case current == "":
		action, detail = "keep", fmt.Sprintf("%s holds no mode for %s; %s is not restored", opts.Engram.ModeFile, slug, prev)
	case current != "slim":
		action, detail = "keep", current+"; no longer slim, left as it is"
	}
	fmt.Fprintf(opts.Out, "%-16s %-28s %s\n", action, "engram.protocol-mode."+slug, detail)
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
	modeOK = restoreMode(opts, record)
	removeEmptyCreatedFiles(opts, m)
	return true, modeOK
}

// removeEmptyCreatedFiles deletes the files engram setup created once nothing is left in them.
func removeEmptyCreatedFiles(opts Options, m *manifest.Manifest) {
	if m.Engram == nil {
		return
	}
	for _, f := range m.Engram.CreatedFiles {
		if data, err := os.ReadFile(f); err != nil || !holdsNoData(data) {
			continue
		}
		if err := os.Remove(f); err != nil {
			fmt.Fprintf(opts.Out, "warning: could not remove %s, which engram setup created (%v)\n", f, err)
		}
	}
}

// holdsNoData reports a JSON object whose members are all empty objects or arrays, apart from a numeric
// "version": what Claude Code leaves in .claude.json and the plugin registry once their last entry goes.
func holdsNoData(data []byte) bool {
	var doc map[string]any
	if json.Unmarshal(data, &doc) != nil {
		return false
	}
	for k, v := range doc {
		switch v := v.(type) {
		case map[string]any:
			if len(v) == 0 {
				continue
			}
		case []any:
			if len(v) == 0 {
				continue
			}
		case float64:
			if k == "version" {
				continue
			}
		}
		return false
	}
	return true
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

// byHand is argv as the user would type it; one that starts with env already names its directory.
func byHand(opts Options, argv []string) string {
	cmd := strings.Join(argv, " ")
	if argv[0] == "env" {
		return cmd
	}
	return "CLAUDE_CONFIG_DIR=" + opts.Adapter.ConfigDir() + " " + cmd
}

func uninstallPlugin(opts Options, m *manifest.Manifest) bool {
	if !ownsPlugin(opts, m) {
		return true
	}
	argv := opts.Adapter.EngramPluginUninstall()
	if _, err := opts.Engram.Run(context.Background(), argv, pluginUninstallTimeout); err != nil {
		fmt.Fprintf(opts.Out, "warning: could not uninstall the Engram plugin (%v); run: %s\n", err, byHand(opts, argv))
		return false
	}
	return true
}
