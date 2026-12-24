package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/pavp/bushi/internal/agents/opencode"
	"github.com/pavp/bushi/internal/install"
	"github.com/pavp/bushi/internal/ops"
)

// openInstall asks which runtime to install for when both can take Bushi, else shows the plan of the one that can,
// with why the other is not offered.
func (m Model) openInstall() (tea.Model, tea.Cmd) {
	if m.status.Runtime == opencode.RuntimeID {
		// OpenCode may have been updated or removed since the menu read it.
		m.refresh()
	}
	m.other, m.installFrom, m.notOffered = m.ops.OtherRuntime(), nil, ops.InstallTarget{}
	switch {
	case m.other.Problem != "":
		m.notOffered = m.other
		return m.install(true)
	case m.other.Dir == "":
		return m.install(true)
	case m.status.RuntimeProblem != "":
		if m.doc.pending > 0 || m.reading {
			return m.install(true)
		}
		m.notOffered = ops.InstallTarget{Candidate: ops.Candidate{Runtime: m.status.Runtime}, Problem: m.status.RuntimeProblem, Command: opencode.InstallCommand}
		return m.installOther()
	}
	targets := m.installTargets()
	m.screen = installScreen
	m.installTo = slices.IndexFunc(targets, func(t ops.InstallTarget) bool { return !t.Installed })
	if m.installTo < 0 {
		m.installTo = slices.IndexFunc(targets, func(t ops.InstallTarget) bool { return t.Runtime != m.other.Runtime })
	}
	return m, nil
}

// installTargets are the menu's own target and the other runtime's, Claude Code first.
func (m Model) installTargets() []ops.InstallTarget {
	st := m.status
	own := ops.InstallTarget{Version: st.RuntimeVersion, Candidate: ops.Candidate{Dir: st.ConfigDir, Runtime: st.Runtime,
		Installed: st.Installed, Current: st.Current, Foreign: st.Foreign}}
	if own.Runtime == opencode.RuntimeID {
		return []ops.InstallTarget{m.other, own}
	}
	return []ops.InstallTarget{own, m.other}
}

func (m Model) installKey(k string) (tea.Model, tea.Cmd) {
	switch k {
	case "up", "k":
		m.installTo = 0
	case "down", "j":
		m.installTo = 1
	case "esc", "q":
		m.screen = menuScreen
	case "enter":
		if m.installTargets()[m.installTo].Runtime == m.other.Runtime {
			// A check or a model list still reads the install it started on; Select would move it mid-run.
			if m.doc.pending > 0 || m.reading {
				return m, nil
			}
			return m.installOther()
		}
		return m.install(true)
	}
	return m, nil
}

// installOther moves the menu to the other runtime's install and shows its plan.
func (m Model) installOther() (tea.Model, tea.Cmd) {
	from := ops.Candidate{Dir: m.status.ConfigDir, Runtime: m.status.Runtime}
	if m.statusErr = m.ops.Select(m.other.Candidate); m.statusErr != nil {
		m.screen = menuScreen
		return m, nil
	}
	m.installFrom = &from
	m.refresh()
	return m.install(true)
}

// leaveInstall points the menu back at the install it was on when the other runtime's was not made.
func (m *Model) leaveInstall() {
	if m.installFrom != nil {
		m.statusErr = m.ops.Select(*m.installFrom)
		m.installFrom = nil
		if m.statusErr == nil {
			m.refresh()
		}
	}
}

// installTargetState is what installing would find in a target and do to it.
func (m Model) installTargetState(t ops.InstallTarget) (string, lipgloss.Style) {
	s := m.st
	switch {
	case t.Installed && t.Foreign != "":
		return "● installed · " + runs(t.Runtime) + " another bushi", s.other
	case t.Installed && t.Current:
		return "● installed, current · repairs it", s.ok
	case t.Installed:
		return "● installed · written by an older bushi · updates it", s.warn
	case t.Runtime == opencode.RuntimeID:
		return "not installed · " + strings.TrimSpace(product(t.Runtime)+" "+t.Version) + " · experimental", s.dim
	}
	return "not installed", s.dim
}

func (m Model) viewInstallChoice() string {
	s, w, targets := m.st, m.contentWidth(), m.installTargets()
	// The board's columns are 150px and 220px, 18 and 26 cells; a state that does not fit goes under its row.
	const nameWidth = 18
	dirWidth, under := 26, false
	for _, t := range targets {
		dirWidth = max(dirWidth, lipgloss.Width(home(t.Dir))+2)
	}
	for _, t := range targets {
		state, _ := m.installTargetState(t)
		under = under || 2+nameWidth+dirWidth+lipgloss.Width(state) > w
	}
	var rows []string
	for i, t := range targets {
		on, mark, name := func(st lipgloss.Style) lipgloss.Style { return st }, "  ", s.ink
		if i == m.installTo {
			on, mark, name = func(st lipgloss.Style) lipgloss.Style { return st.Background(s.p.selected) }, "▸ ", s.accent.Bold(true)
		}
		fill := func(text string) string {
			text = ansi.Truncate(text, w, "…")
			return text + on(lipgloss.NewStyle()).Render(strings.Repeat(" ", max(w-lipgloss.Width(text), 0)))
		}
		state, look := m.installTargetState(t)
		row := on(s.accent).Render(mark) + on(name).Width(nameWidth).Render(product(t.Runtime))
		if under {
			rows = append(rows, fill(row+on(s.ink).Render(home(t.Dir))))
			for _, l := range strings.Split(ansi.Wordwrap(state, w-4, ""), "\n") {
				rows = append(rows, fill(on(look).Render("    "+l)))
			}
			continue
		}
		rows = append(rows, fill(row+on(s.ink).Width(dirWidth).Render(home(t.Dir))+on(look).Render(state)))
	}
	title := s.bold.Render("Install") + "  " + s.dim.Render("choose where")
	note := s.panel.Width(w).Render(s.dim.Render("Each runtime has its own skills, agents and models. Installing in one changes nothing in the other."))
	footer := s.footer(w, [2]string{"↑/↓", "move"}, [2]string{"enter", "show the plan"}, [2]string{"esc", "back"})
	question, list := s.ink.Render("Install Bushi for"), strings.Join(rows, "\n")
	// A terminal too short loses the blank lines and then the note. The margin adds one line above the view.
	view := strings.Join([]string{title, question, list, note, footer}, "\n\n")
	if m.height > 0 && lipgloss.Height(view) >= m.height {
		view = strings.Join([]string{title, question, list, note, footer}, "\n")
	}
	if m.height > 0 && lipgloss.Height(view) >= m.height {
		view = strings.Join([]string{title, question, list, footer}, "\n")
	}
	return view
}

// installNotes are what an install's plan or result says about OpenCode besides the files; changed tells
// whether the install wrote any.
func (m Model) installNotes(done, changed bool) []styledLine {
	s := m.st
	warning := func(text string) styledLine {
		return styledLine{s.warn, "● " + strings.ReplaceAll(fitWords(text, m.contentWidth()-2), "\n", "\n  ")}
	}
	switch {
	case !done && m.notOffered.Problem != "":
		name := product(m.notOffered.Runtime)
		return []styledLine{
			{},
			warning(name + " is not offered: " + strings.TrimPrefix(m.notOffered.Problem, name+" ") + "."),
			{s.dim, "  To add it, run this, then Install again:"},
			{s.ink, "  " + m.notOffered.Command},
			{},
		}
	case done && changed && m.status.Runtime == opencode.RuntimeID:
		return []styledLine{
			{},
			{s.ink, opencode.RestartNote},
			{},
			warning(opencode.ExperimentalNote),
			{s.dim, "After the restart, Doctor says whether the plugin has started."},
		}
	}
	return nil
}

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
