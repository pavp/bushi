package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/pavp/bushi/internal/ops"
)

const selectNote = "u upgrades this bushi and refreshes its installs. Installs of another bushi are never changed."

// openSelector starts on the install selector when the shell names no config directory, its default
// has no Bushi and the record lists several other installs, the count openOnlyRecorded opens at one.
func (m *Model) openSelector() {
	s := m.status
	if m.statusErr != nil || s.Installed || s.ShellNamesDir || len(s.Recorded) < 2 {
		return
	}
	m.screen = selectScreen
	order := m.selectOrder()
	at := slices.IndexFunc(order, func(i int) bool { return s.Candidates[i].Installed })
	if at < 0 {
		at = max(slices.IndexFunc(order, func(i int) bool { return opens(s.Candidates[i]) }), 0)
	}
	m.pick = 0
	if at < len(order) {
		m.pick = order[at]
	}
}

// opens reports that a candidate can be opened: an install, or the shell's target to install in.
func opens(c ops.Candidate) bool { return c.Installed || c.Shell }

// selectGroup is one of the selector's headings and the candidates listed under it, by index.
type selectGroup struct {
	head    string
	members []int
}

// selectGroups sorts the candidates by the bushi their hooks run: this bushi's installs, then each other
// bushi's, then the directories without Bushi, the shell's target first; each in the record's order.
// Empty groups are left out.
func (m Model) selectGroups() []selectGroup {
	s, st := m.st, m.status
	var own, shell, without []int
	var binaries []string
	var others [][]int
	for i, c := range st.Candidates {
		switch {
		case !c.Installed && c.Shell:
			shell = append(shell, i)
		case !c.Installed:
			without = append(without, i)
		case c.Foreign == "":
			own = append(own, i)
		default:
			k := slices.Index(binaries, c.Foreign)
			if k < 0 {
				k, binaries, others = len(binaries), append(binaries, c.Foreign), append(others, nil)
			}
			others[k] = append(others[k], i)
		}
	}
	var groups []selectGroup
	if len(own) > 0 {
		about := st.Version
		if st.Binary != "" {
			about += " · " + home(runPath(st.Binary))
		}
		groups = append(groups, selectGroup{s.bold.Render("this bushi") + s.dim.Render("  "+about), own})
	}
	for k, b := range binaries {
		groups = append(groups, selectGroup{s.dim.Bold(true).Render("other bushi") + s.dim.Render("  "+home(b)), others[k]})
	}
	without = append(shell, without...)
	if len(without) > 0 {
		groups = append(groups, selectGroup{s.dim.Bold(true).Render("without Bushi"), without})
	}
	return groups
}

// selectOrder is the candidates' indexes in the order the selector lists them; the cursor moves along it,
// so it never rests on a heading.
func (m Model) selectOrder() []int {
	var order []int
	for _, g := range m.selectGroups() {
		order = append(order, g.members...)
	}
	return order
}

func (m Model) selectKey(k string) (tea.Model, tea.Cmd) {
	cands := m.status.Candidates
	switch k {
	case "q", "esc":
		if m.switching {
			m.screen, m.switching = menuScreen, false
			return m, nil
		}
		return m.quit()
	case "up", "k", "down", "j":
		order := m.selectOrder()
		if len(order) == 0 {
			return m, nil
		}
		at := slices.Index(order, m.pick)
		if k == "up" || k == "k" {
			at = max(at-1, 0)
		} else {
			at = min(at+1, len(order)-1)
		}
		m.pick = order[max(at, 0)]
	case "u":
		m.screen, m.upgradeCancel, m.upgradeFrom = upgradeScreen, m.update == updateCurrent && !m.engramOnly(), selectScreen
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

// upgradeKeyLabel is what the selector's u does: upgrade to a release that is out, else refresh the installs.
func (m Model) upgradeKeyLabel() string {
	if m.update == updateAvailable {
		return "upgrade to " + m.report.Latest.String()
	}
	return "refresh installs"
}

func (m Model) viewSelect() string {
	s, w, st := m.st, m.contentWidth(), m.status
	// The artboard's directory column is 220px, 26 cells at its 14px monospace. SelectByBinary draws 240px,
	// but 28 cells would cut its longest state at the 100-column content width.
	dirWidth := 26
	for _, c := range st.Candidates {
		dirWidth = max(dirWidth, lipgloss.Width(home(c.Dir))+2)
	}
	// The directory column leaves the status at least half the row.
	dirWidth = min(dirWidth, max((w-2)/2, 4))
	shell := "This shell has CLAUDE_CONFIG_DIR unset (" + home(st.ShellDir) + ")."
	if st.ShellNamesDir {
		shell = "This shell has CLAUDE_CONFIG_DIR=" + home(st.ShellDir) + "."
	}
	intro := installsRecorded(m.recorded()) + " in " + home(st.RecordPath) + ". " + shell
	leave := [2]string{"q", "quit"}
	if m.switching {
		leave = [2]string{"esc", "back"}
	}
	groups := m.selectGroups()
	// rows are the groups' lines, a blank line between groups unless gaps is false, and the line the
	// highlight is on.
	rows := func(gaps bool) (lines []string, pick int) {
		for g, grp := range groups {
			if g > 0 && gaps {
				lines = append(lines, "")
			}
			lines = append(lines, "  "+ansi.Truncate(grp.head, max(w-2, 0), "…"))
			for _, i := range grp.members {
				if i == m.pick {
					pick = len(lines)
				}
				lines = append(lines, m.candidateRow(st.Candidates[i], i == m.pick, w, dirWidth))
			}
		}
		return lines, pick
	}
	footer := s.footer(w, [2]string{"↑/↓", "move"}, [2]string{"enter", "open"}, [2]string{"u", m.upgradeKeyLabel()}, leave)
	// A terminal too short for the full layout loses, in turn, the blank lines, the note and the
	// intro's wrapped lines, then the lines furthest from the highlight, so the keys stay on screen.
	var view string
	for compact := 0; compact <= 3; compact++ {
		text := s.dim.Width(w).Render(intro)
		if compact == 3 {
			text = s.dim.Render(ansi.Truncate(intro, w, "…"))
		}
		lines, pick := rows(compact == 0)
		parts := []string{s.bold.Render("bushi") + " " + s.dim.Render(st.Version), s.ink.Render("Choose an install") + "\n" + text, strings.Join(lines, "\n")}
		if compact < 2 {
			parts = append(parts, s.panel.Width(w).Render(s.dim.Render(selectNote)))
		}
		sep := "\n\n"
		if compact > 0 {
			sep = "\n"
		}
		view = strings.Join(append(parts, footer), sep)
		// The margin adds one line above the view.
		over := strings.Count(view, "\n") + 2 - m.height
		if m.height == 0 || over <= 0 {
			break
		}
		if compact == 3 {
			keep := max(len(lines)-over, 1)
			start := min(max(pick-keep/2, 0), len(lines)-keep)
			parts[2] = strings.Join(lines[start:start+keep], "\n")
			view = strings.Join(append(parts, footer), sep)
		}
	}
	return view
}

// candidateRow is one install: cursor, directory and its state in the home screen's colours. Every
// segment carries the highlight itself, as styles.row does.
func (m Model) candidateRow(c ops.Candidate, selected bool, w, dirWidth int) string {
	s := m.st
	state, look := "○ directory missing; doctor can prune it", s.dim
	switch {
	case c.Installed && c.Foreign != "":
		state, look = "● installed · hooks run another bushi", s.other
	case c.Installed && c.Current:
		state, look = "● installed, current", s.ok
	case c.Installed:
		state, look = "● installed · written by an older bushi; upgrade or install refreshes it", s.warn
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
