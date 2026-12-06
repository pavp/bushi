package tui

import (
	"image/color"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// palette follows the design canvas: one vermilion accent on ink, with light-terminal twins so text
// stays readable when the terminal reports a light background.
type palette struct {
	ink, dim, rule, accent, onAccent, ok, warn, fail, pinned, selected color.Color
	// other marks an install whose hooks run another bushi.
	other color.Color
}

func newPalette(dark bool) palette {
	ld := lipgloss.LightDark(dark)
	c := lipgloss.Color
	return palette{
		ink:      ld(c("#1b1c21"), c("#ebe6d8")),
		dim:      ld(c("#6b6759"), c("#9a9585")),
		rule:     ld(c("#d6d3ca"), c("#2f313a")),
		accent:   ld(c("#c8401f"), c("#f0603f")),
		onAccent: ld(c("#ffffff"), c("#0e0f13")),
		ok:       ld(c("#2f7a3a"), c("#8fc896")),
		warn:     ld(c("#8a5d00"), c("#e6b65c")),
		fail:     ld(c("#b3261e"), c("#ff8a96")),
		pinned:   ld(c("#2c5aa0"), c("#9fbdf0")),
		selected: ld(c("#ece9e1"), c("#23252d")),
		other:    ld(c("#3b6a99"), c("#8fb4d8")),
	}
}

type styles struct {
	p                                              palette
	ink, bold, dim, accent, ok, warn, fail, pinned lipgloss.Style
	other, primary, panel                          lipgloss.Style
}

func newStyles(dark bool) styles {
	p := newPalette(dark)
	fg := func(c color.Color) lipgloss.Style { return lipgloss.NewStyle().Foreground(c) }
	return styles{
		p:       p,
		ink:     fg(p.ink),
		bold:    fg(p.ink).Bold(true),
		dim:     fg(p.dim),
		accent:  fg(p.accent),
		ok:      fg(p.ok),
		warn:    fg(p.warn),
		fail:    fg(p.fail),
		pinned:  fg(p.pinned),
		other:   fg(p.other),
		primary: lipgloss.NewStyle().Foreground(p.onAccent).Background(p.accent).Bold(true).Padding(0, 1),
		panel:   lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(p.rule).Padding(0, 1),
	}
}

// footer is every screen's last block: a rule, then each key with what it does.
func (s styles) footer(width int, keys ...[2]string) string {
	parts := make([]string, len(keys))
	for i, k := range keys {
		parts[i] = s.dim.Render(k[1])
		if k[0] != "" {
			parts[i] = s.ink.Render(k[0]) + " " + parts[i]
		}
	}
	// Keys that do not fit on one line move to the next, so none is cut off on a narrow terminal.
	sep := s.dim.Render(" • ")
	var lines []string
	line := ""
	for _, p := range parts {
		switch {
		case line == "":
			line = p
		case lipgloss.Width(line+sep+p) <= width:
			line += sep + p
		default:
			lines, line = append(lines, line), p
		}
	}
	lines = append(lines, line)
	rule := lipgloss.NewStyle().Foreground(s.p.rule).Render(strings.Repeat("─", width))
	return rule + "\n" + strings.Join(lines, "\n")
}

// row lays out one selectable line: cursor, label and a dim note, highlighted when selected. Every
// segment carries the highlight itself, since a styled segment's reset would end an outer background.
func (s styles) row(width int, selected bool, label, note string, labelWidth int) string {
	note = ansi.Truncate(note, max(width-2-labelWidth, 0), "…")
	if !selected {
		return "  " + s.ink.Width(labelWidth).Render(label) + s.dim.Render(note)
	}
	bg := s.p.selected
	line := s.accent.Background(bg).Render("▸ ") +
		s.accent.Bold(true).Background(bg).Width(labelWidth).Render(label) +
		s.dim.Background(bg).Render(note)
	return line + lipgloss.NewStyle().Background(bg).Render(strings.Repeat(" ", max(width-lipgloss.Width(line), 0)))
}
