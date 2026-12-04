package tui

import (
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
	default:
		latest = s.ink.Render(m.report.Latest.String())
	}
	const field = 12
	// The panel's border and padding take 4 columns.
	valueWidth := max(w-4-field, 10)
	line := func(label, v string) string {
		return s.dim.Width(field).Render(label) + ansi.Truncate(v, valueWidth, "…")
	}
	panel := s.panel.Width(w).Render(strings.Join([]string{
		line("Installed", installed), line("Latest", latest), line("Then", "re-renders every recorded install with the new version"),
	}, "\n"))
	note := lipgloss.NewStyle().Width(w).Render("Bushi closes this menu, runs the upgrade in the terminal and starts the new version.")
	now, cancel := s.primary.Render("▸ Upgrade now"), s.dim.Padding(0, 1).Render("Cancel")
	if m.upgradeCancel {
		now, cancel = s.dim.Padding(0, 1).Render("Upgrade now"), s.primary.Render("▸ Cancel")
	}
	return s.bold.Render("Upgrade bushi") + "\n\n" + panel + "\n\n" + note + "\n\n" + now + "  " + cancel + "\n\n" +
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
		via += " · " + in.Resolved
	}
	return via
}
