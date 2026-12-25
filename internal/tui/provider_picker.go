package tui

import (
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

// providerOptions are the picker's rows by provider: with a filter, only the models it matches.
func (m Model) providerOptions() []option {
	var out []option
	if m.filter == "" {
		out = append(out, option{kind: modelOption})
	}
	filter := strings.ToLower(m.filter)
	for _, c := range m.models.Catalog {
		if strings.Contains(strings.ToLower(c.ID), filter) || strings.Contains(strings.ToLower(c.Name), filter) {
			out = append(out, option{modelOption, c.ID})
		}
	}
	if m.filter == "" {
		out = append(out, option{kind: otherOption})
	}
	return out
}

func (m Model) providerKey(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	opts, k := m.options(), msg.String()
	switch k {
	case "up":
		m.sel = max(m.sel-1, 0)
		return m, nil
	case "down":
		m.sel = max(min(m.sel+1, len(opts)-1), 0)
		return m, nil
	case "enter":
		switch {
		case len(opts) == 0:
			m.typed, m.screen = m.filter, typeScreen
		case opts[m.sel].kind == otherOption:
			m.typed, m.screen = "", typeScreen
		default:
			m = m.chooseModel(opts[m.sel].model)
		}
		return m, nil
	}
	if m.filtering {
		switch {
		case k == "esc":
			m = m.openPicker()
		case k == "backspace" && m.filter != "":
			_, size := utf8.DecodeLastRuneInString(m.filter)
			m.filter, m.sel = m.filter[:len(m.filter)-size], 0
		case msg.Text != "":
			m.filter, m.sel = m.filter+msg.Text, 0
		}
		return m, nil
	}
	switch k {
	case "k":
		m.sel = max(m.sel-1, 0)
	case "j":
		m.sel = min(m.sel+1, len(opts)-1)
	case "/":
		m.filtering = len(m.models.Catalog) > 0
	case "t":
		m.typed, m.screen = "", typeScreen
	case "r":
		if m.models.CatalogErr != nil {
			return m.readCatalog()
		}
	case "esc", "q":
		m.screen = agentsScreen
	}
	return m, nil
}

func countModels(n int) string {
	if n == 1 {
		return "1 model"
	}
	return fmt.Sprintf("%d models", n)
}

// viewProviders is the picker for models listed by provider. A list taller than the terminal shows the rows
// around the highlight and counts the models it leaves out.
func (m Model) viewProviders() string {
	s, w, opts := m.st, m.contentWidth(), m.options()
	name := product(m.status.Runtime)
	about, keys := "  "+name, [][2]string{{"↑/↓", "move"}, {"enter", "choose"}}
	if !m.filtering {
		about += " · now: " + describeOverride(m.current(m.agent))
	}
	head := ansi.Truncate(s.bold.Render("Model for "+m.models.Agents[m.agent].Name)+s.dim.Render(about), w, "…")
	total := countModels(len(m.models.Catalog))
	var box string
	switch {
	case m.reading:
		box, keys = s.dim.Render("Reading "+name+"'s model list…"), append(keys, [2]string{"esc", "back"})
	case m.models.CatalogErr != nil:
		box = s.warn.Render(ansi.Wordwrap(fmt.Sprintf("● Could not read %s's model list: %v", name, m.models.CatalogErr), w, ""))
		keys = append(keys, [2]string{"r", "read again"}, [2]string{"esc", "back"})
	case m.filtering:
		matches := len(opts)
		if m.filter == "" {
			matches = len(m.models.Catalog)
		}
		box = s.ink.Render("/ "+m.filter) + s.accent.Render("_") + s.dim.Render(fmt.Sprintf("   %d of %s", matches, total))
		if keys = append(keys, [2]string{"esc", "clear filter"}); matches == 0 {
			keys = [][2]string{{"enter", "type a model"}, {"esc", "clear filter"}}
		}
	default:
		box = s.ink.Render("/") + s.dim.Render(" filter "+total+" by provider or name")
		keys = append(keys, [2]string{"/", "filter"}, [2]string{"t", "type a model"}, [2]string{"esc", "back"})
	}
	gap := []string{""}
	if m.compact() {
		gap = nil
		if m.models.CatalogErr == nil {
			box = ansi.Truncate(box, w, "…")
		}
	} else if !m.reading && m.models.CatalogErr == nil {
		box = s.panel.Width(w).Render(box)
	}

	row := func(i int, glyph, label, note string, tone lipgloss.Style) string {
		on, mark, look := func(st lipgloss.Style) lipgloss.Style { return st }, "  ", tone
		if i == m.sel {
			on, mark, look = func(st lipgloss.Style) lipgloss.Style { return st.Background(s.p.selected) }, "▸ ", s.accent.Bold(true)
		}
		if note != "" {
			if gap != nil {
				label = pad(label, 30)
			}
			label += "  "
		}
		text := ansi.Truncate(on(s.accent).Render(mark)+on(tone).Render(glyph)+on(look).Render(label)+on(s.dim).Render(note), w, "…")
		if i == m.sel {
			text += on(lipgloss.NewStyle()).Render(strings.Repeat(" ", max(w-lipgloss.Width(text), 0)))
		}
		return text
	}
	glyph := func(model string) string {
		if model == m.current(m.agent).Model {
			return "● "
		}
		return "○ "
	}
	names := map[string]string{}
	for _, c := range m.models.Catalog {
		names[c.ID] = c.Name
	}
	perProvider := map[string]int{}
	for _, o := range opts {
		provider, _, _ := strings.Cut(o.model, "/")
		perProvider[provider]++
	}
	// first and last stay on screen; list is what scrolls, with the models among its lines counted in isModel.
	var first, list, last []string
	var isModel []bool
	selLine, provider := 0, ""
	for i, o := range opts {
		switch {
		case o.kind == otherOption:
			last = append(last, row(i, "  ", "Other model…", "type it as provider/model", s.dim))
			continue
		case o.model == "":
			first = append(first, row(i, glyph(""), "Session model", "what you run "+name+" with (default)", s.ink))
			continue
		}
		p, model, _ := strings.Cut(o.model, "/")
		if p != provider {
			provider = p
			list, isModel = append(list, ansi.Truncate("  "+s.bold.Render(p)+s.dim.Render("  "+countModels(perProvider[p])), w, "…")), append(isModel, false)
		}
		note := names[o.model]
		if efforts := strings.Join(m.levels(o.model), ", "); efforts != "" {
			if note != "" {
				note += " · "
			}
			note += "effort: " + efforts
		}
		if i == m.sel {
			selLine = len(list)
		}
		list, isModel = append(list, row(i, glyph(o.model), model, note, s.pinned)), append(isModel, true)
	}
	if len(opts) == 0 {
		first = []string{s.ink.Render(ansi.Wordwrap(fmt.Sprintf("No model matches %q.", m.filter), w, "")), s.dim.Render("Press enter to type it as provider/model.")}
	}
	if m.models.CatalogErr != nil {
		last = append(last, s.dim.Render(ansi.Wordwrap("A typed model is saved as given, not checked.", w, "")))
	}
	if len(opts) > 0 && opts[m.sel].kind == otherOption {
		selLine = len(list) - 1
	}
	build := func(list []string) string {
		return strings.Join(slices.Concat([]string{head}, gap, []string{box}, gap, first, list, last, gap, []string{s.footer(w, keys...)}), "\n")
	}
	// The margin adds one line above the view; the two counts and a cut provider's heading take a line each.
	if over := lipgloss.Height(build(list)) + 1 - m.height; m.height > 0 && over > 0 && len(list) > 0 {
		n := max(len(list)-over-3, 1)
		start := min(max(selLine-n/2, 0), len(list)-n)
		more := func(part []bool, where string) []string {
			left := 0
			for _, is := range part {
				if is {
					left++
				}
			}
			if left == 0 {
				return nil
			}
			return []string{s.dim.Render(fmt.Sprintf("    … %d more %s", left, where))}
		}
		above := more(isModel[:start], "above")
		if isModel[start] {
			heading := start - 1
			for isModel[heading] {
				heading--
			}
			above = append(above, list[heading])
		}
		list = slices.Concat(above, list[start:start+n], more(isModel[start+n:], "below"))
	}
	return build(list)
}
