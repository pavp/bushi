package tui

import (
	"path/filepath"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/pavp/bushi/internal/selfupdate"
)

// upgradeKey answers the Upgrade confirm screen; confirming hands over to bushi upgrade once the menu exits.
func (m Model) upgradeKey(k string) (tea.Model, tea.Cmd) {
	switch k {
	case "left", "h", "right", "l", "tab":
		m.upgradeCancel = !m.upgradeCancel
	case "enter":
		if !m.upgradeCancel {
			m.upgrade = true
			return m.quit()
		}
		m.screen = menuScreen
	case "esc", "q":
		m.screen = menuScreen
	}
	return m, nil
}

func (m Model) viewUpgrade() string {
	s, w := m.st, m.contentWidth()
	installed := m.status.Version
	if via := m.upgradeMethod(); via != "" {
		installed += "  " + s.dim.Render(via)
	}
	var latest string
	switch m.update {
	case updateChecking:
		latest = s.dim.Render("checking")
	case updateUnverified:
		latest = s.dim.Render("could not verify")
	case updateAvailable:
		latest = s.accent.Bold(true).Render(m.report.Latest.String())
	case updateCurrent:
		latest = s.ink.Render(m.report.Latest.String()) + "  " + s.dim.Render("up to date")
	default:
		latest = s.ink.Render(m.report.Latest.String())
	}
	const field = 12
	// The panel's border and padding take 4 columns.
	valueWidth := max(w-4-field, 10)
	line := func(label, v string) string {
		return s.dim.Width(field).Render(label) + ansi.Truncate(v, valueWidth, "…")
	}
	action, then := "Upgrade now", "re-renders every recorded install with the new version"
	note := "Bushi closes this menu and runs the upgrade in the terminal; run bushi again to reopen the menu."
	if m.update == updateCurrent {
		action, then = "Refresh installs", "updates engram and re-renders every recorded install"
		note = "Bushi is up to date. Refresh installs closes this menu and runs in the terminal; run bushi again to reopen the menu."
	}
	panel := s.panel.Width(w).Render(strings.Join([]string{
		line("Installed", installed), line("Latest", latest), line("Then", then),
	}, "\n"))
	now, cancel := s.primary.Render("▸ "+action), s.dim.Padding(0, 1).Render("Cancel")
	if m.upgradeCancel {
		now, cancel = s.dim.Padding(0, 1).Render(action), s.primary.Render("▸ Cancel")
	}
	return s.bold.Render("Upgrade bushi") + "\n\n" + panel + "\n\n" + lipgloss.NewStyle().Width(w).Render(note) + "\n\n" + now + "  " + cancel + "\n\n" +
		s.footer(w, [2]string{"←/→", "choose"}, [2]string{"enter", "confirm"}, [2]string{"esc", "back"})
}

// upgradeMethod says how bushi was installed and where, once the update check has found out.
func (m Model) upgradeMethod() string {
	in := m.report.Installed
	var via string
	switch in.Method {
	case selfupdate.Brew:
		via = "via Homebrew"
	case selfupdate.Release:
		via = "via a release download"
	case selfupdate.Manual:
		via = "installed by hand"
	}
	if via != "" && in.Resolved != "" {
		via += " · " + runPath(in.Resolved)
	}
	return via
}

// runPath is the path the user runs: Homebrew's bin link rather than the Cellar file it resolves to.
func runPath(resolved string) string {
	if i := strings.Index(resolved, "/Cellar/bushi/"); i >= 0 {
		return filepath.Join(resolved[:i], "bin", "bushi")
	}
	return resolved
}
