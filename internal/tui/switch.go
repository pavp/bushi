package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// switchField is the switch confirm's label column: the canvas board's 140px at 8.4px a cell.
const switchField = 16

// switchesHooks tells whether the screen is the Install confirm of an install whose hooks run another
// bushi, which installing switches to this one.
func (m Model) switchesHooks() bool {
	return m.screen == confirmScreen && m.running == "install" && m.status.Foreign != ""
}

// hooksRun is the row naming the other bushi an install's hooks run.
func (m Model) hooksRun() string {
	return m.st.dim.Width(switchField).Render("Hooks run") + m.st.other.Render(home(m.status.Foreign))
}

// switchSummary is the Install confirm on another bushi's install: who runs its hooks now and after, the
// plan's counts and the question. A terminal too short for it loses the blank lines, then lines from the top.
func (m Model) switchSummary(p planFiles, warns []styledLine, footer string) string {
	s, w := m.st, m.contentWidth()
	// The panel's border and padding take 4 columns.
	valueWidth := max(w-4-switchField, 10)
	row := func(label, v string) string {
		return s.dim.Width(switchField).Render(label) + ansi.Truncate(v, valueWidth, "…")
	}
	changes := p.counts(false, false)
	if changes == "" {
		changes = "nothing to change"
	}
	panel := s.panel.Width(w).Render(strings.Join([]string{
		ansi.Truncate(m.hooksRun(), w-4, "…"),
		row("After install", s.ink.Render(home(runPath(m.status.Binary)))+"  "+s.dim.Render("this bushi, "+m.status.Version)),
		row("Changes", s.ink.Render(changes)),
	}, "\n"))
	note := []string{s.ink.Render(fitWords("This install belongs to another bushi. Installing switches its hooks to this bushi; later upgrades of this bushi refresh it too.", w))}
	for _, l := range warns {
		note = append(note, l.style.Render(fitWords(l.text, w)))
	}
	// Each line is rendered alone: lipgloss pads a block to its widest line, which would push [y/N] off it.
	asked := strings.Split(fitWords(m.question, w), "\n")
	for i, l := range asked {
		if q, ok := strings.CutSuffix(l, "[y/N]"); ok && i == len(asked)-1 {
			asked[i] = s.ink.Render(q) + s.dim.Render("[y/N]")
		} else {
			asked[i] = s.ink.Render(l)
		}
	}
	question := strings.Join(asked, "\n")
	build := func(blank string) string {
		parts := []string{m.title(m.running, ""), panel, strings.Join(note, "\n"), question, footer}
		return strings.Join(parts, "\n"+blank)
	}
	view := build("\n")
	// The margin adds one line above the view.
	if m.height == 0 || strings.Count(view, "\n") < m.height-1 {
		return view
	}
	all := strings.Split(build(""), "\n")
	return strings.Join(all[max(len(all)-(m.height-1), 0):], "\n")
}
