// Package tui is a thin layer over the operations the CLI commands call: no logic of its own.
package tui

import (
	"context"
	"fmt"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/pavp/bushi/internal/config"
	"github.com/pavp/bushi/internal/install"
	"github.com/pavp/bushi/internal/ops"
	"github.com/pavp/bushi/internal/selfupdate"
)

// checkTimeout keeps the menu's update check short; bushi upgrade --check itself allows minutes.
const checkTimeout = 10 * time.Second

type updateMsg struct {
	report selfupdate.Report
	err    error
}

var menu = []string{"Install", "Upgrade", "Uninstall", "Doctor", "Models", "Quit"}

type screen int

const (
	menuScreen screen = iota
	runScreen
	resultScreen
	uninstallScreen
	confirmScreen
	agentsScreen
	modelScreen
	effortScreen
	typeScreen
	reviewScreen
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
	check        context.Context
	cancelCheck  context.CancelFunc
	update       string
	upgrade      bool
	models       ops.Models
	modelsErr    error
	agent        int
	sel          int
	pending      config.AgentOverride
	typed        string
	efforts      []string
	freeID       bool
	// question and onYes describe the confirmation that follows a successful dry-run plan.
	question string
	onYes    func(Model) (tea.Model, tea.Cmd)
	// back counts the output lines scrolled up from the end; 0 follows the tail.
	back int
}

func New(o ops.Ops) Model {
	m := Model{ops: o, update: "checking for updates"}
	m.status, m.statusErr = o.Status()
	m.check, m.cancelCheck = context.WithTimeout(context.Background(), checkTimeout)
	return m
}

func (m Model) Init() tea.Cmd {
	return func() tea.Msg {
		r, err := m.ops.CheckUpdate(m.check)
		return updateMsg{r, err}
	}
}

// UpgradeRequested reports that the user chose Upgrade: the caller runs it once the terminal is
// restored, because the upgrade ends by exec'ing the new binary, which skips the program's cleanup.
func (m Model) UpgradeRequested() bool { return m.upgrade }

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
		m.cancelCheck()
		switch {
		case msg.err != nil:
			m.update = "could not verify the latest release"
		case !released(msg.report.Version):
			m.update = fmt.Sprintf("development build; the latest release is %s", msg.report.Latest)
		case msg.report.Available():
			m.update = fmt.Sprintf("bushi %s is available; choose Upgrade", msg.report.Latest)
		default:
			m.update = "bushi is up to date"
		}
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
		return m.key(msg)
	}
	return m, nil
}

func (m Model) key(msg tea.KeyPressMsg) (tea.Model, tea.Cmd) {
	k := msg.String()
	if m.screen == runScreen || m.screen == resultScreen || m.screen == confirmScreen {
		if back, ok := m.scroll(k); ok {
			m.back = back
			return m, nil
		}
	}
	switch m.screen {
	case agentsScreen, modelScreen, effortScreen, typeScreen, reviewScreen:
		return m.modelsKey(msg)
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
		if k == "y" || k == "Y" {
			return m.onYes(m)
		}
		m.screen, m.lines = menuScreen, nil
		return m, nil
	}
	switch k {
	case "q", "ctrl+c", "esc":
		return m.quit()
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
		return m.quit()
	case "Models":
		m.screen, m.sel = agentsScreen, 0
		m.models, m.modelsErr = m.ops.Models()
		return m, nil
	case "Upgrade":
		m.upgrade = true
		return m.quit()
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
	m.question = "Proceed with this uninstall? [y/N]"
	m.onYes = func(m Model) (tea.Model, tea.Cmd) { return m.uninstall(false) }
	return m.run("uninstall", func(w *lineWriter) (string, error) {
		opts.Out = w
		return "", m.ops.Uninstall(opts)
	})
}

func (m Model) run(name string, op func(w *lineWriter) (string, error)) (tea.Model, tea.Cmd) {
	m.screen, m.running, m.lines, m.back = runScreen, name, nil, 0
	m.op = start(op)
	return m, m.op.next()
}

func (m Model) View() tea.View {
	var b strings.Builder
	switch m.screen {
	case menuScreen:
		m.viewMenu(&b)
	case agentsScreen, modelScreen, effortScreen, typeScreen, reviewScreen:
		m.viewModels(&b)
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
	fmt.Fprintln(b, m.update)
	b.WriteString("\n")
	for i, item := range menu {
		cursor := "  "
		if i == m.cursor {
			cursor = "> "
		}
		fmt.Fprintf(b, "%s%s\n", cursor, item)
	}
}

// room is how many output lines fit above the status and scroll lines.
func (m Model) room() int { return max(m.height-4, 1) }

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

func (m Model) viewRun(b *strings.Builder) {
	lines, hint := m.lines, ""
	if m.height > 0 && len(lines) > m.room() {
		end := len(lines) - m.back
		start := max(end-m.room(), 0)
		lines = lines[start:end]
		hint = fmt.Sprintf("lines %d-%d of %d; up/down and pgup/pgdn scroll", start+1, end, len(m.lines))
	}
	for _, l := range lines {
		fmt.Fprintln(b, l)
	}
	b.WriteString("\n")
	switch {
	case m.screen == runScreen:
		fmt.Fprintf(b, "%s running; wait for it to finish\n", m.running)
	case m.screen == confirmScreen:
		fmt.Fprintln(b, m.question)
	case m.result.err != nil:
		fmt.Fprintf(b, "%s failed: %v; enter returns to the menu\n", m.running, m.result.err)
	case m.result.summary != "":
		fmt.Fprintf(b, "%s; enter returns to the menu\n", m.result.summary)
	default:
		fmt.Fprintf(b, "%s finished; enter returns to the menu\n", m.running)
	}
	if hint != "" {
		fmt.Fprintln(b, hint)
	}
}
