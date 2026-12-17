package tui

import (
	"context"
	"fmt"
	"io"
	"path/filepath"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/pavp/bushi/internal/ops"
	"github.com/pavp/bushi/internal/selfupdate"
)

// upgradeKey answers the Upgrade confirm screen; confirming runs the upgrade on the run screen.
func (m Model) upgradeKey(k string) (tea.Model, tea.Cmd) {
	switch k {
	case "left", "h", "right", "l", "tab":
		m.upgradeCancel = !m.upgradeCancel
	case "enter":
		if !m.upgradeCancel {
			return m.runUpgrade()
		}
		m.screen = m.upgradeFrom
	case "esc", "q":
		m.screen = m.upgradeFrom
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
	action, note := "Upgrade now", "Bushi upgrades here and reopens this menu on the new version."
	switch {
	case m.engramOnly():
		action, note = "Upgrade engram", fmt.Sprintf("Bushi is up to date. Upgrade engram installs engram %s and refreshes installs here.", m.report.Engram.To)
	case m.update == updateCurrent:
		action, note = "Refresh installs", "Bushi is up to date. Refresh installs runs here and shows its result in this menu."
	}
	var refreshes, skips []string
	for _, c := range m.status.Candidates {
		switch {
		case !c.Recorded || !c.Installed:
		case c.Foreign == "":
			refreshes = append(refreshes, home(c.Dir))
		default:
			skips = append(skips, s.ink.Render(home(c.Dir))+"  "+s.dim.Render("hooks run "+home(c.Foreign)))
		}
	}
	refreshed := s.ink.Render(strings.Join(refreshes, ", "))
	if len(refreshes) == 0 {
		refreshed = s.dim.Render("none")
	}
	rows := []string{line("Installed", installed), line("Latest", latest)}
	if m.report.Engram != nil {
		rows = append(rows, line("Engram", s.ink.Render(m.report.Engram.From+" → "+m.report.Engram.To)))
	}
	rows = append(rows, line("Refreshes", refreshed))
	if len(skips) > 0 {
		rows = append(rows, line("Skips", strings.Join(skips, ", ")))
	}
	panel := s.panel.Width(w).Render(strings.Join(rows, "\n"))
	now, cancel := s.primary.Render("▸ "+action), s.dim.Padding(0, 1).Render("Cancel")
	if m.upgradeCancel {
		now, cancel = s.dim.Padding(0, 1).Render(action), s.primary.Render("▸ Cancel")
	}
	return s.bold.Render("Upgrade bushi") + "\n\n" + panel + "\n\n" + lipgloss.NewStyle().Width(w).Render(note) + "\n\n" + now + "  " + cancel + "\n\n" +
		s.footer(w, [2]string{"←/→", "choose"}, [2]string{"enter", "confirm"}, [2]string{"esc", "back"})
}

// handoff carries a replaced binary's handoff from the upgrade's goroutine; the done message that follows
// its write is what the program loop reads it after.
type handoff struct{ run func() error }

// runUpgrade runs Upgrade on the run screen. A replaced binary closes the menu for the new one; any
// other outcome ends on the result, its summary written by upgradeSummary.
func (m Model) runUpgrade() (tea.Model, tea.Cmd) {
	h, from := &handoff{}, m.status.Version
	m.handoff = h
	return m.run("upgrade", func(w *lineWriter) (string, error) {
		started := time.Now()
		u, err := m.ops.Upgrade(w)
		if err != nil {
			return fmt.Sprintf("bushi stays at %s.", from), err
		}
		h.run = u.Handoff
		return upgradeSummary(u, time.Since(started)), nil
	})
}

// AfterUpgrade is the replaced binary's menu: it opens on the run screen while converge updates the
// installs and ends on the upgrade's result; leaving it opens the menu as New does. converge runs before
// the start-up rules, so the installs update under the shell's CLAUDE_CONFIG_DIR.
func AfterUpgrade(o ops.Ops, converge func(out io.Writer) (ops.Upgraded, error)) Model {
	m := Model{ops: o, st: newStyles(true), afterUpgrade: true}
	m.check, m.cancelCheck = context.WithTimeout(context.Background(), checkTimeout)
	next, _ := m.run("upgrade", func(w *lineWriter) (string, error) {
		started := time.Now()
		u, err := converge(w)
		if err != nil {
			return fmt.Sprintf("bushi %s is installed; run bushi upgrade again to update the installs.", u.To), err
		}
		return upgradeSummary(u, time.Since(started)), nil
	})
	return next.(Model)
}

// upgradeSummary is the upgrade result's lines, the status line first. A tab starts a line's detail,
// which a short terminal leaves out.
func upgradeSummary(u ops.Upgraded, took time.Duration) string {
	if u.Reason != "" {
		return "● Bushi cannot upgrade this install: " + u.Reason + "\nRun: " + u.Command
	}
	head := fmt.Sprintf("Installs refreshed in %d s", int(took.Seconds()))
	if u.From != "" {
		head = fmt.Sprintf("Upgraded bushi %s → %s", u.From, u.To)
	}
	lines := []string{"✓ " + head}
	if len(u.Failed) > 0 {
		lines = []string{fmt.Sprintf("✗ %s; %d of %d installs failed", head, len(u.Failed), len(u.Failed)+len(u.Converged))}
		for _, f := range u.Failed {
			lines = append(lines, fmt.Sprintf("✗ %s: %v", home(f.Dir), f.Err))
		}
	}
	if n := len(u.Converged); n > 0 {
		dirs := make([]string, n)
		for i, d := range u.Converged {
			dirs[i] = home(d)
		}
		noun := "installs"
		if n == 1 {
			noun = "install"
		}
		lines = append(lines, fmt.Sprintf("%d %s updated\t: %s", n, noun, strings.Join(dirs, ", ")))
	}
	if n := len(u.Skipped); n > 0 {
		dirs := make([]string, n)
		for i, s := range u.Skipped {
			dirs[i] = fmt.Sprintf("%s (hooks run %s)", home(s.Dir), home(s.Binary))
		}
		noun := "installs"
		if n == 1 {
			noun = "install"
		}
		lines = append(lines, fmt.Sprintf("%d %s skipped\t: %s", n, noun, strings.Join(dirs, ", ")))
	}
	if u.EngramFrom != u.EngramTo {
		lines = append(lines, fmt.Sprintf("engram %s → %s", u.EngramFrom, u.EngramTo))
	}
	for _, n := range u.Notes {
		lines = append(lines, "● "+n)
	}
	if u.From != "" {
		lines = append(lines, "Restart your Claude Code sessions: running ones keep the old hooks and engram.")
	}
	return strings.Join(lines, "\n")
}

// upgradeLines are the result's lines as the summary shows them, styled by their mark.
func (m Model) upgradeLines() []styledLine {
	s := m.st
	var out []styledLine
	if m.result.err != nil {
		out = append(out, styledLine{s.fail.Bold(true), fmt.Sprintf("✗ Upgrade failed: %v", m.result.err)})
	}
	for _, l := range strings.Split(m.result.summary, "\n") {
		text, detail, _ := strings.Cut(l, "\t")
		if !m.compact() {
			text += detail
		}
		switch {
		case text == "":
			continue
		case strings.HasPrefix(text, "✓ "):
			out = append(out, styledLine{s.ok.Bold(true), text})
		case strings.HasPrefix(text, "✗ "):
			out = append(out, styledLine{s.fail.Bold(true), text})
		case strings.HasPrefix(text, "● "):
			out = append(out, styledLine{s.warn, text})
		case strings.Contains(text, " skipped"):
			out = append(out, styledLine{s.dim, text})
		default:
			out = append(out, styledLine{s.ink, text})
		}
	}
	return out
}

// upgradeSummaryView is the upgrade result with its summary in place of the log.
func (m Model) upgradeSummaryView(footer string) string {
	title := m.title("upgrade", "")
	if m.compact() {
		title = m.st.bold.Render("Upgrade")
	}
	return m.fitSummary(title, m.upgradeLines(), nil, nil, footer)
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
