package tui

import (
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/pavp/bushi/internal/agents/opencode"
	"github.com/pavp/bushi/internal/config"
	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/ops"
)

// byProvider says that the install takes models as provider/model from the runtime's own list, as OpenCode
// does, instead of Claude Code's aliases and pinned versions.
func (m Model) byProvider() bool { return m.status.Runtime == opencode.RuntimeID }

type catalogMsg struct {
	models ops.Models
	err    error
}

// readModels loads the Models table. A provider list can take seconds, so it is read behind the table.
func (m Model) readModels() (Model, tea.Cmd) {
	if !m.byProvider() {
		m.models, m.modelsErr = m.ops.Models()
		return m, nil
	}
	m.models = ops.Models{}
	m.models.Agents, m.modelsErr = m.ops.Agents()
	return m.readCatalog()
}

func (m Model) readCatalog() (Model, tea.Cmd) {
	if m.reading {
		return m, nil
	}
	m.reading, m.models.CatalogErr = true, nil
	return m, func() tea.Msg {
		models, err := m.ops.Models()
		return catalogMsg{models, err}
	}
}

// catalogDone takes the list and keeps an open picker on its row, or on the agent's model if it had not moved.
func (m Model) catalogDone(msg catalogMsg) Model {
	var was option
	if m.screen == modelScreen {
		was = m.options()[m.sel]
	}
	m.reading, m.models.Catalog, m.models.CatalogErr = false, msg.models.Catalog, msg.models.CatalogErr
	if msg.err != nil {
		m.models.CatalogErr = msg.err
	}
	if m.screen == modelScreen {
		if m.sel == 0 {
			was.model = m.current(m.agent).Model
		}
		m.sel = max(slices.Index(m.options(), was), 0)
	}
	return m
}

// cycleVariant moves the selected agent's effort through the model's own levels and none.
func (m Model) cycleVariant(step int) Model {
	o := m.current(m.agent)
	ls := m.levels(o.Model)
	switch {
	case o.Model == "":
		m.notice = "choose a model first; an effort belongs to a model here"
		return m
	case m.reading:
		m.notice = "still reading the model list"
		return m
	case len(ls) == 0:
		m.notice = o.Model + " has no effort setting"
		return m
	}
	ls = append([]string{""}, ls...)
	o.Effort = ls[(max(slices.Index(ls, o.Effort), 0)+step+len(ls))%len(ls)]
	return m.stage(m.agent, o)
}

// chooseTyped stages a typed provider/model, or provider/model#effort.
func (m Model) chooseTyped() Model {
	model, effort, _ := strings.Cut(m.typed, "#")
	if !opencode.ValidModel(model) {
		return m
	}
	m = m.chooseModel(model)
	if effort != "" {
		m = m.stage(m.agent, config.AgentOverride{Model: model, Effort: effort})
	}
	return m
}

// viewTypedModel is the text field for a provider/model, checked against the runtime's list per key.
func (m Model) viewTypedModel() string {
	s, w, name := m.st, m.contentWidth(), product(m.status.Runtime)
	model, _, _ := strings.Cut(m.typed, "#")
	keys := [][2]string{{"enter", "choose"}, {"esc", "back"}}
	var check string
	switch i := slices.IndexFunc(m.models.Catalog, func(c content.Model) bool { return c.ID == model }); {
	case m.typed == "":
		check, keys = s.dim.Render("type it as provider/model"), keys[1:]
	case !opencode.ValidModel(model):
		check, keys = s.warn.Render("● write it as provider/model"), keys[1:]
	case i < 0:
		check = s.warn.Render(ansi.Wordwrap("● not in "+name+"'s list; it is written as given and its effort is not checked", w, ""))
	default:
		text := "✓ in " + name + "'s list"
		if ls := m.models.Catalog[i].Efforts; len(ls) > 0 {
			text += " · effort: " + strings.Join(ls, ", ")
		}
		check = s.ok.Render(ansi.Wordwrap(text, w, ""))
	}
	return s.bold.Render("Model ID for "+m.models.Agents[m.agent].Name) + s.dim.Render("  "+name) + "\n\n" +
		s.accent.Render("› ") + s.ink.Render(m.typed) + s.accent.Render("_") + "\n" + check + "\n\n" + s.footer(w, keys...)
}
