package tui

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/pavp/bushi/internal/check"
	"github.com/pavp/bushi/internal/doctor"
)

// docItem is one row of the Doctor list: a failure or a warning, or the passed checks folded into one.
type docItem struct {
	// section is the config dir heading the row's install, set on its first row when every install is checked.
	section string
	level   check.Level
	id      string
	message string
	remedy  string
	passed  []check.Finding
}

type doctorState struct {
	online, all bool
	checking    bool
	// pending counts the checks not answered yet, replaced ones included, since each still reads its install.
	pending int
	// run numbers the checks so the result of one the user has since replaced is dropped.
	run        int
	items      []docItem
	err        error
	recordPath string
	// cursor is the selected row, open the expanded one (-1 for none) and top the first row shown.
	cursor, open, top int
}

type doctorMsg struct {
	run        int
	reports    []doctor.InstallReport
	recordPath string
	err        error
}

func (m Model) openDoctor() (tea.Model, tea.Cmd) {
	// run carries over so a check from an earlier visit, or another install, cannot fill this one.
	m.screen, m.doc = doctorScreen, doctorState{online: true, open: -1, run: m.doc.run, pending: m.doc.pending}
	return m.checkDoctor()
}

// checkDoctor runs the checks the toggles ask for off the program loop.
func (m Model) checkDoctor() (tea.Model, tea.Cmd) {
	ticking := m.doc.checking
	m.doc.run++
	m.doc.pending++
	m.doc.checking, m.doc.err = true, nil
	run, offline, all, o := m.doc.run, !m.doc.online, m.doc.all, m.ops
	check := func() tea.Msg {
		if all {
			a, err := o.DoctorAll(offline)
			return doctorMsg{run: run, reports: a.Reports, recordPath: a.RecordPath, err: err}
		}
		r, err := o.Doctor(offline)
		return doctorMsg{run: run, reports: []doctor.InstallReport{{Report: r}}, err: err}
	}
	if ticking {
		return m, check
	}
	return m, tea.Batch(check, tick())
}

func (m Model) doctorDone(msg doctorMsg) Model {
	m.doc.pending--
	if msg.run != m.doc.run {
		return m
	}
	m.doc.checking = false
	if m.screen != doctorScreen {
		return m
	}
	m.doc.err, m.doc.recordPath = msg.err, msg.recordPath
	m.doc.items, m.doc.cursor, m.doc.open, m.doc.top = nil, 0, -1, 0
	for _, r := range msg.reports {
		items := docItems(r.Report.Findings)
		if m.doc.all && len(items) > 0 {
			items[0].section = r.ConfigDir
		}
		m.doc.items = append(m.doc.items, items...)
	}
	return m
}

// docItems orders one report's findings: failures, then warnings, then the passed checks in one row.
func docItems(findings []check.Finding) []docItem {
	var out []docItem
	for _, level := range []check.Level{check.Fail, check.Warn} {
		for _, f := range findings {
			if f.Level == level {
				out = append(out, docItem{level: level, id: f.ID, message: f.Message, remedy: f.Remedy})
			}
		}
	}
	ok := docItem{level: check.OK}
	for _, f := range findings {
		if f.Level == check.OK {
			ok.passed = append(ok.passed, f)
			if !slices.Contains(strings.Split(ok.message, ", "), f.ID) {
				ok.message = strings.TrimPrefix(ok.message+", "+f.ID, ", ")
			}
		}
	}
	if len(ok.passed) > 0 {
		ok.id = fmt.Sprintf("%d checks passed", len(ok.passed))
		if len(ok.passed) == 1 {
			ok.id = "1 check passed"
		}
		out = append(out, ok)
	}
	return out
}

func (m Model) doctorKey(k string) (tea.Model, tea.Cmd) {
	d := &m.doc
	switch k {
	case "esc", "q":
		m.screen = menuScreen
		return m, nil
	case "up", "k":
		d.cursor = max(d.cursor-1, 0)
	case "down", "j":
		d.cursor = max(min(d.cursor+1, len(d.items)-1), 0)
	case "enter":
		if d.open == d.cursor {
			d.open = -1
		} else if len(d.items) > 0 {
			d.open = d.cursor
		}
	case "o":
		d.online = !d.online
		return m.checkDoctor()
	case "a":
		d.all = !d.all
		return m.checkDoctor()
	case "r":
		return m.checkDoctor()
	}
	d.top, _ = m.docWindow()
	return m, nil
}

func (m Model) doctorKeys() [][2]string {
	expand := "expand"
	if m.doc.open >= 0 && m.doc.open == m.doc.cursor {
		expand = "collapse"
	}
	return [][2]string{{"↑/↓", "move"}, {"enter", expand}, {"o", "online"}, {"a", "all installs"}, {"r", "re-run"}, {"esc", "back"}}
}

// docIDWidth is the id column: the longest id shown, within limits so the message keeps room.
func (m Model) docIDWidth() int {
	width := 0
	for _, it := range m.doc.items {
		width = max(width, lipgloss.Width(it.id))
	}
	return min(width, 20)
}

// docLines renders row i with its expansion and its install's heading.
func (m Model) docLines(i int) []string {
	s, w, it := m.st, m.contentWidth(), m.doc.items[i]
	var out []string
	if it.section != "" {
		out = append(out, s.ink.Render(home(it.section)))
	}
	open, selected := m.doc.open == i, m.doc.cursor == i
	glyph, mark, id, msg := "▸", s.dim, s.ink, s.dim
	if open {
		glyph = "▾"
	}
	if selected {
		mark, id, msg = s.accent, s.accent.Bold(true), s.ink
	}
	badge := map[check.Level]lipgloss.Style{check.Fail: s.fail, check.Warn: s.warn, check.OK: s.ok}[it.level].Bold(true)
	idW := m.docIDWidth()
	head := mark.Render(glyph) + " " + badge.Render(fmt.Sprintf("%-6s", strings.ToUpper(string(it.level)))) +
		id.Render(ansi.Truncate(fmt.Sprintf("%-*s", idW, it.id), idW, "…")) + "  " +
		msg.Render(ansi.Truncate(it.message, max(w-10-idW, 1), "…"))
	out = append(out, head)
	if !open {
		return out
	}
	indent, inner := strings.Repeat(" ", 8), max(w-8, 10)
	if it.remedy != "" {
		text := lipgloss.NewStyle().Width(inner).Render(s.dim.Render("Remedy  ") + s.ink.Render(it.remedy))
		for _, l := range strings.Split(text, "\n") {
			out = append(out, indent+strings.TrimRight(l, " "))
		}
	}
	pw := 0
	for _, f := range it.passed {
		pw = max(pw, len(f.ID))
	}
	for _, f := range it.passed {
		out = append(out, indent+s.dim.Render(ansi.Truncate(fmt.Sprintf("%-*s  %s", pw, f.ID, f.Message), inner, "…")))
	}
	return append(out, indent+s.dim.Render("enter collapse"))
}

// docRoom is how many list lines fit: the terminal less the margin, heading, toggles, three blank lines and the footer.
func (m Model) docRoom() int {
	if m.height == 0 {
		return -1
	}
	return max(m.height-6-lipgloss.Height(m.st.footer(m.contentWidth(), m.doctorKeys()...)), 1)
}

// docWindow is the range of rows shown: from top, moved as little as keeps the cursor's row in view.
func (m Model) docWindow() (start, end int) {
	n, room := len(m.doc.items), m.docRoom()
	height := func(i int) int { return len(m.docLines(i)) }
	total := 0
	for i := range n {
		total += height(i)
	}
	if room < 0 || total <= room {
		return 0, n
	}
	room-- // the position line
	sum := func(a, b int) int {
		t := 0
		for i := a; i <= b; i++ {
			t += height(i)
		}
		return t
	}
	start = min(m.doc.top, m.doc.cursor)
	for start < m.doc.cursor && sum(start, m.doc.cursor) > room {
		start++
	}
	end = start + 1
	for end < n && sum(start, end) <= room {
		end++
	}
	return start, end
}

func (m Model) viewDoctor() string {
	s, w, d := m.st, m.contentWidth(), m.doc
	counts := map[check.Level]int{}
	for _, it := range d.items {
		if it.level == check.OK {
			counts[check.OK] += len(it.passed)
		} else {
			counts[it.level]++
		}
	}
	var tally []string
	for _, c := range []struct {
		level check.Level
		style lipgloss.Style
	}{{check.Fail, s.fail}, {check.Warn, s.warn}, {check.OK, s.ok}} {
		if counts[c.level] > 0 {
			tally = append(tally, c.style.Render(fmt.Sprintf("%d %s", counts[c.level], c.level)))
		}
	}
	box := func(on bool, label string) string {
		if on {
			return "[x] " + label
		}
		return "[ ] " + label
	}
	lines := []string{
		spread(w, m.heading("doctor"), strings.Join(tally, "  ")), "",
		s.dim.Render(ansi.Truncate(box(d.online, "online checks")+"   "+box(d.all, "all installs"), w, "…")), "",
	}
	switch {
	case d.checking:
		lines = append(lines, s.warn.Render(spinner[m.frame%len(spinner)])+" "+s.ink.Render("Checking"))
	case d.err != nil:
		lines = append(lines, s.fail.Render(fmt.Sprintf("✗ Doctor failed: %v", d.err)))
	case d.all && len(d.items) == 0:
		lines = append(lines, s.dim.Render("no Bushi install is recorded in "+home(d.recordPath)))
	default:
		start, end := m.docWindow()
		for i := start; i < end; i++ {
			lines = append(lines, m.docLines(i)...)
		}
		if end-start < len(d.items) {
			lines = append(lines, lipgloss.PlaceHorizontal(w, lipgloss.Right, s.dim.Render(fmt.Sprintf("rows %d-%d of %d", start+1, end, len(d.items)))))
		}
	}
	return strings.Join(lines, "\n") + "\n\n" + s.footer(w, m.doctorKeys()...)
}
