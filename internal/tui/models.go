package tui

import (
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/pavp/bushi/internal/config"
	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/install"
)

const (
	inheritChoice = "inherit (reset the override)"
	otherChoice   = "other model ID"
)

// choices lists what the model picker offers; validation stays in core and runs at apply.
func (m Model) choices() []string {
	out := []string{inheritChoice}
	for _, c := range m.models.Catalog {
		out = append(out, c.ID)
	}
	return append(out, otherChoice)
}

// current is an agent's override as staged, or as saved when nothing is staged for it.
func (m Model) current(i int) config.AgentOverride {
	a := m.models.Agents[i]
	if o, ok := m.staged[a.Name]; ok {
		return o
	}
	return a.Override
}

// changes are the staged overrides that differ from the saved ones, in agent order.
func (m Model) changes() []install.AgentChange {
	var out []install.AgentChange
	for i, a := range m.models.Agents {
		if o := m.current(i); o != a.Override {
			out = append(out, install.AgentChange{Name: a.Name, Override: o})
		}
	}
	return out
}

// levels are the efforts a model takes: every level for the session model and for IDs the catalog lacks.
func (m Model) levels(model string) []string {
	if model == "" {
		return content.EffortLevels
	}
	base, _, _ := strings.Cut(model, "[")
	i := slices.IndexFunc(m.models.Catalog, func(c content.Model) bool { return c.ID == base })
	if i < 0 {
		return content.EffortLevels
	}
	return m.models.Catalog[i].Efforts
}

func (m Model) alias(model string) bool {
	i := slices.IndexFunc(m.models.Catalog, func(c content.Model) bool { return c.ID == model })
	return i >= 0 && m.models.Catalog[i].Alias
}

func (m Model) stage(i int, o config.AgentOverride) Model {
	staged := maps.Clone(m.staged)
	if staged == nil {
		staged = map[string]config.AgentOverride{}
	}
	staged[m.models.Agents[i].Name] = o
	m.staged, m.notice = staged, ""
	return m
}

// backToModels reopens the table on fresh models after a run, keeping what is staged only when it failed.
func (m Model) backToModels() Model {
	if m.result.err == nil {
		m.staged = nil
		m.models, m.modelsErr = m.ops.Models()
	}
	m.screen, m.notice = agentsScreen, ""
	return m
}

// cycle moves the selected agent's effort through the levels its model supports, starting at high.
func (m Model) cycle(step int) Model {
	o := m.current(m.agent)
	ls := m.levels(o.Model)
	if len(ls) == 0 {
		m.notice = o.Model + " has no effort setting"
		return m
	}
	i := slices.Index(ls, o.Effort)
	if i < 0 {
		i = max(slices.Index(ls, "high"), 0)
	} else {
		i = (i + step + len(ls)) % len(ls)
	}
	o.Effort = ls[i]
	return m.stage(m.agent, o)
}

// chooseModel stages a model for the selected agent and keeps its effort within what the model takes.
func (m Model) chooseModel(model string) Model {
	o := config.AgentOverride{Model: model, Effort: m.current(m.agent).Effort}
	ls := m.levels(model)
	switch {
	case model == "" || len(ls) == 0:
		o.Effort = ""
	case !slices.Contains(ls, o.Effort):
		o.Effort = ls[len(ls)-1]
		if slices.Contains(ls, "high") {
			o.Effort = "high"
		}
	}
	m = m.stage(m.agent, o)
	m.screen = agentsScreen
	return m
}

func (m Model) modelsKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	k := msg.String()
	switch m.screen {
	case typeScreen:
		switch {
		case k == "esc":
			m.screen, m.sel = modelScreen, 0
		case k == "backspace" && m.typed != "":
			_, size := utf8.DecodeLastRuneInString(m.typed)
			m.typed = m.typed[:len(m.typed)-size]
		case k == "enter" && m.typed != "":
			return m.chooseModel(m.typed), nil
		case msg.Text != "" && k != "enter":
			m.typed += msg.Text
		}
	case modelScreen:
		switch k {
		case "up", "k":
			m.sel = max(m.sel-1, 0)
		case "down", "j":
			m.sel = min(m.sel+1, len(m.choices())-1)
		case "esc", "q":
			m.screen = agentsScreen
		case "enter":
			switch choice := m.choices()[m.sel]; choice {
			case inheritChoice:
				return m.chooseModel(""), nil
			case otherChoice:
				m.typed, m.screen = "", typeScreen
			default:
				return m.chooseModel(choice), nil
			}
		}
	case reviewScreen:
		switch k {
		case "enter":
			m.planning = true
			return m.applyAgents(true)
		case "esc", "q":
			m.screen = agentsScreen
		}
	default:
		return m.tableKey(k)
	}
	return m, nil
}

func (m Model) tableKey(k string) (tea.Model, tea.Cmd) {
	n := len(m.models.Agents)
	leaving := m.leaving
	m.leaving = false
	if n == 0 {
		if k == "esc" || k == "q" {
			m.screen = menuScreen
		}
		return m, nil
	}
	switch k {
	case "up", "k":
		m.agent, m.notice = (m.agent+n-1)%n, ""
	case "down", "j":
		m.agent, m.notice = (m.agent+1)%n, ""
	case "left", "h":
		m = m.cycle(-1)
	case "right", "l":
		m = m.cycle(1)
	case "r":
		m = m.stage(m.agent, config.AgentOverride{})
	case "R":
		for i := range m.models.Agents {
			m = m.stage(i, config.AgentOverride{})
		}
	case "enter":
		m.screen, m.sel = modelScreen, max(slices.Index(m.choices(), m.current(m.agent).Model), 0)
	case "a":
		if len(m.changes()) == 0 {
			m.notice = "nothing to apply yet"
			return m, nil
		}
		m.screen = reviewScreen
	case "esc", "q":
		if c := len(m.changes()); c > 0 && !leaving {
			m.leaving, m.notice = true, fmt.Sprintf("esc: %d staged change(s) would be lost; press esc again to leave", c)
			return m, nil
		}
		m.screen = menuScreen
	}
	return m, nil
}

// applyAgents runs every staged change in one install, a dry run first.
func (m Model) applyAgents(dryRun bool) (tea.Model, tea.Cmd) {
	changes := m.changes()
	m.question = "Apply these changes? [y/N]"
	m.onYes = func(m Model) (tea.Model, tea.Cmd) { return m.applyAgents(false) }
	return m.run("models", func(w *lineWriter) (string, error) {
		return "", m.ops.Install(install.Options{DryRun: dryRun, Agents: changes, Out: w})
	})
}

// describeOverride is an override as the table's "was" line shows it.
func describeOverride(o config.AgentOverride) string {
	model := o.Model
	if model == "" {
		model = "session model"
	}
	if o.Effort != "" {
		return model + " · " + o.Effort
	}
	return model
}

func (m Model) viewModels(b *strings.Builder) {
	if m.modelsErr != nil {
		fmt.Fprintf(b, "could not read the agent models: %v\n\nesc goes back\n", m.modelsErr)
		return
	}
	switch m.screen {
	case agentsScreen:
		b.WriteString(margin(m.viewTable()))
		return
	case reviewScreen:
		b.WriteString(margin(m.viewReview()))
		return
	case modelScreen:
		fmt.Fprintf(b, "Model for %s\n", m.models.Agents[m.agent].Name)
	case typeScreen:
		fmt.Fprintf(b, "Model ID for %s: %s_\n\nenter continues; esc goes back\n", m.models.Agents[m.agent].Name, m.typed)
		return
	}
	b.WriteString("\n")
	for i, c := range m.choices() {
		cursor := "  "
		if i == m.sel {
			cursor = "> "
		}
		fmt.Fprintf(b, "%s%s\n", cursor, c)
	}
	b.WriteString("\nenter chooses; esc goes back\n")
}

// The table's columns: cursor, agent and effort have fixed widths; the model takes the rest.
const (
	agentColumn  = 16
	effortColumn = 12
)

func (m Model) viewTable() string {
	s, w := m.st, m.contentWidth()
	left := s.bold.Render("Models") + "  " + s.dim.Render(home(m.status.ConfigDir))
	badge := ""
	switch n := len(m.changes()); n {
	case 0:
	case 1:
		badge = s.accent.Render("1 change staged")
	default:
		badge = s.accent.Render(fmt.Sprintf("%d changes staged", n))
	}
	lines := []string{spread(w, left, badge)}
	if m.models.Warning != "" {
		lines = append(lines, s.warn.Render(ansi.Truncate("warning: "+m.models.Warning, w, "…")))
	}
	modelColumn := max(w-2-agentColumn-effortColumn, 10)
	header := s.dim.Render("  " + pad("Agent", agentColumn) + pad("Model", modelColumn) + "Effort")
	lines = append(lines, "", header)
	for i, a := range m.models.Agents {
		o, sel := m.current(i), i == m.agent
		on := func(st lipgloss.Style) lipgloss.Style {
			if sel {
				return st.Background(s.p.selected)
			}
			return st
		}
		mark := "  "
		if sel {
			mark = "▸ "
		}
		model, kind, tone := o.Model, "pinned", s.pinned
		switch {
		case o.Model == "":
			model, kind, tone = "session model", "default", s.dim
		case m.alias(o.Model):
			kind, tone = "tracks latest", s.accent
		}
		modelText := ansi.Truncate(model, max(modelColumn-len(kind)-3, 4), "…")
		effort := "‹ " + o.Effort + " ›"
		switch {
		case o.Model != "" && len(m.levels(o.Model)) == 0:
			effort = "n/a"
		case o.Effort == "":
			effort = "—"
		}
		row := on(s.accent).Render(mark) + on(s.ink).Width(agentColumn).Render(a.Name) +
			on(tone.Bold(true)).Render(modelText) + on(s.dim).Width(modelColumn-lipgloss.Width(modelText)).Render("  "+kind) +
			on(s.ink).Render(effort)
		if sel {
			row += lipgloss.NewStyle().Background(s.p.selected).Render(strings.Repeat(" ", max(w-lipgloss.Width(row), 0)))
		}
		lines = append(lines, row)
		if sel && a.Role != "" {
			lines = append(lines, s.dim.Render("    "+ansi.Truncate(a.Role, w-4, "…")))
		}
		if o != a.Override {
			lines = append(lines, s.warn.Render("    ● was "+describeOverride(a.Override)))
		}
	}
	if m.notice != "" {
		lines = append(lines, "", s.warn.Render(m.notice))
	}
	lines = append(lines, "", s.footer(w, [2]string{"↑/↓", "agent"}, [2]string{"enter", "model"}, [2]string{"←/→", "effort"},
		[2]string{"r", "reset"}, [2]string{"R", "reset all"}, [2]string{"a", "review"}, [2]string{"esc", "back"}))
	return strings.Join(lines, "\n")
}

// viewReview lists each staged change old to new, checks it against the catalog and says what the run writes.
func (m Model) viewReview() string {
	s, w := m.st, m.contentWidth()
	changes := m.changes()
	lines := []string{spread(w, s.bold.Render("Review changes"), s.accent.Render(fmt.Sprintf("%d staged", len(changes)))), ""}
	var problems []string
	for _, c := range changes {
		var was config.AgentOverride
		for _, a := range m.models.Agents {
			if a.Name == c.Name {
				was = a.Override
			}
		}
		lines = append(lines, ansi.Truncate("  "+s.ink.Width(agentColumn).Render(c.Name)+s.dim.Render(describeOverride(was))+
			s.dim.Render("  →  ")+s.accent.Render(describeOverride(c.Override)), w, "…"))
		warnings, err := content.CheckOverride(m.models.Catalog, c.Override.Model, c.Override.Effort)
		if err != nil {
			problems = append(problems, s.fail.Render("✗ "+c.Name+": "+err.Error()))
		}
		for _, wn := range warnings {
			problems = append(problems, s.warn.Render("● "+c.Name+": "+wn))
		}
	}
	if len(problems) == 0 {
		problems = []string{s.ok.Render("✓ Every override is valid for the catalog")}
	}
	dir := m.status.ConfigDir
	lines = append(append(lines, ""), problems...)
	lines = append(lines, s.dim.Render(ansi.Wordwrap(fmt.Sprintf("One install run rewrites the agent files in %s and saves %s.",
		home(filepath.Join(dir, "agents")), home(config.Path(dir))), w, "")))
	lines = append(lines, "", s.footer(w, [2]string{"enter", "dry run"}, [2]string{"esc", "back to the table"}))
	return strings.Join(lines, "\n")
}

func pad(s string, width int) string {
	return s + strings.Repeat(" ", max(width-lipgloss.Width(s), 0))
}
