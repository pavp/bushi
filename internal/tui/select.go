package tui

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/pavp/bushi/internal/ops"
)

const selectNote = "The highlight starts on the first install whose directory exists. With one install recorded, this screen is skipped and Home says which install it opened."

// openSelector starts on the install selector when the shell names no config directory, its default
// has no Bushi and the record lists several other installs, the count openOnlyRecorded opens at one.
func (m *Model) openSelector() {
	s := m.status
	if m.statusErr != nil || s.Installed || s.ShellNamesDir || len(s.Recorded) < 2 {
		return
	}
	m.screen = selectScreen
	m.pick = slices.IndexFunc(s.Candidates, func(c ops.Candidate) bool { return c.Installed })
	if m.pick < 0 {
		m.pick = max(slices.IndexFunc(s.Candidates, opens), 0)
	}
}

// opens reports that a candidate can be opened: an install, or the shell's target to install in.
func opens(c ops.Candidate) bool { return c.Installed || c.Shell }

func (m Model) selectKey(k string) (tea.Model, tea.Cmd) {
	cands := m.status.Candidates
	switch k {
	case "q", "esc":
		if m.switching {
			m.screen, m.switching = menuScreen, false
			return m, nil
		}
		return m.quit()
	case "ctrl+c":
		return m.quit()
	case "up", "k":
		m.pick = max(m.pick-1, 0)
	case "down", "j":
		m.pick = min(m.pick+1, len(cands)-1)
	case "enter":
		if m.pick >= len(cands) || !opens(cands[m.pick]) {
			return m, nil
		}
		m.statusErr = m.ops.Select(cands[m.pick].Dir)
		if m.statusErr == nil {
			m.refresh()
		}
		m.screen, m.cursor, m.switching = menuScreen, m.suggestedIndex(), false
	}
	return m, nil
}

func (m Model) viewSelect() string {
	s, w, st := m.st, m.contentWidth(), m.status
	// The artboard's directory column is 220px, 26 cells at its 14px monospace.
	recorded, dirWidth := 0, 26
	for _, c := range st.Candidates {
		if c.Recorded {
			recorded++
		}
		dirWidth = max(dirWidth, lipgloss.Width(home(c.Dir))+2)
	}
	// The directory column leaves the status at least half the row.
	dirWidth = min(dirWidth, max((w-2)/2, 4))
	shell := "This shell has CLAUDE_CONFIG_DIR unset (" + home(st.ShellDir) + ")."
	if st.ShellNamesDir {
		shell = "This shell has CLAUDE_CONFIG_DIR=" + home(st.ShellDir) + "."
	}
	intro := fmt.Sprintf("%d installs recorded in %s. %s", recorded, home(st.RecordPath), shell)
	leave := [2]string{"q", "quit"}
	if m.switching {
		leave = [2]string{"esc", "back"}
	}
	rows := make([]string, len(st.Candidates))
	for i, c := range st.Candidates {
		rows[i] = m.candidateRow(c, i == m.pick, w, dirWidth)
	}
	return s.bold.Render("bushi") + " " + s.dim.Render(st.Version) + "\n\n" +
		s.ink.Render("Choose an install") + "\n" + s.dim.Width(w).Render(intro) + "\n\n" +
		strings.Join(rows, "\n") + "\n\n" +
		s.panel.Width(w).Render(s.dim.Render(selectNote)) + "\n\n" +
		s.footer(w, [2]string{"↑/↓", "move"}, [2]string{"enter", "open"}, leave)
}

// candidateRow is one install: cursor, directory and its state in the home screen's colours. Every
// segment carries the highlight itself, as styles.row does.
func (m Model) candidateRow(c ops.Candidate, selected bool, w, dirWidth int) string {
	s := m.st
	state, look := "○ directory missing; doctor can prune it", s.dim
	switch {
	case c.Installed && c.Current:
		state, look = "● installed, current", s.ok
	case c.Installed:
		state, look = "● installed by another bushi version", s.warn
	case c.Shell:
		state = "not installed · this shell · install here"
	}
	dir, dirLook := ansi.Truncate(home(c.Dir), dirWidth-2, "…"), s.ink
	if !opens(c) {
		dirLook = s.dim
	}
	state = ansi.Truncate(state, max(w-2-dirWidth, 0), "…")
	if !selected {
		return "  " + dirLook.Width(dirWidth).Render(dir) + look.Render(state)
	}
	bg := s.p.selected
	line := s.accent.Background(bg).Render("▸ ") +
		s.accent.Bold(true).Background(bg).Width(dirWidth).Render(dir) +
		look.Background(bg).Render(state)
	return line + lipgloss.NewStyle().Background(bg).Render(strings.Repeat(" ", max(w-lipgloss.Width(line), 0)))
}
