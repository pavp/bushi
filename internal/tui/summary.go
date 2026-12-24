package tui

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/pavp/bushi/internal/agents/opencode"
	"github.com/pavp/bushi/internal/config"
	"github.com/pavp/bushi/internal/install"
	"github.com/pavp/bushi/internal/plan"
)

// maxListed caps the files a summary lists by name; the rest are counted on one line.
const maxListed = 8

// planFiles are the files a plan's lines touch, in order of first mention, by what happens to them.
type planFiles struct {
	created, updated, removed []string
}

// readPlan groups the files named by install's and uninstall's plan lines, "state id file". A JSON file
// holds Bushi's keys beside the user's, so a change to any of its keys updates it and it is never
// removed whole. Lines that change nothing, and lines naming no file, count as nothing.
func readPlan(lines []string) planFiles {
	kind := map[string]string{}
	var order []string
	for _, l := range lines {
		fields := strings.Fields(l)
		if len(fields) < 3 || !filepath.IsAbs(fields[2]) || fields[1] == "bushi" {
			continue
		}
		file := strings.Join(fields[2:], " ")
		var k string
		switch plan.State(fields[0]) {
		case plan.Create, plan.Missing:
			k = "created"
		case plan.Update, plan.Overwrite, "restore":
			k = "updated"
		case plan.Retire, "remove":
			k = "removed"
		default:
			continue
		}
		if strings.HasSuffix(file, ".json") && k == "removed" {
			k = "updated"
		}
		prev, seen := kind[file]
		if !seen {
			order = append(order, file)
		}
		if !seen || prev == "created" {
			kind[file] = k
		}
	}
	var p planFiles
	for _, f := range order {
		switch kind[f] {
		case "created":
			p.created = append(p.created, f)
		case "updated":
			p.updated = append(p.updated, f)
		default:
			p.removed = append(p.removed, f)
		}
	}
	return p
}

// Changed tells whether an install's or uninstall's output names a file it writes or removes.
func Changed(output string) bool {
	return readPlan(strings.Split(output, "\n")).counts(true, false) != ""
}

// counts is the plan's one-line count: "41 files created" for one kind, "3 created, 2 updated" for
// several, as the design reads. done is false for a dry run, which says what it would do instead; removedFirst leads with the
// removed files, as an uninstall does.
func (p planFiles) counts(done, removedFirst bool) string {
	words := map[bool][3]string{true: {"created", "updated", "removed"}, false: {"to create", "to update", "to remove"}}[done]
	order := []int{0, 1, 2}
	if removedFirst {
		order = []int{2, 0, 1}
	}
	ns := [3]int{len(p.created), len(p.updated), len(p.removed)}
	var parts []string
	for _, i := range order {
		if ns[i] > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", ns[i], words[i]))
		}
	}
	if len(parts) == 0 {
		return ""
	}
	// The design names "files" once: after a lone count, or after an uninstall's leading removals.
	if len(parts) > 1 && !removedFirst {
		return strings.Join(parts, ", ")
	}
	noun := "files"
	if strings.HasPrefix(parts[0], "1 ") {
		noun = "file"
	}
	return strings.Replace(strings.Join(parts, ", "), " ", " "+noun+" ", 1)
}

// listed are the updated and, when withRemoved, the removed files by name, relative to dir; created ones
// are only counted.
func (p planFiles) listed(dir string, done, withRemoved bool) []string {
	verbs := map[bool][2]string{true: {"updated", "removed"}, false: {"update", "remove"}}[done]
	groups := [][]string{p.updated}
	if withRemoved {
		groups = append(groups, p.removed)
	}
	var out []string
	for i, files := range groups {
		for _, f := range files {
			if rel, err := filepath.Rel(dir, f); err == nil && !strings.HasPrefix(rel, "..") {
				f = rel
			}
			out = append(out, fmt.Sprintf("  %-8s %s", verbs[i], f))
		}
	}
	return out
}

// summarized tells whether the result or confirmation shows its summary instead of the log.
func (m Model) summarized() bool {
	if m.showLog {
		return false
	}
	switch m.screen {
	case confirmScreen:
		return m.running == "install" || m.running == "uninstall"
	case resultScreen:
		return m.running == "install" || m.running == "models" || m.running == "upgrade"
	}
	return false
}

func (m Model) warnings() []string {
	var out []string
	for _, l := range m.lines {
		if w, ok := strings.CutPrefix(l, "warning: "); ok {
			out = append(out, w)
		}
	}
	return out
}

// viewSummary is a result or confirmation with what changed in place of the log, which l shows.
func (m Model) viewSummary() string {
	s, dir := m.st, home(m.status.ConfigDir)
	footer := s.footer(m.contentWidth(), m.runKeys(false)...)
	done := m.screen == resultScreen
	if m.running == "upgrade" {
		return m.upgradeSummaryView(footer)
	}
	if done && m.result.err != nil {
		return m.fitSummary(m.title(m.running, ""), []styledLine{{s.fail, fmt.Sprintf("✗ %s failed: %v", m.name(), m.result.err)}}, nil, nil, footer)
	}
	p := readPlan(m.lines)
	var warns []styledLine
	for _, w := range m.warnings() {
		warns = append(warns, styledLine{s.warn, "● " + w})
	}
	if m.running == "models" {
		return m.modelsSummary(p, warns, footer)
	}
	if m.switchesHooks() {
		return m.switchSummary(p, warns, footer)
	}
	var head []styledLine
	if done {
		head = append(head, styledLine{s.ok, fmt.Sprintf("✓ %s finished in %d s", m.name(), int(m.elapsed.Seconds()))})
	}
	switch c := p.counts(done, m.running == "uninstall"); {
	case c == "" && done:
		head = append(head, styledLine{s.ink, fmt.Sprintf("Nothing changed: %s was already current.", dir)})
	case c == "":
		head = append(head, styledLine{s.ink, fmt.Sprintf("Dry run: nothing to change in %s.", dir)})
	case done:
		head = append(head, styledLine{s.ink, fmt.Sprintf("%s in %s.", c, dir)})
	default:
		head = append(head, styledLine{s.ink, fmt.Sprintf("Dry run: %s in %s.", c, dir)})
	}
	if !done && m.running == "uninstall" && m.status.Foreign != "" {
		head = append([]styledLine{{lipgloss.NewStyle(), m.hooksRun()}}, head...)
		warns = append([]styledLine{{s.ink, "This install belongs to another bushi. Uninstalling here removes its Bushi files; that bushi's record still lists it."}}, warns...)
	}
	title := m.title(m.running, "")
	if m.running == "install" {
		warns = append(warns, m.installNotes(done, p.counts(done, false) != "")...)
		if done && m.status.Runtime == opencode.RuntimeID {
			// Without room for the mark, the title is cut as any other and the warning below still says it.
			if h, mark := m.heading(m.running), s.warn.Render("experimental"); lipgloss.Width(h)+2+lipgloss.Width(mark) <= m.contentWidth() {
				title = spread(m.contentWidth(), h, mark)
			}
		}
	}
	if !done {
		warns = append(warns, styledLine{s.accent.Bold(true), m.question})
	}
	// An uninstall removes every file Bushi wrote, so naming them would be the plan again.
	return m.fitSummary(title, head, p.listed(m.status.ConfigDir, done, m.running != "uninstall"), warns, footer)
}

func (m Model) restartLine() string {
	return "Restart open " + product(m.status.Runtime) + " sessions so they load the new agent models."
}

// restartNeeded is whether a saved change reaches an agent file, which Claude Code reads at start; a
// built-in agent's override is read on each launch instead.
func (m Model) restartNeeded() bool {
	return slices.ContainsFunc(m.changes(), func(c install.AgentChange) bool { return !slices.Contains(config.BuiltinAgents, c.Name) })
}

// modelsSummary is the Models save result: the changes saved, the files written and the restart line.
func (m Model) modelsSummary(p planFiles, warns []styledLine, footer string) string {
	s := m.st
	n := len(p.created) + len(p.updated)
	noun := "files"
	if n == 1 {
		noun = "file"
	}
	files := fmt.Sprintf("%d %s updated in %s.", n, noun, home(m.status.ConfigDir))
	if m.compact() {
		files = fmt.Sprintf("%d %s updated", n, noun)
	}
	body := slices.Concat([]styledLine{{s.dim, files}}, warns)
	status := fmt.Sprintf("✓ Models updated in %d s", int(m.elapsed.Seconds()))
	if m.compact() {
		// The compact layout cuts each line to one, but the restart line wraps between words.
		if m.restartNeeded() {
			for _, l := range strings.Split(fitWords(m.restartLine(), m.contentWidth()), "\n") {
				body = append(body, styledLine{s.dim, l})
			}
		}
		return m.compactChanges(styledLine{s.ok, status}, body, footer)
	}
	if m.restartNeeded() {
		body = append(body, styledLine{s.dim, m.restartLine()})
	}
	return m.fitChanges(s.ok.Render(status), body, footer)
}

func (m Model) name() string { return strings.ToUpper(m.running[:1]) + m.running[1:] }

// fitSummary lays out the title, the head lines, the file list, the tail lines and the footer, the list
// capped at maxListed. An empty line is a blank one. A terminal too short for it loses, in turn, the blank lines, the wrapped lines,
// the files that do not fit, counted on a last line, and then lines from the top.
func (m Model) fitSummary(title string, head []styledLine, list []string, tail []styledLine, footer string) string {
	s, w := m.st, m.contentWidth()
	render := func(ls []styledLine, blank, wrap bool) []string {
		var out []string
		for _, l := range ls {
			switch {
			case l.text == "" && !blank:
			case wrap:
				out = append(out, l.style.Render(fitWords(l.text, w)))
			default:
				out = append(out, l.style.Render(ansi.Truncate(l.text, w, "…")))
			}
		}
		return out
	}
	files := func(keep int) []string {
		keep = min(keep, len(list))
		out := make([]string, 0, keep+1)
		for _, f := range list[:keep] {
			out = append(out, s.dim.Render(ansi.Truncate(f, w, "…")))
		}
		if keep < len(list) {
			out = append(out, s.dim.Render(fmt.Sprintf("  … %d more", len(list)-keep)))
		}
		return out
	}
	build := func(blank, wrap bool, keep int) string {
		parts := []string{title}
		if blank {
			parts = append(parts, "")
		}
		parts = slices.Concat(parts, render(head, blank, wrap), files(keep), render(tail, blank, wrap))
		if blank {
			parts = append(parts, "")
		}
		return strings.Join(append(parts, footer), "\n")
	}
	// The margin adds one line above the view.
	room := m.height - 1
	keep := min(len(list), maxListed)
	view := build(true, true, keep)
	if m.height == 0 || strings.Count(view, "\n") < room {
		return view
	}
	if view = build(false, true, keep); strings.Count(view, "\n") < room {
		return view
	}
	if view = build(false, false, keep); strings.Count(view, "\n") < room {
		return view
	}
	for keep > 0 {
		keep--
		if view = build(false, false, keep); strings.Count(view, "\n") < room {
			return view
		}
	}
	all := strings.Split(view, "\n")
	return strings.Join(all[max(len(all)-room, 0):], "\n")
}
