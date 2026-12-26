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
	planEngramUninstall(opts, m, record, false)
}

// retireEngram undoes what Bushi's setup did in this config directory when the user opts out of Engram,
// with the same steps uninstall uses; the binary is never removed here. The manifest keeps the Engram
// state until the plugin uninstall succeeds, so the next run retries it; its setup version goes, since
// the setup keys are gone and opting back in must run engram setup again.
func retireEngram(opts Options, memory bool, m *manifest.Manifest, record *globalrecord.Record) {
	if !retiringEngram(opts, memory, m) {
		return
	}
	fmt.Fprintf(opts.Out, "%-16s %-28s %s\n", "retire", "engram", "opted out; the engram binary stays")
	for _, e := range m.Engram.Keys {
		if e.Kind == manifest.KindFile && keyAction(e) == "keep" {
			fmt.Fprintf(opts.Out, "%-16s %-28s %s\n", "keep", e.ID, e.File)
		}
	}
	if pluginOK, _ := releaseEngram(opts, m, record); pluginOK {
		m.Engram = nil
	} else {
		m.Engram.SetupVersion = ""
	}
}
