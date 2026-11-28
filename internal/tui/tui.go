// Package tui is a thin layer over the operations the CLI commands call: no logic of its own.
package tui

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/pavp/bushi/internal/ops"
)

var menu = []string{"Install", "Upgrade", "Uninstall", "Doctor", "Models", "Quit"}

type Model struct {
	ops       ops.Ops
	status    ops.Status
	statusErr error
	cursor    int
}

func New(o ops.Ops) Model {
	s, err := o.Status()
	return Model{ops: o, status: s, statusErr: err}
}

func (m Model) Init() tea.Cmd { return nil }

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	k, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return m, nil
	}
	switch k.String() {
	case "q", "ctrl+c", "esc":
		return m, tea.Quit
	case "up", "k":
		m.cursor = max(m.cursor-1, 0)
	case "down", "j":
		m.cursor = min(m.cursor+1, len(menu)-1)
	case "enter":
		if menu[m.cursor] == "Quit" {
			return m, tea.Quit
		}
	}
	return m, nil
}

func (m Model) View() tea.View {
	var b strings.Builder
	fmt.Fprintf(&b, "bushi %s\n", m.status.Version)
	switch {
	case m.statusErr != nil:
		fmt.Fprintf(&b, "could not read the install: %v\n", m.statusErr)
	case !m.status.Installed:
		fmt.Fprintf(&b, "%s: not installed\n", m.status.ConfigDir)
	case !m.status.Current:
		fmt.Fprintf(&b, "%s: installed by another bushi version; run install\n", m.status.ConfigDir)
	default:
		fmt.Fprintf(&b, "%s: installed\n", m.status.ConfigDir)
	}
	b.WriteString("\n")
	for i, item := range menu {
		cursor := "  "
		if i == m.cursor {
			cursor = "> "
		}
		fmt.Fprintf(&b, "%s%s\n", cursor, item)
	}
	v := tea.NewView(b.String())
	v.AltScreen = true
	return v
}
