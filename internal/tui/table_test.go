package tui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/pavp/bushi/internal/config"
	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/ops"
)

// tableAt opens the Models table with a pinned model staged for the writer and xhigh for the verifier.
func tableAt(t *testing.T, width, height int) tea.Model {
	t.Helper()
	f := modelsFake()
	f.status.ConfigDir = "/home/user/.claude-bushi"
	m := pick(t, models(t, f, "bushi-writer"), "claude-opus-4-6")
	m, _ = press(t, m, "down", "down", "right")
	m, _ = m.Update(tea.WindowSizeMsg{Width: width, Height: height})
	return m
}

func TestTheModelsTableKeepsItsLayoutAtSixtyByTwentyAndWider(t *testing.T) {
	for _, c := range []struct {
		width, height int
		want          string
	}{
		{60, 20, "\n   Models  /home/user/.claude-bushi      2 changes staged\n   warning: CLAUDE_CODE_EFFORT_LEVEL in settings.json ta…\n   \n     Agent           Model                   Effort\n     bushi-writer    claude-opus-4-6  pinned ‹ high ›\n       ● was session model\n     bushi-explorer  session model  default  ‹ low ›\n   ▸ bushi-verifier  opus  tracks latest     ‹ xhigh ›   \n       Independent verifier.\n       ● was opus · high\n   \n   ──────────────────────────────────────────────────────\n   ↑/↓ agent • enter model • ←/→ effort • r reset\n   R reset all • s save • esc back"},
		{110, 40, "\n   Models  /home/user/.claude-bushi                                                    2 changes staged\n   warning: CLAUDE_CODE_EFFORT_LEVEL in settings.json takes precedence over the agents' effort\n   \n     Agent           Model                                                                 Effort\n     bushi-writer    claude-opus-4-6  pinned                                               ‹ high ›\n       ● was session model\n     bushi-explorer  session model  default                                                ‹ low ›\n   ▸ bushi-verifier  opus  tracks latest                                                   ‹ xhigh ›   \n       Independent verifier.\n       ● was opus · high\n   \n   ────────────────────────────────────────────────────────────────────────────────────────────────────\n   ↑/↓ agent • enter model • ←/→ effort • r reset • R reset all • s save • esc back"},
	} {
		if got := plain(tableAt(t, c.width, c.height)); got != c.want {
			t.Errorf("%dx%d:\n%s\nwant:\n%s", c.width, c.height, got, c.want)
		}
	}
}

// fitsTheTerminal checks that a view's lines fit the terminal and that the table's footer ends it.
func fitsTheTerminal(t *testing.T, name, view string, width, height int) {
	t.Helper()
	fitsTheTerminalEndingWith(t, name, view, "esc back", width, height)
}

// fitsTheTerminalEndingWith checks that a view's lines fit the terminal and that the footer's rule and
// keys, the last of them last, end it.
func fitsTheTerminalEndingWith(t *testing.T, name, view, last string, width, height int) {
	t.Helper()
	lines := strings.Split(view, "\n")
	if len(lines) > height {
		t.Errorf("%s: %d lines on a %d-line terminal:\n%s", name, len(lines), height, view)
	}
	for _, l := range lines {
		if lipgloss.Width(l) > width {
			t.Errorf("%s: a %d-column line: %q", name, lipgloss.Width(l), l)
		}
	}
	rule := -1
	for i, l := range lines {
		if strings.Contains(l, "────") {
			rule = i
		}
	}
	if rule < 0 || len(lines)-rule > 4 || !strings.HasSuffix(view, last) {
		t.Errorf("%s: the footer is not the last lines:\n%s", name, view)
	}
}

func TestTheModelsTableMatchesTheShortTerminalsDesignAtFortyByFifteen(t *testing.T) {
	dir, err := os.UserHomeDir()
	if err != nil {
		t.Skip("no home directory")
	}
	f := &fakeOps{models: ops.Models{
		Agents: []ops.Agent{
			{Name: "bushi-writer", Role: "Bounded implementation worker."},
			{Name: "bushi-explorer", Role: "Read-only explorer."},
			{Name: "bushi-verifier", Override: config.AgentOverride{Model: "claude-sonnet-4-5"}, Role: "Independent verifier."},
		},
		Catalog: []content.Model{
			{ID: "sonnet", Efforts: []string{"low", "medium", "high"}, Alias: true},
			{ID: "claude-sonnet-4-5"},
		},
	}}
	f.status.ConfigDir = filepath.Join(dir, ".claude-bushi")
	m := pick(t, models(t, f, "bushi-writer"), "sonnet")
	m, _ = m.Update(tea.WindowSizeMsg{Width: 40, Height: 15})
	want := strings.Join([]string{
		"",
		"   Models  ~/.claude-bushi  1 staged",
		"   ",
		"     Agent      Model      Effort",
		"   ▸ writer ●   sonnet     ‹ high ›  ",
		"     explorer   session    —",
		"     verifier   claude-so… n/a",
		"   ",
		"   ",
		"   ",
		"   ",
		"   ──────────────────────────────────",
		"   ↑/↓ agent • enter model",
		"   ←/→ effort • r reset • R reset all",
		"   s save • esc back",
	}, "\n")
	if got := plain(m); got != want {
		t.Errorf("40x15:\n%s\nwant:\n%s", got, want)
	}
}

func TestTheCompactModelsTableFitsShortTerminals(t *testing.T) {
	for _, c := range []struct {
		width, height int
		want, gone    []string
	}{
		{40, 10, []string{"  writer ●", "  explorer ●", "▸ verifier ●", "opus", "3 staged"}, []string{"warning"}},
		{80, 15, []string{"  writer ●", "  explorer ●", "▸ verifier ●", "warning: CLAUDE_CODE_EFFORT_LEVEL", "3 staged"}, nil},
		{40, 8, []string{"▸ verifier ●", "3 staged"}, []string{"warning", "  writer"}},
	} {
		m, _ := New(modelsFake()).Update(tea.WindowSizeMsg{Width: c.width, Height: c.height})
		m, _ = choose(t, m, "Models")
		m, _ = press(t, m, "right", "down", "right", "down", "right")
		name, v := fmt.Sprintf("%dx%d", c.width, c.height), plain(m)
		fitsTheTerminal(t, name, v, c.width, c.height)
		for _, w := range c.want {
			if !strings.Contains(v, w) {
				t.Errorf("%s: lacks %q:\n%s", name, w, v)
			}
		}
		for _, g := range append(c.gone, "bushi-", "tracks latest", "pinned", "default", "Independent verifier.", "was opus", "changes staged") {
			if strings.Contains(v, g) {
				t.Errorf("%s: shows %q:\n%s", name, g, v)
			}
		}
	}
	m, _ := New(modelsFake()).Update(tea.WindowSizeMsg{Width: 40, Height: 10})
	m, _ = choose(t, m, "Models")
	m, _ = press(t, m, "s")
	fitsTheTerminal(t, "40x10 notice", plain(m), 40, 10)
}
