package tui

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/pavp/bushi/internal/config"
	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/install"
)

const (
	inheritChoice  = "inherit (reset the override)"
	otherChoice    = "other model ID"
	noEffortChoice = "no effort"
)

// choices lists what the current models screen offers; validation stays in core and runs at apply.
func (m Model) choices() []string {
	switch m.screen {
	case agentsScreen:
		var out []string
		for _, a := range m.models.Agents {
			out = append(out, a.Name)
		}
		return out
	case modelScreen:
		out := []string{inheritChoice}
		for _, c := range m.models.Catalog {
			out = append(out, c.ID)
		}
		return append(out, otherChoice)
	case effortScreen:
		if m.freeID {
			return append(slices.Clone(m.efforts), noEffortChoice)
		}
		return m.efforts
	}
	return nil
}

func (m Model) modelsKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	k := msg.String()
	if m.screen == typeScreen {
		switch {
		case k == "esc":
			m.screen, m.sel = modelScreen, 0
		case k == "backspace" && m.typed != "":
			_, size := utf8.DecodeLastRuneInString(m.typed)
			m.typed = m.typed[:len(m.typed)-size]
		case k == "enter" && m.typed != "":
			m.pending = config.AgentOverride{Model: m.typed}
			m.screen, m.sel, m.efforts, m.freeID = effortScreen, 0, content.EffortLevels, true
		case msg.Text != "" && k != "enter":
			m.typed += msg.Text
		}
		return m, nil
	}
	switch k {
	case "up", "k":
		m.sel = max(m.sel-1, 0)
	case "down", "j":
		m.sel = max(min(m.sel+1, len(m.choices())-1), 0)
	case "esc", "q":
		m.sel = 0
		switch m.screen {
		case agentsScreen:
			m.screen = menuScreen
		case modelScreen, reviewScreen:
			m.screen = agentsScreen
		case effortScreen:
			m.screen = modelScreen
		}
	case "enter":
		return m.modelsEnter()
	}
	return m, nil
}

func (m Model) modelsEnter() (tea.Model, tea.Cmd) {
	c := m.choices()
	if m.screen == reviewScreen {
		m.planning = true
		return m.applyAgent(true)
	}
	if len(c) == 0 {
		return m, nil
	}
	choice := c[m.sel]
	m.sel = 0
	switch m.screen {
	case agentsScreen:
		m.agent, m.screen = slices.Index(c, choice), modelScreen
	case modelScreen:
		switch choice {
		case inheritChoice:
			m.pending, m.screen = config.AgentOverride{}, reviewScreen
		case otherChoice:
			m.typed, m.screen = "", typeScreen
		default:
			m.pending, m.freeID = config.AgentOverride{Model: choice}, false
			i := slices.IndexFunc(m.models.Catalog, func(c content.Model) bool { return c.ID == choice })
			m.efforts, m.screen = m.models.Catalog[i].Efforts, effortScreen
			if len(m.efforts) == 0 {
				m.screen = reviewScreen
			}
		}
	case effortScreen:
		if choice != noEffortChoice {
			m.pending.Effort = choice
		}
		m.screen = reviewScreen
	}
	return m, nil
}

// applyAgent runs the config set/reset path: install with the agent change, a dry run first.
func (m Model) applyAgent(dryRun bool) (tea.Model, tea.Cmd) {
	change := install.AgentChange{Name: m.models.Agents[m.agent].Name, Override: m.pending}
	m.question = "Apply this change? [y/N]"
	m.onYes = func(m Model) (tea.Model, tea.Cmd) { return m.applyAgent(false) }
	return m.run("models", func(w *lineWriter) (string, error) {
		if err := m.ops.Install(install.Options{DryRun: dryRun, Agents: []install.AgentChange{change}, Out: w}); err != nil || dryRun {
			return "", err
		}
		return change.Name + ": " + change.Override.Describe(), nil
	})
}

func (m Model) viewModels(b *strings.Builder) {
	if m.modelsErr != nil {
		fmt.Fprintf(b, "could not read the agent models: %v\n\nesc goes back\n", m.modelsErr)
		return
	}
	name := ""
	if m.agent < len(m.models.Agents) {
		name = m.models.Agents[m.agent].Name
	}
	switch m.screen {
	case agentsScreen:
		b.WriteString("Agent models\n")
		if m.models.Warning != "" {
			fmt.Fprintf(b, "warning: %s\n", m.models.Warning)
		}
	case modelScreen:
		fmt.Fprintf(b, "Model for %s\n", name)
	case effortScreen:
		fmt.Fprintf(b, "Effort for %s with model %s\n", name, m.pending.Model)
	case typeScreen:
		fmt.Fprintf(b, "Model ID for %s: %s_\n\nenter continues; esc goes back\n", name, m.typed)
		return
	case reviewScreen:
		fmt.Fprintf(b, "%s: %s\n\nenter shows the plan; esc goes back\n", name, m.pending.Describe())
		return
	}
	b.WriteString("\n")
	for i, c := range m.choices() {
		cursor := "  "
		if i == m.sel {
			cursor = "> "
		}
		if m.screen == agentsScreen {
			c = fmt.Sprintf("%-16s %s", c, m.models.Agents[i].Override.Describe())
		}
		fmt.Fprintf(b, "%s%s\n", cursor, c)
	}
	b.WriteString("\nenter chooses; esc goes back\n")
}
