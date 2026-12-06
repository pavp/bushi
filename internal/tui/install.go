package tui

import (
	tea "charm.land/bubbletea/v2"

	"github.com/pavp/bushi/internal/install"
)

// install shows the plan with a dry run and then runs for real, as Uninstall does.
func (m Model) install(dryRun bool) (tea.Model, tea.Cmd) {
	m.planning = dryRun
	m.question = "Proceed with this install? [y/N]"
	if m.status.Foreign != "" {
		m.question = "Switch " + home(m.status.ConfigDir) + " to this bushi? [y/N]"
	}
	m.onYes = func(m Model) (tea.Model, tea.Cmd) { return m.install(false) }
	return m.run("install", func(w *lineWriter) (string, error) {
		return "", m.ops.Install(install.Options{DryRun: dryRun, Out: w})
	})
}
