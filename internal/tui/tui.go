// Package tui is a thin layer over the operations the CLI commands call: no logic of its own.
package tui

import (
	"context"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/pavp/bushi/internal/agents/opencode"
	"github.com/pavp/bushi/internal/config"
	"github.com/pavp/bushi/internal/engram"
	"github.com/pavp/bushi/internal/install"
	"github.com/pavp/bushi/internal/ops"
	"github.com/pavp/bushi/internal/selfupdate"
)

// checkTimeout keeps the menu's update check short; bushi upgrade --check itself allows minutes.
const checkTimeout = 10 * time.Second

// tickMsg turns the spinner and the elapsed time while an operation runs.
type tickMsg struct{}

func tick() tea.Cmd {
	return tea.Tick(100*time.Millisecond, func(time.Time) tea.Msg { return tickMsg{} })
}

// spinner is the run screen's braille spinner, one frame per tick.
var spinner = []string{"⠋", "⠙", "⠹", "⠸", "⠼", "⠴", "⠦", "⠧", "⠇", "⠏"}

// engramMsg carries the Engram restart probe, run beside the update check so the menu never waits on it.
type engramMsg struct{ plan engram.Plan }

type updateMsg struct {
	report selfupdate.Report
	err    error
	check  context.Context
}

var menu = []string{"Install", "Upgrade", "Models", "Doctor", "Uninstall", "Quit"}

// labelWidth is the status panel's label column and the menu's, unless Switch install widens it.
const labelWidth = 14

type updateState int

const (
	updateChecking updateState = iota
	updateUnverified
	updateDevelopment
	updateAvailable
	updateCurrent
)

type screen int

const (
	menuScreen screen = iota
	runScreen
	resultScreen
	uninstallScreen
	confirmScreen
	agentsScreen
	modelScreen
	typeScreen
	leaveScreen
	doctorScreen
	upgradeScreen
	selectScreen
	installScreen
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
	width     int
	st        styles
	// moved records that the user moved the cursor, so a late update check no longer places it.
	moved bool
	// agents is the home screen's summary of each agent's override.
	agents []ops.Agent
	// removeEngram is the one-shot --remove-engram box, cleared each time Uninstall opens.
	removeEngram bool
	planning     bool
	check        context.Context
	cancelCheck  context.CancelFunc
	update       updateState
	// restart is the latest Engram restart probe; Restart Engram shows only while it targets a stale server.
	restart engram.Plan
	report  selfupdate.Report
	// handoff is the running upgrade's, set when it replaced the binary.
	handoff *handoff
	// afterUpgrade marks the replaced binary's run: the menu opens under the start-up rules once its
	// result is left.
	afterUpgrade bool
	// upgradeCancel moves the Upgrade screen's choice to Cancel; upgradeFrom is the screen that opened
	// it, where leaving it or its result returns.
	upgradeCancel bool
	upgradeFrom   screen
	models        ops.Models
	modelsErr     error
	agent         int
	sel           int
	// staged holds the Models table's unapplied overrides by agent name; notice is its one-line message.
	staged map[string]config.AgentOverride
	notice string
	typed  string
	// leaveAfter is set by a save chosen on the way out of Models, so its result leads to the menu.
	leaveAfter bool
	// reading marks a provider list still being read; filter is the picker's text while filtering.
	reading   bool
	filtering bool
	filter    string
	// pinnedOpen unfolds the picker's pinned versions.
	pinnedOpen bool
	// question and onYes describe the confirmation that follows a successful dry-run plan.
	question string
	onYes    func(Model) (tea.Model, tea.Cmd)
	// back counts the output lines scrolled up from the end; 0 follows the tail.
	back int
	// showLog shows a result's or confirmation's full output instead of its summary.
	showLog bool
	// started, frame and elapsed time the running operation; stopAsked shows that ctrl+c cannot stop it.
	started   time.Time
	frame     int
	elapsed   time.Duration
	stopAsked bool
	doc       doctorState
	// other is the runtime Install offers besides the menu's own, installTo the choice between them, and
	// installFrom the install to go back to unless the other runtime's is made.
	other ops.InstallTarget
	// notOffered is the runtime Install leaves out because it cannot take Bushi.
	notOffered  ops.InstallTarget
	installTo   int
	installFrom *ops.Candidate
	// pick is the install selector's highlighted candidate; switching marks a selector opened from the menu.
	pick      int
	switching bool
}

func New(o ops.Ops) Model {
	m := Model{ops: o, st: newStyles(true)}
	m.startCheck()
	m.open()
	return m
}

// open applies the start-up rules: it reads the install, picks the one to open and places the cursor.
func (m *Model) open() {
	m.refresh()
	m.openOnlyRecorded()
	m.openSelector()
	m.cursor = m.suggestedIndex()
}

// openOnlyRecorded opens the one install the global record lists when the shell names no config
// directory and its default has no Bushi; a recorded install that is gone leaves the shell's directory.
func (m *Model) openOnlyRecorded() {
	s := m.status
	if m.statusErr != nil || s.Installed || s.ShellNamesDir || len(s.Recorded) != 1 || m.ops.Select(m.recordedInstall(s.Recorded[0])) != nil {
		return
	}
	m.refresh()
	if m.statusErr != nil || !m.status.Installed {
		_ = m.ops.Select(ops.Candidate{Dir: s.ConfigDir, Runtime: s.Runtime})
		m.refresh()
	}
}

// recordedInstall is the candidate for a recorded directory.
func (m Model) recordedInstall(dir string) ops.Candidate {
	if i := slices.IndexFunc(m.status.Candidates, func(c ops.Candidate) bool { return c.Recorded && c.Dir == dir }); i >= 0 {
		return m.status.Candidates[i]
	}
	return ops.Candidate{Dir: dir}
}

// refresh re-reads what the home screen shows about the install.
func (m *Model) refresh() {
	m.status, m.statusErr = m.ops.Status()
	m.agents = nil
	if agents, err := m.ops.Agents(); err == nil {
		m.agents = agents
	}
}

// startCheck puts the menu back to checking for updates; checkUpdate then runs the check.
func (m *Model) startCheck() {
	m.check, m.cancelCheck = context.WithTimeout(context.Background(), checkTimeout)
	m.update, m.report = updateChecking, selfupdate.Report{}
}

func (m Model) checkUpdate() tea.Cmd {
	return func() tea.Msg {
		r, err := m.ops.CheckUpdate(m.check)
		return updateMsg{r, err, m.check}
	}
}

// recheck asks again for what an upgrade can change: the releases left to install and the Engram server's version.
func (m *Model) recheck() tea.Cmd {
	m.cancelCheck()
	m.startCheck()
	m.moved = false
	return tea.Batch(m.checkUpdate(), m.probeEngram())
}

func (m Model) Init() tea.Cmd {
	if m.op != nil {
		return tea.Batch(m.checkUpdate(), m.probeEngram(), tea.RequestBackgroundColor, m.op.next(), tick())
	}
	return tea.Batch(m.checkUpdate(), m.probeEngram(), tea.RequestBackgroundColor)
}

// Handoff is set when an upgrade replaced the binary: the caller runs it once the terminal is restored,
// because it execs the new binary, which skips the program's cleanup.
func (m Model) Handoff() func() error {
	if m.handoff == nil {
		return nil
	}
	return m.handoff.run
}

func released(version string) bool {
	_, ok := selfupdate.ParseVersion(version)
	return ok
}

func (m Model) quit() (tea.Model, tea.Cmd) {
	m.cancelCheck()
	return m, tea.Quit
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case updateMsg:
		// A check that an upgrade outran still names the releases it installed.
		if msg.check != m.check {
			return m, nil
		}
		m.cancelCheck()
		m.report = msg.report
		switch {
		case msg.err != nil:
			m.update = updateUnverified
		case !released(msg.report.Version):
			m.update = updateDevelopment
		case msg.report.Available():
			m.update = updateAvailable
		default:
			m.update = updateCurrent
		}
		if !m.moved {
			m.cursor = m.suggestedIndex()
		}
	case tea.BackgroundColorMsg:
		m.st = newStyles(msg.IsDark())
	case tea.WindowSizeMsg:
		m.height, m.width = msg.Height, msg.Width
	case lineMsg:
		m.lines = append(m.lines, string(msg))
		return m, m.op.next()
	case engramMsg:
		// The probe can add or remove an item: keep the cursor on the item the user chose.
		was := m.items()[m.cursor]
		m.restart = msg.plan
		if !m.moved {
			m.cursor = m.suggestedIndex()
		} else if i := slices.Index(m.items(), was); i >= 0 {
			m.cursor = i
		} else {
			m.cursor = min(m.cursor, len(m.items())-1)
		}
	case catalogMsg:
		return m.catalogDone(msg), nil
	case doctorMsg:
		return m.doctorDone(msg), nil
	case tickMsg:
		if m.screen == runScreen || (m.screen == doctorScreen && m.doc.checking) {
			m.frame++
			return m, tick()
		}
	case doneMsg:
		if m.screen != runScreen {
			return m, nil
		}
		m.screen, m.result, m.op = resultScreen, msg, nil
		m.elapsed = time.Since(m.started)
		if m.Handoff() != nil {
			return m.quit()
		}
		if m.planning && msg.err == nil {
			m.screen = confirmScreen
		}
		m.planning = false
	case tea.KeyPressMsg:
		return m.key(msg)
	}
	return m, nil
}

func (m Model) key(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	k := msg.String()
	// ctrl+c quits from every screen; a running operation instead explains why it cannot stop.
	if k == "ctrl+c" && m.screen != runScreen {
		return m.quit()
	}
	// The Models save confirmation shows no output to scroll: every key but y goes back to the table.
	if (m.screen == runScreen || m.screen == resultScreen || (m.screen == confirmScreen && m.running != "models")) && !m.summarized() {
		if back, ok := m.scroll(k); ok {
			m.back = back
			return m, nil
		}
	}
	switch m.screen {
	case agentsScreen, modelScreen, typeScreen, leaveScreen:
		return m.modelsKey(msg)
	case doctorScreen:
		return m.doctorKey(k)
	case upgradeScreen:
		return m.upgradeKey(k)
	case selectScreen:
		return m.selectKey(k)
	case installScreen:
		return m.installKey(k)
	case runScreen:
		if k == "ctrl+c" {
			m.stopAsked = true
		}
		return m, nil
	case resultScreen:
		if k == "l" && (m.running == "install" || m.running == "models" || m.running == "upgrade") {
			m.showLog = !m.showLog
		}
		if k == "enter" || k == "esc" || k == "q" {
			m.screen, m.lines, m.showLog = menuScreen, nil, false
			if m.result.err != nil {
				m.leaveInstall()
			}
			m.installFrom = nil
			if m.afterUpgrade {
				m.afterUpgrade = false
				m.open()
				cmd := m.recheck()
				return m, cmd
			}
			m.refresh()
			if m.running == "upgrade" && m.upgradeFrom == selectScreen {
				m.screen = selectScreen
			}
			if m.running == "models" && k == "enter" && !m.leaveAfter {
				m = m.backToModels()
			}
			m.leaveAfter = false
			if m.running == "upgrade" {
				cmd := m.recheck()
				return m, cmd
			}
			if m.running == "restart engram" {
				m.moved = false
				return m, m.probeEngram()
			}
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
		if k == "y" || k == "Y" {
			return m.onYes(m)
		}
		if k == "l" && m.running != "models" {
			m.showLog = !m.showLog
			return m, nil
		}
		m.screen, m.lines, m.showLog = menuScreen, nil, false
		m.leaveInstall()
		if m.running == "models" {
			m.screen, m.leaveAfter = agentsScreen, false
		}
		return m, nil
	}
	switch k {
	case "q", "ctrl+c", "esc":
		return m.quit()
	case "up", "k":
		m.cursor, m.moved = max(m.cursor-1, 0), true
	case "down", "j":
		m.cursor, m.moved = min(m.cursor+1, len(m.items())-1), true
	case "enter":
		return m.choose(m.items()[m.cursor])
	}
	return m, nil
}

func (m Model) choose(item string) (tea.Model, tea.Cmd) {
	switch item {
	case "Quit":
		return m.quit()
	case "Models":
		m.screen, m.agent, m.staged, m.notice = agentsScreen, 0, nil, ""
		return m.readModels()
	case "Upgrade":
		m.screen, m.upgradeCancel, m.upgradeFrom = upgradeScreen, m.update == updateCurrent && !m.engramOnly(), menuScreen
		return m, nil
	case "Uninstall":
		m.screen, m.removeEngram = uninstallScreen, false
		return m, nil
	case "Restart Engram":
		return m.restartEngram(true)
	case "Install":
		return m.openInstall()
	case "Doctor":
		return m.openDoctor()
	case "Switch install":
		// A check or a model list reads the install it started on, even one since replaced; Select would move
		// it mid-run.
		if m.doc.pending > 0 || m.reading {
			return m, nil
		}
		m.screen, m.switching, m.staged = selectScreen, true, nil
		m.pick = max(slices.IndexFunc(m.status.Candidates, func(c ops.Candidate) bool {
			return c.Dir == m.status.ConfigDir && product(c.Runtime) == product(m.status.Runtime)
		}), 0)
	}
	return m, nil
}

// items are the menu's entries: Switch install only when the record lists another install to offer,
// and Upgrade only while this bushi owns at most one install, since it refreshes them all; with more,
// the selector's u upgrades.
func (m Model) items() []string {
	items := menu
	if m.ownInstalls() > 1 {
		items = slices.DeleteFunc(slices.Clone(menu), func(item string) bool { return item == "Upgrade" })
	}
	if m.staleEngram() {
		items = append(slices.Clone(items[:len(items)-1]), "Restart Engram", "Quit")
	}
	if m.recorded() < 2 {
		return items
	}
	return append(slices.Clone(items[:len(items)-1]), "Switch install", "Quit")
}

// uninstall shows the plan with a dry run and then runs for real, so no lock is held while the user reads it.
func (m Model) uninstall(dryRun bool) (tea.Model, tea.Cmd) {
	opts := install.Options{DryRun: dryRun, RemoveEngram: m.removeEngram}
	m.question = "Proceed with this uninstall? [y/N]"
	m.onYes = func(m Model) (tea.Model, tea.Cmd) { return m.uninstall(false) }
	return m.run("uninstall", func(w *lineWriter) (string, error) {
		opts.Out = w
		return "", m.ops.Uninstall(opts)
	})
}

func (m Model) run(name string, op func(w *lineWriter) (string, error)) (tea.Model, tea.Cmd) {
	m.screen, m.running, m.lines, m.back, m.showLog = runScreen, name, nil, 0, false
	m.started, m.frame, m.stopAsked = time.Now(), 0, false
	m.op = start(op)
	return m, tea.Batch(m.op.next(), tick())
}

func (m Model) View() tea.View {
	var b strings.Builder
	switch m.screen {
	case menuScreen:
		var menu strings.Builder
		m.viewMenu(&menu)
		b.WriteString(margin(menu.String()))
	case agentsScreen, modelScreen, typeScreen, leaveScreen:
		m.viewModels(&b)
	case confirmScreen:
		if m.running == "models" {
			m.viewModels(&b)
		} else {
			b.WriteString(margin(m.viewRun()))
		}
	case uninstallScreen:
		b.WriteString(margin(m.viewUninstall()))
	case doctorScreen:
		b.WriteString(margin(m.viewDoctor()))
	case upgradeScreen:
		b.WriteString(margin(m.viewUpgrade()))
	case installScreen:
		b.WriteString(margin(m.viewInstallChoice()))
	case selectScreen:
		b.WriteString(margin(m.viewSelect()))
	default:
		b.WriteString(margin(m.viewRun()))
	}
	v := tea.NewView(b.String())
	v.AltScreen = true
	return v
}

// contentWidth is the width every screen lays out to: the terminal's, less the margins, within limits.
func (m Model) contentWidth() int {
	if m.width == 0 {
		return 80
	}
	return min(max(m.width-6, 20), 100)
}

func (m Model) viewMenu(b *strings.Builder) {
	s, w := m.st, m.contentWidth()
	name := s.bold.Render("bushi") + " " + s.dim.Render(m.status.Version+" · "+product(m.status.Runtime))
	header := spread(w, name, ansi.Truncate(m.updateBadge(), max(w-lipgloss.Width(name)-2, 0), "…"))
	items, width := m.items(), labelWidth
	for _, item := range items {
		width = max(width, len(item)+2)
	}
	rows := make([]string, len(items))
	for i, item := range items {
		rows[i] = s.row(w, i == m.cursor, item, m.describe(item), width)
	}
	footer := s.footer(w, [2]string{"↑/↓", "move"}, [2]string{"enter", "select"}, [2]string{"q", "quit"})
	label, item, suggested := m.suggestion()
	// A terminal too short for the full layout loses, in turn, the blank lines and the "Suggested"
	// heading, the panel's wrapped lines, its Agents line and then the suggestion, whose item the
	// cursor already starts on, so the items and their keys stay on screen.
	var view string
	for compact := 0; compact <= 4; compact++ {
		parts := []string{header, m.statusPanel(w, compact >= 2, compact < 3)}
		if suggested && compact < 4 {
			// The button's padding and the enter hint take 11 columns.
			button := s.primary.Render("▸ " + ansi.Truncate(label, max(w-11, 1), "…"))
			if items[m.cursor] == item {
				button += "  " + s.dim.Render("enter")
			}
			if compact == 0 {
				button = s.dim.Render("Suggested") + "\n" + button
			}
			parts = append(parts, button)
		}
		parts = append(parts, strings.Join(rows, "\n"), footer)
		sep := "\n\n"
		if compact > 0 {
			sep = "\n"
		}
		// The margin adds one line above the view.
		if view = strings.Join(parts, sep); m.height == 0 || strings.Count(view, "\n")+2 <= m.height {
			break
		}
	}
	b.WriteString(view)
}

func (m Model) updateBadge() string {
	s := m.st
	switch m.update {
	case updateUnverified:
		return s.dim.Render("could not verify the latest release")
	case updateDevelopment:
		return s.dim.Render(fmt.Sprintf("development build; the latest release is %s", m.report.Latest))
	case updateAvailable:
		return s.warn.Render(fmt.Sprintf("%s available", m.report.Latest))
	case updateCurrent:
		if m.report.Engram != nil {
			return s.warn.Render(fmt.Sprintf("engram %s available", m.report.Engram.To))
		}
		return s.dim.Render("up to date")
	}
	return s.dim.Render("checking for updates")
}

// statusPanel shows the target and, with agents, the agents; oneLine cuts each value to its line
// instead of wrapping it.
func (m Model) statusPanel(w int, oneLine, agents bool) string {
	s := m.st
	var state string
	switch {
	case m.statusErr != nil:
		state = s.fail.Render(fmt.Sprintf("could not read the install: %v", m.statusErr))
	case !m.status.Installed:
		state = s.ink.Render(home(m.status.ConfigDir)) + "  " + s.dim.Render("● not installed")
	case !m.status.Current:
		state = s.ink.Render(home(m.status.ConfigDir)) + "  " + s.warn.Render("● installed by another bushi version; run install")
	default:
		state = s.ink.Render(home(m.status.ConfigDir)) + "  " + s.ok.Render("● installed, current")
	}
	// The value column wraps under itself; the panel's border and padding take 4 columns.
	valueWidth := max(w-4-labelWidth, 10)
	field, value := s.dim.Width(labelWidth), lipgloss.NewStyle().Width(valueWidth)
	line := func(label, v string) string {
		if oneLine {
			v = ansi.Truncate(v, valueWidth, "…")
		}
		return lipgloss.JoinHorizontal(lipgloss.Top, field.Render(label), value.Render(v))
	}
	onOpenCode := m.status.Runtime == opencode.RuntimeID
	var lines []string
	if onOpenCode && agents {
		name := strings.TrimSpace(product(m.status.Runtime) + " " + m.status.RuntimeVersion)
		lines = append(lines, line("Runtime", s.ink.Render(name)+"  "+s.warn.Render("experimental")))
	}
	lines = append(lines, line("Target", state))
	if sh := m.status.ShellDir; m.statusErr == nil && sh != "" && sh != m.status.ConfigDir {
		lines = append(lines, line("", s.warn.Render("this shell uses "+home(sh)+"; "+product(m.status.Runtime)+" started here does not load this install")))
	}
	if agents && len(m.agents) > 0 {
		// OpenCode's model names are too long to share a line.
		perLine, nameWidth := onOpenCode && !oneLine, 0
		if perLine {
			nameWidth = 10
		}
		parts := make([]string, len(m.agents))
		for i, a := range m.agents {
			name := strings.TrimPrefix(a.Name, "bushi-")
			parts[i] = s.ink.Width(max(nameWidth, len(name)+1)).Render(name) + m.overrideText(a.Override)
		}
		if perLine {
			lines = append(lines, line("Agents", strings.Join(parts, "\n")))
		} else {
			lines = append(lines, line("Agents", strings.Join(parts, "   ")))
		}
	}
	return s.panel.Width(w).Render(strings.Join(lines, "\n"))
}

// overrideText is an agent's override as the home screen shows it: the session model in dim, a set
// model in the accent, with its effort after a middle dot.
func (m Model) overrideText(o config.AgentOverride) string {
	if o.Model == "" {
		text := "session model"
		if o.Effort != "" {
			text += "·" + o.Effort
		}
		return m.st.dim.Render(text)
	}
	text := o.Model
	if o.Effort != "" {
		text += "·" + o.Effort
	}
	if m.status.Runtime == opencode.RuntimeID {
		return m.st.pinned.Render(text)
	}
	return m.st.accent.Render(text)
}

// suggestion is the one action the install's state calls for, if any, and the menu item that runs it.
func (m Model) suggestion() (label, item string, ok bool) {
	switch {
	case m.statusErr != nil:
		return "", "", false
	case !m.status.Installed:
		return "Install Bushi in " + home(m.status.ConfigDir), "Install", true
	case !m.status.Current:
		return "Re-install: written by another bushi version", "Install", true
	case m.update == updateAvailable && slices.Contains(m.items(), "Upgrade"):
		return fmt.Sprintf("Upgrade to %s", m.report.Latest), "Upgrade", true
	case m.engramOnly() && slices.Contains(m.items(), "Upgrade"):
		return fmt.Sprintf("Upgrade engram to %s", m.report.Engram.To), "Upgrade", true
	case m.staleEngram():
		return fmt.Sprintf("Restart Engram: %s → %s", m.restart.ServerVersion, m.restart.CLIVersion), "Restart Engram", true
	}
	return "", "", false
}

// engramOnly is an engram release while bushi itself is current, which bushi upgrade also installs.
func (m Model) engramOnly() bool { return m.update == updateCurrent && m.report.Engram != nil }

// suggestedIndex is where the cursor starts: on the suggestion, if any.
func (m Model) suggestedIndex() int {
	_, item, _ := m.suggestion()
	return max(slices.Index(m.items(), item), 0)
}

func (m Model) describe(item string) string {
	dir := home(m.status.ConfigDir)
	switch item {
	case "Install":
		if m.status.RuntimeProblem != "" {
			return "Install Bushi for Claude Code; this OpenCode cannot take it"
		}
		if m.status.Installed && m.status.Runtime == opencode.RuntimeID {
			return "Repair Bushi in " + dir + ", or install it for Claude Code"
		}
		if m.status.Installed {
			return "Repair or re-render Bushi in " + dir
		}
		return "Install Bushi in " + dir
	case "Upgrade":
		if m.update != updateAvailable {
			return "Update the binary, then this bushi's install (this bushi)"
		}
		via := ""
		switch m.report.Installed.Method {
		case selfupdate.Brew:
			via = " via Homebrew"
		case selfupdate.Release:
			via = " via a release download"
		}
		return fmt.Sprintf("%s → %s%s; the menu reopens on the new version", m.report.Version, m.report.Latest, via)
	case "Models":
		if m.status.Runtime == opencode.RuntimeID {
			return "Model and effort for writer, explorer and verifier on OpenCode"
		}
		return "Model and effort for each agent, general-purpose included"
	case "Doctor":
		return "Check this install; a toggle checks all installs"
	case "Uninstall":
		return "Remove Bushi from " + dir + " (shows the plan first)"
	case "Switch install":
		return installsRecorded(m.recorded()) + "; choose another"
	case "Restart Engram":
		return fmt.Sprintf("Server %s → %s; open sessions cannot save memory for seconds", m.restart.ServerVersion, m.restart.CLIVersion)
	}
	return ""
}

// recorded counts the candidates the global record lists; the shell's own target counts only when recorded.
func (m Model) recorded() int {
	n := 0
	for _, c := range m.status.Candidates {
		if c.Recorded {
			n++
		}
	}
	return n
}

// ownInstalls counts the recorded installs whose hooks run this bushi: those Upgrade refreshes.
func (m Model) ownInstalls() int {
	n := 0
	for _, c := range m.status.Candidates {
		if c.Recorded && c.Installed && c.Foreign == "" {
			n++
		}
	}
	return n
}

func installsRecorded(n int) string {
	if n == 1 {
		return "1 install recorded"
	}
	return fmt.Sprintf("%d installs recorded", n)
}

// home shortens a path under the home directory to ~.
func home(path string) string {
	h, err := os.UserHomeDir()
	if err != nil || h == "" || (path != h && !strings.HasPrefix(path, h+string(os.PathSeparator))) {
		return path
	}
	return "~" + strings.TrimPrefix(path, h)
}

// spread puts left and right at the two ends of a line of the given width.
func spread(width int, left, right string) string {
	gap := max(width-lipgloss.Width(left)-lipgloss.Width(right), 2)
	return left + strings.Repeat(" ", gap) + right
}

// margin sets a screen one line down and three columns in, as the design frames it.
func margin(s string) string {
	return "\n   " + strings.ReplaceAll(s, "\n", "\n   ")
}

// runChrome counts the run screen's lines around the output: the top margin, title, blank, status,
// the box's two borders and its position line, a blank and the footer's two lines.
const runChrome = 10

// room is how many output lines fit in the run screen's box.
func (m Model) room() int {
	// The footer is counted as if the output overflowed, its longest form.
	chrome := runChrome - 2 + lipgloss.Height(m.st.footer(m.contentWidth(), m.runKeys(true)...))
	if m.stopAsked && m.screen == runScreen {
		chrome += lipgloss.Height(m.stopNotice())
	}
	// runChrome counts one status line; a wrapped or two-line status takes more.
	chrome += lipgloss.Height(m.runStatus()) - 1
	return max(m.height-chrome, 1)
}

func (m Model) scroll(k string) (int, bool) {
	limit := 0
	if m.height > 0 {
		limit = max(len(m.lines)-m.room(), 0)
	}
	back := m.back
	switch k {
	case "up", "k":
		back++
	case "down", "j":
		back--
	case "pgup":
		back += m.room()
	case "pgdown":
		back -= m.room()
	case "home", "g":
		back = limit
	case "end", "G":
		back = 0
	default:
		return 0, false
	}
	return min(max(back, 0), limit), true
}

// title is a screen's first line: its name, the config dir and, on the right, an optional note.
func (m Model) title(name, right string) string {
	return spread(m.contentWidth(), m.heading(name), m.st.dim.Render(right))
}

// heading is a screen's name, the runtime and the config dir, or this bushi for Upgrade, which converges each of
// its installs.
func (m Model) heading(name string) string {
	where := product(m.status.Runtime) + " · " + home(m.status.ConfigDir)
	if name == "upgrade" {
		where = "this bushi"
	}
	return m.st.bold.Render(strings.ToUpper(name[:1])+name[1:]) + "  " + m.st.dim.Render(where)
}

// stopNotice is the boxed answer to ctrl+c while an operation runs; it wraps on a narrow terminal.
func (m Model) stopNotice() string {
	s := m.st
	notice := fmt.Sprintf("ctrl+c: the %s cannot be stopped safely; it ends on its own", m.running)
	return s.panel.BorderForeground(s.p.warn).Width(m.contentWidth()).Render(s.warn.Render(notice))
}

func (m Model) viewUninstall() string {
	s, w := m.st, m.contentWidth()
	box := "[ ]"
	if m.removeEngram {
		box = "[x]"
	}
	return m.title("uninstall", "") + "\n\n" +
		s.row(w, true, box, "also remove engram (only when this is the last Bushi install)", 4) + "\n\n" +
		s.footer(w, [2]string{"space", "toggle"}, [2]string{"enter", "show the plan"}, [2]string{"esc", "back"})
}

// verbs names what each operation is doing while it runs.
var verbs = map[string]string{"install": "Installing", "uninstall": "Uninstalling", "models": "Applying", "upgrade": "Upgrading", "restart engram": "Restarting"}

// staleEngram is a probe that found a local Engram server on another version and no reason to refuse.
func (m Model) staleEngram() bool {
	return m.restart.PID != 0 && m.restart.Nothing == "" && m.restart.Refusal == ""
}

func (m Model) probeEngram() tea.Cmd {
	return func() tea.Msg { return engramMsg{m.ops.EngramRestartPlan(context.Background())} }
}

// restartEngram shows the plan and asks first, as uninstall does, then restarts the server it planned.
func (m Model) restartEngram(plan bool) (tea.Model, tea.Cmd) {
	p := m.restart
	if plan {
		m.planning, m.question = true, "Restart the Engram server? [y/N]"
		m.onYes = func(m Model) (tea.Model, tea.Cmd) { return m.restartEngram(false) }
		return m.run("restart engram", func(w *lineWriter) (string, error) {
			_, err := io.WriteString(w, p.Describe())
			return "", err
		})
	}
	return m.run("restart engram", func(w *lineWriter) (string, error) { return "", m.ops.RestartEngram(p, w) })
}

// runStatus is the line, or lines, between the run screen's title and its output box, fitted to the width.
func (m Model) runStatus() string {
	s, w := m.st, m.contentWidth()
	name := strings.ToUpper(m.running[:1]) + m.running[1:]
	switch {
	case m.screen == runScreen:
		verb := verbs[m.running]
		if m.afterUpgrade {
			verb = "Updating installs"
		}
		return s.warn.Render(spinner[m.frame%len(spinner)]) + " " + s.ink.Render(fitWords(verb, w-2))
	case m.screen == confirmScreen:
		return s.accent.Bold(true).Render(fitWords(m.question, w))
	case m.running == "upgrade":
		head := m.upgradeLines()[0]
		return head.style.Render(fitWords(head.text, w))
	case m.result.err != nil:
		return s.fail.Render(fitWords(fmt.Sprintf("✗ %s failed: %v", name, m.result.err), w))
	case m.result.summary != "":
		return s.accent.Render("● ") + s.ink.Render(fitWords(m.result.summary, w-2))
	case m.running == "models":
		done := s.ok.Render(fitWords(fmt.Sprintf("✓ Models updated in %d s", int(m.elapsed.Seconds())), w))
		if !m.restartNeeded() {
			return done
		}
		return done + "\n" + s.dim.Render(fitWords(m.restartLine(), w))
	}
	return s.ok.Render(fitWords(fmt.Sprintf("✓ %s finished in %d s", name, int(m.elapsed.Seconds())), w))
}

// fitWords wraps s between words to width w and ends a word longer than the line in "…".
func fitWords(s string, w int) string {
	lines := strings.Split(ansi.Wordwrap(s, w, ""), "\n")
	for i, l := range lines {
		lines[i] = ansi.Truncate(l, w, "…")
	}
	return strings.Join(lines, "\n")
}

func (m Model) viewRun() string {
	if m.summarized() {
		return m.viewSummary()
	}
	s, w := m.st, m.contentWidth()
	right := ""
	if m.screen == runScreen {
		right = fmt.Sprintf("%02d:%02d", int(time.Since(m.started).Minutes()), int(time.Since(m.started).Seconds())%60)
	}
	status := m.runStatus()

	lines, position, overflow := m.lines, "", m.height > 0 && len(m.lines) > m.room()
	if overflow {
		end := len(lines) - m.back
		start := max(end-m.room(), 0)
		lines = lines[start:end]
		position = fmt.Sprintf("lines %d-%d of %d", start+1, end, len(m.lines))
	}
	inner := w - 4
	body := make([]string, len(lines), len(lines)+1)
	for i, l := range lines {
		body[i] = s.dim.Render(ansi.Truncate(l, inner, "…"))
	}
	if position != "" {
		body = append(body, lipgloss.PlaceHorizontal(inner, lipgloss.Right, s.dim.Render(position)))
	}
	out := m.title(m.running, right) + "\n\n" + status + "\n" + s.panel.Width(w).Render(strings.Join(body, "\n"))
	if m.stopAsked && m.screen == runScreen {
		out += "\n" + m.stopNotice()
	}

	return out + "\n\n" + s.footer(w, m.runKeys(overflow)...)
}

// runKeys are the run, result and confirm screens' footer keys; the scroll keys only when the output overflows.
func (m Model) runKeys(overflow bool) [][2]string {
	var keys [][2]string
	switch m.screen {
	case confirmScreen:
		keys = [][2]string{{"y", "proceed"}, {"l", map[bool]string{true: "summary", false: "plan"}[m.showLog]}, {"any other key", "cancels"}}
		if m.switchesHooks() {
			keys[0], keys[2] = [2]string{"y", "switch"}, [2]string{"n/esc", "back"}
		}
	case resultScreen:
		keys = [][2]string{{"enter", "back to the menu"}}
	}
	if m.running == "models" && m.screen == resultScreen && !m.leaveAfter {
		keys = [][2]string{{"enter", "back to Models"}, {"esc", "home"}}
	}
	if m.screen == resultScreen && (m.running == "install" || m.running == "models" || m.running == "upgrade") {
		keys = append(keys, [2]string{"l", map[bool]string{true: "summary", false: "log"}[m.showLog]})
	}
	if overflow {
		keys = append(keys, [2]string{"↑/↓ pgup/pgdn", "scroll"}, [2]string{"g/G", "top/follow"})
	}
	if m.screen == runScreen {
		keys = append(keys, [2]string{"", "waits for the run to end"})
	}
	return keys
}
