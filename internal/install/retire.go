package install

import (
	"fmt"

	"github.com/pavp/bushi/internal/globalrecord"
	"github.com/pavp/bushi/internal/manifest"
)

func retiringEngram(opts Options, memory bool, m *manifest.Manifest) bool {
	return !memory && opts.Engram.Run != nil && m.Engram != nil
}

func planRetire(opts Options, memory bool, m *manifest.Manifest, record *globalrecord.Record) {
	if !retiringEngram(opts, memory, m) {
		return
	}
	fmt.Fprintf(opts.Out, "%-16s %-28s %s\n", "retire", "engram", "opted out; the engram binary stays")
	planEngramUninstall(opts, m, record)
}

// retireEngram undoes what Bushi's setup did in this config directory when the user opts out of Engram,
// with the same steps uninstall uses; the binary is never removed here.
func retireEngram(opts Options, memory bool, m *manifest.Manifest, record *globalrecord.Record) {
	if !retiringEngram(opts, memory, m) {
		return
	}
	fmt.Fprintf(opts.Out, "%-16s %-28s %s\n", "retire", "engram", "opted out; the engram binary stays")
	uninstallPlugin(opts, m)
	removeSetupKeys(opts, m)
	restoreMode(opts, record)
	m.Engram = nil
}
