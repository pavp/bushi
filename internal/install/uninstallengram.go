package install

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/pavp/bushi/internal/manifest"
)

const pluginUninstallTimeout = 2 * time.Minute

func ownsPlugin(opts Options, m *manifest.Manifest) bool {
	return opts.Engram.Run != nil && m.Engram != nil && m.Engram.PluginOwned
}

func planEngramUninstall(opts Options, m *manifest.Manifest) {
	if ownsPlugin(opts, m) {
		fmt.Fprintf(opts.Out, "%-16s %-28s %s\n", "uninstall", "engram.plugin", strings.Join(opts.Adapter.EngramPluginUninstall(), " "))
	}
	planSetupKeys(opts, m)
}

// uninstallEngram never fails the uninstall: a failure is a warning with the command to finish by hand.
func uninstallEngram(opts Options, m *manifest.Manifest) {
	defer removeSetupKeys(opts, m)
	if !ownsPlugin(opts, m) {
		return
	}
	argv := opts.Adapter.EngramPluginUninstall()
	if _, err := opts.Engram.Run(context.Background(), argv, pluginUninstallTimeout); err != nil {
		fmt.Fprintf(opts.Out, "warning: could not uninstall the Engram plugin (%v); run: CLAUDE_CONFIG_DIR=%s %s\n", err, opts.Adapter.ConfigDir(), strings.Join(argv, " "))
	}
}
