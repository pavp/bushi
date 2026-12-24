package tui

import (
	"fmt"
	"maps"
	"math"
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

type optionKind int

const (
	modelOption optionKind = iota
	pinnedToggle
	otherOption
)

// option is one row of the model picker; a modelOption with no model is the session model.
type option struct {
	kind  optionKind
	model string
}

// options lists the picker's rows: the session model, the aliases, the pinned versions behind their
// toggle, then a typed ID. A built-in agent's launch takes an alias only, so it gets the first two.
// Validation stays in core and runs at apply.
func (m Model) options() []option {
	if m.byProvider() {
		return m.providerOptions()
	}
	out := []option{{kind: modelOption}}
	var pinned []option
	for _, c := range m.models.Catalog {
		if c.Alias {
			out = append(out, option{modelOption, c.ID})
		} else {
			pinned = append(pinned, option{modelOption, c.ID})
		}
	}
	if slices.Contains(config.BuiltinAgents, m.models.Agents[m.agent].Name) {
		return out
	}
	out = append(out, option{kind: pinnedToggle})
	if m.pinnedOpen {
		out = append(out, pinned...)
	}
	return append(out, option{kind: otherOption})
}

// openPicker shows the picker with the current model selected, unfolding the pinned list when it is one.
func (m Model) openPicker() Model {
	m.filter, m.filtering = "", false
	model := m.current(m.agent).Model
	m.pinnedOpen = model != "" && !m.alias(model) && slices.ContainsFunc(m.models.Catalog, func(c content.Model) bool { return c.ID == model })
	m.screen, m.sel = modelScreen, max(slices.Index(m.options(), option{modelOption, model}), 0)
	return m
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
		if m.byProvider() {
			m.models.Agents, m.modelsErr = m.ops.Agents()
		} else {
			m.models, m.modelsErr = m.ops.Models()
		}
	}
	m.screen, m.notice = agentsScreen, ""
	return m
}

// cycle moves the selected agent's effort through the levels its model supports, starting at high.
func (m Model) cycle(step int) Model {
	if m.byProvider() {
		return m.cycleVariant(step)
	}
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
	case m.byProvider():
		if model == "" || !slices.Contains(ls, o.Effort) {
			o.Effort = ""
		}
	case model == "":
		// The session model takes every level, and none: the effort stays as it was.
	case len(ls) == 0:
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
	if m.byProvider() && m.screen == modelScreen {
		return m.providerKey(msg)
	}
	switch m.screen {
	case typeScreen:
		switch {
		case k == "esc":
			m = m.openPicker()
		case k == "backspace" && m.typed != "":
			_, size := utf8.DecodeLastRuneInString(m.typed)
			m.typed = m.typed[:len(m.typed)-size]
		case k == "enter" && m.byProvider():
			return m.chooseTyped(), nil
		case k == "enter" && m.typed != "":
			return m.chooseModel(m.typed), nil
		case msg.Text != "" && k != "enter":
			m.typed += msg.Text
		}
	case modelScreen:
		opts := m.options()
		toggle := slices.Index(opts, option{kind: pinnedToggle})
		switch k {
		case "up", "k":
			m.sel = (m.sel + len(opts) - 1) % len(opts)
		case "down", "j":
			m.sel = (m.sel + 1) % len(opts)
		case "right", "l":
			m.pinnedOpen = m.pinnedOpen || m.sel == toggle
		case "left", "h":
			if m.pinnedOpen {
				m.pinnedOpen, m.sel = false, toggle
			}
		case "esc", "q":
			m.screen = agentsScreen
		case "enter", "space":
			switch o := opts[m.sel]; o.kind {
			case pinnedToggle:
				m.pinnedOpen = !m.pinnedOpen
			case otherOption:
				m.typed, m.screen = "", typeScreen
			default:
				return m.chooseModel(o.model), nil
			}
		}
	case leaveScreen:
		switch k {
		case "s":
			m.planning, m.leaveAfter = true, true
			return m.applyAgents(true)
		case "d":
			m.screen, m.staged = menuScreen, nil
		case "esc":
			m.screen = agentsScreen
		}
	default:
		return m.tableKey(k)
	}
	return m, nil
}

func (m Model) tableKey(k string) (tea.Model, tea.Cmd) {
	n := len(m.models.Agents)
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
		m = m.openPicker()
	case "s":
		if len(m.changes()) == 0 {
			m.notice = "nothing to save yet"
			return m, nil
		}
		m.planning, m.leaveAfter = true, false
		return m.applyAgents(true)
	case "esc", "q":
		m.screen, m.notice = menuScreen, ""
		if len(m.changes()) > 0 {
			m.screen = leaveScreen
		}
	}
	return m, nil
}

// applyAgents runs every staged change in one install, a dry run first.
func (m Model) applyAgents(dryRun bool) (tea.Model, tea.Cmd) {
	changes := m.changes()
	m.question = "Save these changes? [y/N]"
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
	case leaveScreen:
		b.WriteString(margin(m.viewLeave()))
		return
	case confirmScreen:
		b.WriteString(margin(m.viewSave()))
		return
	case modelScreen:
		b.WriteString(margin(m.viewPicker()))
	case typeScreen:
		b.WriteString(margin(m.viewTyped()))
	}
}

// pickerChrome counts the picker's lines around its rows: the top margin, title, two blanks and the footer.
const pickerChrome = 6

func (m Model) viewPicker() string {
	if m.byProvider() {
		return m.viewProviders()
	}
	s, w := m.st, m.contentWidth()
	agent := m.models.Agents[m.agent].Name
	head := ansi.Truncate(s.bold.Render("Model for "+agent)+s.dim.Render("  now: "+describeOverride(m.current(m.agent))), w, "…")
	pinnedCount := 0
	for _, c := range m.models.Catalog {
		if !c.Alias {
			pinnedCount++
		}
	}
	var rows []string
	selRow, aliasHead := 0, false
	for i, o := range m.options() {
		label, note, tone, indent := o.model, "", s.pinned, ""
		switch {
		case o.kind == pinnedToggle:
			arrow := "▸"
			if m.pinnedOpen {
				arrow = "▾"
			}
			label, tone = fmt.Sprintf("%s Pinned versions (%d) · never move", arrow, pinnedCount), s.dim
		case o.kind == otherOption:
			label, note, tone = "Other model ID…", "checked against the catalog as you type", s.dim
		case o.model == "":
			label, note, tone = "Session model", "what you run "+product(m.status.Runtime)+" with (default)", s.ink
		case m.alias(o.model):
			tone = s.accent
			if !aliasHead {
				rows, aliasHead = append(rows, s.dim.Render("    Aliases · follow the newest release")), true
			}
		default:
			indent = "  "
			switch ls := m.levels(o.model); {
			case len(ls) == 0:
				note = "no effort setting"
			case !slices.Contains(ls, "xhigh"):
				note = "no xhigh"
			}
		}
		glyph := "  "
		if o.kind == modelOption {
			glyph = "○ "
			if o.model == m.current(m.agent).Model {
				glyph = "● "
			}
		}
		sel := i == m.sel
		on := func(st lipgloss.Style) lipgloss.Style {
			if sel {
				return st.Background(s.p.selected)
			}
			return st
		}
		mark := "  "
		if sel {
			mark, selRow = "▸ ", len(rows)
		}
		text := on(s.accent).Render(mark) + on(tone).Render(indent+glyph) + on(tone.Bold(sel)).Render(label)
		if note != "" {
			text = on(s.accent).Render(mark) + on(tone).Render(indent+glyph) + on(tone.Bold(sel)).Render(pad(label, 26))
		}
		row := text + on(s.dim).Render(ansi.Truncate(note, max(w-lipgloss.Width(text), 0), "…"))
		if sel {
			row += on(lipgloss.NewStyle()).Render(strings.Repeat(" ", max(w-lipgloss.Width(row), 0)))
		}
		rows = append(rows, row)
	}
	keys := [][2]string{{"↑/↓", "move"}, {"enter", "choose"}, {"→/←", "open/close pinned"}, {"esc", "back"}}
	if !slices.Contains(m.options(), option{kind: pinnedToggle}) {
		keys = slices.Delete(keys, 2, 3)
	}
	footer := s.footer(w, keys...)
	// A list taller than the terminal shows the window of rows that holds the selection.
	if room := m.height - pickerChrome - lipgloss.Height(footer) + 2; m.height > 0 && len(rows) > room {
		start := min(max(selRow-room/2, 0), len(rows)-room)
		rows = rows[start : start+room]
	}
	return head + "\n\n" + strings.Join(rows, "\n") + "\n\n" + footer
}

// viewTyped is the text field for a model ID the picker does not list, checked against the catalog per key.
func (m Model) viewTyped() string {
	if m.byProvider() {
		return m.viewTypedModel()
	}
	s, w := m.st, m.contentWidth()
	check := s.dim.Render("type a model ID")
	if m.typed != "" {
		base, _, _ := strings.Cut(m.typed, "[")
		if slices.ContainsFunc(m.models.Catalog, func(c content.Model) bool { return c.ID == base }) {
			check = s.ok.Render("✓ " + m.typed + " is in the catalog")
		} else {
			check = s.warn.Render(ansi.Wordwrap("● "+m.typed+" is not in the catalog; it is written as given and its effort is not checked", w, ""))
		}
	}
	return s.bold.Render("Model ID for "+m.models.Agents[m.agent].Name) + "\n\n" +
		s.accent.Render("› ") + s.ink.Render(m.typed) + s.accent.Render("_") + "\n" + check + "\n\n" +
		s.footer(w, [2]string{"enter", "choose"}, [2]string{"esc", "back"})
}

// The table's columns: cursor, agent and effort have fixed widths; the model takes the rest.
const (
	agentColumn  = 16
	effortColumn = 12
)

// compactWidth and compactHeight are the terminal sizes below which the Models screens drop their notes.
const (
	compactWidth  = 60
	compactHeight = 20
)

func (m Model) compact() bool {
	return m.width > 0 && m.width < compactWidth || m.height > 0 && m.height < compactHeight
}

// effortText is an override's effort in the table.
func (m Model) effortText(o config.AgentOverride) string {
	switch {
	case !m.byProvider() && o.Model != "" && len(m.levels(o.Model)) == 0:
		return "n/a"
	case o.Effort == "":
		return "—"
	}
	return "‹ " + o.Effort + " ›"
}

// header is every Models screen's first line: the title, the runtime, the config dir and the count of staged changes.
func (m Model) header() string {
	s := m.st
	where := product(m.status.Runtime) + " · " + home(m.status.ConfigDir)
	if m.compact() && !m.byProvider() {
		where = home(m.status.ConfigDir)
	}
	badge := ""
	n := len(m.changes())
	switch {
	case n == 0 || m.screen == resultScreen:
	case m.compact():
		badge = s.accent.Render(fmt.Sprintf("%d staged", n))
	case n == 1:
		badge = s.accent.Render("1 change staged")
	default:
		badge = s.accent.Render(fmt.Sprintf("%d changes staged", n))
	}
	w := m.contentWidth()
	if !m.byProvider() && lipgloss.Width("Models  "+where)+2+lipgloss.Width(badge) > w {
		where = home(m.status.ConfigDir)
	}
	left := s.bold.Render("Models") + "  " + s.dim.Render(where)
	if m.compact() {
		// The badge follows the directory, which is cut only when the line does not fit.
		room := w - lipgloss.Width("Models  ")
		if badge != "" {
			room -= 2 + lipgloss.Width(badge)
			badge = "  " + badge
		}
		dir := ansi.Truncate(where, max(room, 1), "…")
		return ansi.Truncate(s.bold.Render("Models")+"  "+s.dim.Render(dir)+badge, w, "…")
	}
	if lipgloss.Width(left)+2+lipgloss.Width(badge) > w {
		dir := ansi.Truncate(where, max(w-lipgloss.Width(badge)-10, 1), "…")
		left = s.bold.Render("Models") + "  " + s.dim.Render(dir)
	}
	return ansi.Truncate(spread(w, left, badge), w, "…")
}

func (m Model) viewTable() string {
	s, w := m.st, m.contentWidth()
	footer := s.footer(w, [2]string{"↑/↓", "agent"}, [2]string{"enter", "model"}, [2]string{"←/→", "effort"},
		[2]string{"r", "reset"}, [2]string{"R", "reset all"}, [2]string{"s", "save"}, [2]string{"esc", "back"})
	if m.compact() {
		return m.compactTable(footer)
	}
	lines := []string{m.header()}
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
		case m.byProvider():
			kind = ""
		}
		modelText := ansi.Truncate(model, max(modelColumn-len(kind)-3, 4), "…")
		row := on(s.accent).Render(mark) + on(s.ink).Width(agentColumn).Render(a.Name) +
			on(tone.Bold(true)).Render(modelText) + on(s.dim).Width(modelColumn-lipgloss.Width(modelText)).Render("  "+kind) +
			on(s.ink).Render(m.effortText(o))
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
	if m.byProvider() {
		lines = append(lines, "", s.dim.Render(ansi.Wordwrap("Saved for this OpenCode install only. Claude Code installs keep their own models.", w, "")))
	}
	if m.notice != "" {
		lines = append(lines, "", s.warn.Render(ansi.Wordwrap(m.notice, w, "")))
	}
	lines = append(lines, "", footer)
	return strings.Join(lines, "\n")
}

// The compact table's columns, which fit 34 columns of content with the cursor and the widest effort.
const (
	compactAgentColumn = 11
	compactModelColumn = 11
)

// compactTable is the table below 60 columns or 20 rows: agent names without their bushi- prefix, a ● after
// a changed one, model IDs cut to fit and no notes. The footer ends the screen; a terminal too short for
// the rest loses, in turn, the blank lines, the warning and the rows away from the cursor.
func (m Model) compactTable(footer string) string {
	s, w := m.st, m.contentWidth()
	warning, notice := "", ""
	if m.models.Warning != "" {
		warning = s.warn.Render(ansi.Truncate("warning: "+m.models.Warning, w, "…"))
	}
	if m.notice != "" {
		notice = s.warn.Render(ansi.Wordwrap(m.notice, w, ""))
	}
	header := s.dim.Render(ansi.Truncate("  "+pad("Agent", compactAgentColumn)+pad("Model", compactModelColumn)+"Effort", w, "…"))
	rows := make([]string, len(m.models.Agents))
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
		name := strings.TrimPrefix(a.Name, "bushi-")
		label := on(s.ink).Render(pad(ansi.Truncate(name, compactAgentColumn-1, "…"), compactAgentColumn))
		if o != a.Override {
			name = ansi.Truncate(name, compactAgentColumn-3, "…")
			label = on(s.ink).Render(name+" ") + on(s.warn).Render("●") + on(s.ink).Render(pad("", compactAgentColumn-2-lipgloss.Width(name)))
		}
		model, tone := o.Model, s.pinned
		switch {
		case o.Model == "":
			model, tone = "session", s.dim
		case m.alias(o.Model):
			tone = s.accent
		case m.byProvider():
			_, model, _ = strings.Cut(o.Model, "/")
		}
		row := on(s.accent).Render(mark) + label +
			on(tone.Bold(true)).Render(pad(ansi.Truncate(model, compactModelColumn-1, "…"), compactModelColumn)) + on(s.ink).Render(m.effortText(o))
		if sel {
			row += lipgloss.NewStyle().Background(s.p.selected).Render(strings.Repeat(" ", max(w-lipgloss.Width(row), 0)))
		}
		rows[i] = ansi.Truncate(row, w, "…")
	}
	build := func(blanks, warn bool, rows []string) []string {
		lines := []string{m.header()}
		if warn && warning != "" {
			lines = append(lines, warning)
		}
		if blanks {
			lines = append(lines, "")
		}
		lines = append(append(lines, header), rows...)
		if notice != "" {
			if blanks {
				lines = append(lines, "")
			}
			lines = append(lines, notice)
		}
		return lines
	}
	// Blank lines fill the space above the footer, so the footer ends the screen.
	view := func(lines []string, fill int) string {
		return strings.Join(append(append(lines, make([]string, fill)...), footer), "\n")
	}
	if m.height == 0 {
		return view(build(true, true, rows), 1)
	}
	// The margin adds one line above the view.
	room, footerHeight := m.height-1, lipgloss.Height(footer)
	for _, step := range []struct{ blanks, warn bool }{{true, true}, {false, true}, {false, false}} {
		lines := build(step.blanks, step.warn, rows)
		h := lipgloss.Height(strings.Join(lines, "\n"))
		gap := 0
		if step.blanks {
			gap = 1
		}
		if h+gap+footerHeight <= room {
			return view(lines, room-h-footerHeight)
		}
	}
	others := lipgloss.Height(strings.Join(build(false, false, nil), "\n"))
	n := min(max(room-others-footerHeight, 1), len(rows))
	start := min(max(m.agent-n/2, 0), len(rows)-n)
	all := strings.Split(view(build(false, false, rows[start:start+n]), 0), "\n")
	return strings.Join(all[max(len(all)-room, 0):], "\n")
}

// viewLeave asks before leaving with unsaved changes; the catalog check shows only an override with a problem.
func (m Model) viewLeave() string {
	s, w := m.st, m.contentWidth()
	changes := m.changes()
	noun := "changes"
	if len(changes) == 1 {
		noun = "change"
	}
	var body []styledLine
	for _, c := range changes {
		warnings, err := content.CheckOverride(m.models.Catalog, c.Override.Model, c.Override.Effort)
		if err != nil {
			body = append(body, styledLine{s.fail, "✗ " + c.Name + ": " + err.Error()})
		}
		for _, wn := range warnings {
			body = append(body, styledLine{s.warn, "● " + c.Name + ": " + wn})
		}
	}
	title := fmt.Sprintf("Save %d %s before leaving?", len(changes), noun)
	footer := s.footer(w, [2]string{"s", "save"}, [2]string{"d", "discard and leave"}, [2]string{"esc", "stay"})
	if m.compact() {
		return m.compactChanges(styledLine{s.bold, title}, body, footer)
	}
	return m.fitChanges(s.bold.Render(ansi.Wordwrap(title, w, "")), body, footer)
}

// viewSave confirms a save after its dry run: the changes, what the plan touches and the question.
func (m Model) viewSave() string {
	s, w := m.st, m.contentWidth()
	update, remove := planCounts(m.lines)
	noun := "files"
	if update == 1 {
		noun = "file"
	}
	plan := fmt.Sprintf("Dry run: %d %s to update, %d to remove in %s.", update, noun, remove, home(m.status.ConfigDir))
	if m.compact() {
		plan = fmt.Sprintf("%d %s to update, %d to remove", update, noun, remove)
	}
	body := []styledLine{{s.dim, plan}}
	for _, l := range m.lines {
		if strings.HasPrefix(l, "warning: ") {
			body = append(body, styledLine{s.warn, l})
		}
	}
	body = append(body, styledLine{s.accent.Bold(true), m.question})
	footer := s.footer(w, [2]string{"y", "save"}, [2]string{"", "any other key goes back to the table"})
	if m.compact() {
		return m.compactChanges(styledLine{s.bold, "Save changes"}, body, footer)
	}
	return m.fitChanges(s.bold.Render("Save changes"), body, footer)
}

// styledLine is a line of text that wraps to the screen's width, or is cut to one line when the screen is short.
type styledLine struct {
	style lipgloss.Style
	text  string
}

// fitChanges lays out the header, a title, the changes panel, the body and the footer. A terminal too
// short for it loses, in turn, the blank lines, the changes that do not fit, the body's wrapped lines
// and then lines from the top, so the footer always ends the screen.
func (m Model) fitChanges(title string, body []styledLine, footer string) string {
	w := m.contentWidth()
	// The margin adds one line above the view.
	room := max(m.height-1, 1)
	for step := 0; ; step++ {
		lines := make([]string, len(body))
		for i, l := range body {
			if step >= 3 {
				lines[i] = l.style.Render(ansi.Truncate(l.text, w, "…"))
			} else {
				lines[i] = l.style.Render(ansi.Wordwrap(l.text, w, ""))
			}
		}
		panelRoom := math.MaxInt
		if step >= 2 {
			// The panel's border takes two lines.
			panelRoom = room - lipgloss.Height(strings.Join(slices.Concat([]string{m.header(), title}, lines, []string{footer}), "\n")) - 2
		}
		parts := []string{m.header(), title, m.changesPanel(panelRoom)}
		parts = append(parts, lines...)
		if step == 0 {
			parts = slices.Insert(parts, 1, "")
			parts = append(parts, "")
		}
		view := strings.Join(append(parts, footer), "\n")
		if m.height == 0 || lipgloss.Height(view) <= room {
			return view
		}
		if step == 3 {
			all := strings.Split(view, "\n")
			return strings.Join(all[len(all)-room:], "\n")
		}
	}
}

// compactChanges is the save and leave layout below 60 columns or 20 rows: one line per change with its
// new value and every other line cut to one. The footer ends the screen, with blank lines above it; a
// terminal too short loses the blank line under the header, then the changes that do not fit, counted
// on a last line, then lines from the top.
func (m Model) compactChanges(title styledLine, body []styledLine, footer string) string {
	s, w := m.st, m.contentWidth()
	cut := func(l styledLine) string { return l.style.Render(ansi.Truncate(l.text, w, "…")) }
	changes := m.changes()
	rows := make([]string, len(changes))
	for i, c := range changes {
		rows[i] = ansi.Truncate(s.ink.Render(c.Name)+s.dim.Render(" → ")+s.accent.Render(describeOverride(c.Override)), w, "…")
	}
	var after []string
	for _, l := range body {
		after = append(after, cut(l))
	}
	build := func(blank bool, rows []string) []string {
		lines := []string{m.header()}
		if blank {
			lines = append(lines, "")
		}
		return slices.Concat(lines, []string{cut(title)}, rows, after)
	}
	if m.height == 0 {
		return strings.Join(append(build(true, rows), "", footer), "\n")
	}
	// The margin adds one line above the view.
	room, footerHeight := m.height-1, lipgloss.Height(footer)
	lines := build(true, rows)
	if len(lines)+footerHeight > room {
		lines = build(false, rows)
	}
	if over := len(lines) + footerHeight - room; over > 0 {
		kept := max(len(rows)-over-1, 0)
		lines = build(false, append(rows[:kept:kept], s.dim.Render(fmt.Sprintf("… %d more", len(rows)-kept))))
	}
	all := slices.Concat(lines, make([]string, max(room-len(lines)-footerHeight, 0)), strings.Split(footer, "\n"))
	return strings.Join(all[max(len(all)-room, 0):], "\n")
}

// planCounts are the files a dry run's plan lines write and remove; plan lines that change nothing count as neither.
func planCounts(lines []string) (update, remove int) {
	p := readPlan(lines)
	return len(p.created) + len(p.updated), len(p.removed)
}

// changesPanel is the bordered list of staged changes, each agent with its saved and its new value. It
// keeps the changes that fit in room lines and counts the rest on a last line.
func (m Model) changesPanel(room int) string {
	s, w := m.st, m.contentWidth()
	inner := w - 4
	var rows []string
	for _, c := range m.changes() {
		var was config.AgentOverride
		for _, a := range m.models.Agents {
			if a.Name == c.Name {
				was = a.Override
			}
		}
		row := s.ink.Width(agentColumn).Render(c.Name) + s.dim.Render(describeOverride(was)) +
			s.dim.Render("  →  ") + s.accent.Render(describeOverride(c.Override))
		if lipgloss.Width(row) > inner {
			// Too narrow for one line: the agent, then the old and the new value under it.
			cut := func(v string) string { return ansi.Truncate(v, max(inner-5, 1), "…") }
			row = s.ink.Render(ansi.Truncate(c.Name, inner, "…")) + "\n  " + s.dim.Render(cut(describeOverride(was))) +
				"\n  " + s.dim.Render("→  ") + s.accent.Render(cut(describeOverride(c.Override)))
		}
		rows = append(rows, row)
	}
	text := strings.Join(rows, "\n")
	for kept := len(rows); lipgloss.Height(text) > room && kept > 0; {
		kept--
		text = strings.Join(append(rows[:kept:kept], s.dim.Render(fmt.Sprintf("… %d more", len(rows)-kept))), "\n")
	}
	return s.panel.Width(w).Render(text)
}

func pad(s string, width int) string {
	return s + strings.Repeat(" ", max(width-lipgloss.Width(s), 0))
}
