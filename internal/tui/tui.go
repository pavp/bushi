// Package tui is a thin layer over the operations the CLI commands call: no logic of its own.
package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/pavp/bushi/internal/install"
	"github.com/pavp/bushi/internal/ops"
)

var menu = []string{"Install", "Upgrade", "Uninstall", "Doctor", "Models", "Quit"}

type screen int

const (
	menuScreen screen = iota
	runScreen
	resultScreen
	uninstallScreen
	confirmScreen
)

type Model struct {
	ops       ops.Ops
	status    ops.Status
	statusErr error
	cursor    int
	screen    screen
	running   string
	op        *operation
	lines     []string
	result    doneMsg
	height    int
	// removeEngram is the one-shot --remove-engram box, cleared each time Uninstall opens.
	removeEngram bool
	planning     bool
}

func New(o ops.Ops) Model {
	m := Model{ops: o}
	m.status, m.statusErr = o.Status()
	return m
}

func (m Model) Init() tea.Cmd { return nil }

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.height = msg.Height
	case lineMsg:
		m.lines = append(m.lines, string(msg))
		return m, m.op.next()
	case doneMsg:
		m.screen, m.result, m.op = resultScreen, msg, nil
		if m.planning && msg.err == nil {
			m.screen = confirmScreen
		}
		m.planning = false
	case tea.KeyPressMsg:
		return m.key(msg.String())
	}
	return m, nil
}

func (m Model) key(k string) (tea.Model, tea.Cmd) {
	switch m.screen {
	case runScreen:
		return m, nil
	case resultScreen:
		if k == "enter" || k == "esc" || k == "q" {
			m.screen, m.lines = menuScreen, nil
			m.status, m.statusErr = m.ops.Status()
		}
		return m, nil
	case uninstallScreen:
		switch k {
		case "space", "x":
			m.removeEngram = !m.removeEngram
		case "enter":
			m.planning = true
			return m.uninstall(true)
		case "esc", "q":
			m.screen = menuScreen
		}
		return m, nil
	case confirmScreen:
		if k == "y" {
			return m.uninstall(false)
		}
		m.screen, m.lines = menuScreen, nil
		return m, nil
	}
	switch k {
	case "q", "ctrl+c", "esc":
		return m, tea.Quit
	case "up", "k":
		m.cursor = max(m.cursor-1, 0)
	case "down", "j":
		m.cursor = min(m.cursor+1, len(menu)-1)
	case "enter":
		return m.choose(menu[m.cursor])
	}
	return m, nil
}

func (m Model) choose(item string) (tea.Model, tea.Cmd) {
	switch item {
	case "Quit":
		return m, tea.Quit
	case "Uninstall":
		m.screen, m.removeEngram = uninstallScreen, false
		return m, nil
	case "Install":
		return m.run("install", func(w *lineWriter) (string, error) {
			return "", m.ops.Install(install.Options{Out: w})
		})
	case "Doctor":
		return m.run("doctor", func(w *lineWriter) (string, error) {
			report, err := m.ops.Doctor(false)
			if err != nil {
				return "", err
			}
			report.WriteText(w)
			if report.Failed() {
				return "doctor found problems", nil
			}
			return "", nil
		})
	}
	return m, nil
}

// uninstall shows the plan with a dry run and then runs for real, so no lock is held while the user reads it.
func (m Model) uninstall(dryRun bool) (tea.Model, tea.Cmd) {
	opts := install.Options{DryRun: dryRun, RemoveEngram: m.removeEngram}
	return m.run("uninstall", func(w *lineWriter) (string, error) {
		opts.Out = w
		return "", m.ops.Uninstall(opts)
	})
}

func (m Model) run(name string, op func(w *lineWriter) (string, error)) (tea.Model, tea.Cmd) {
	m.screen, m.running, m.lines = runScreen, name, nil
	m.op = start(op)
	return m, m.op.next()
}

func (m Model) View() tea.View {
	var b strings.Builder
	switch m.screen {
	case menuScreen:
		m.viewMenu(&b)
	case uninstallScreen:
		box := " "
		if m.removeEngram {
			box = "x"
		}
		fmt.Fprintf(&b, "Uninstall Bushi from %s\n\n", m.status.ConfigDir)
		fmt.Fprintf(&b, "[%s] also remove engram (only when this is the last Bushi install)\n\n", box)
		b.WriteString("space toggles; enter shows the plan; esc goes back\n")
	default:
		m.viewRun(&b)
	}
	v := tea.NewView(b.String())
	v.AltScreen = true
	return v
}

func (m Model) viewMenu(b *strings.Builder) {
	fmt.Fprintf(b, "bushi %s\n", m.status.Version)
	switch {
	case m.statusErr != nil:
		fmt.Fprintf(b, "could not read the install: %v\n", m.statusErr)
	case !m.status.Installed:
		fmt.Fprintf(b, "%s: not installed\n", m.status.ConfigDir)
	case !m.status.Current:
		fmt.Fprintf(b, "%s: installed by another bushi version; run install\n", m.status.ConfigDir)
	default:
		fmt.Fprintf(b, "%s: installed\n", m.status.ConfigDir)
	}
	b.WriteString("\n")
	for i, item := range menu {
		cursor := "  "
		if i == m.cursor {
			cursor = "> "
		}
		fmt.Fprintf(b, "%s%s\n", cursor, item)
	}
}

func (m Model) viewRun(b *strings.Builder) {
	lines := m.lines
	if room := m.height - 3; m.height > 0 && len(lines) > room {
		lines = lines[len(lines)-max(room, 1):]
	}
	for _, l := range lines {
		fmt.Fprintln(b, l)
	}
	b.WriteString("\n")
	switch {
	case m.screen == runScreen:
		fmt.Fprintf(b, "%s running; wait for it to finish\n", m.running)
	case m.screen == confirmScreen:
		b.WriteString("Proceed with this uninstall? [y/N]\n")
	case m.result.err != nil:
		fmt.Fprintf(b, "%s failed: %v; enter returns to the menu\n", m.running, m.result.err)
	case m.result.summary != "":
		fmt.Fprintf(b, "%s; enter returns to the menu\n", m.result.summary)
	default:
		fmt.Fprintf(b, "%s finished; enter returns to the menu\n", m.running)
	}
}
