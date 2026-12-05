package tui

import (
	"errors"
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/pavp/bushi/internal/install"
)

// modelsResult saves two staged changes whose install prints n lines, then returns the result screen.
func modelsResult(t *testing.T, w, h, n int, err error) tea.Model {
	t.Helper()
	f := modelsFake()
	f.install = func(o install.Options) error {
		for i := 0; i < n; i++ {
			fmt.Fprintf(o.Out, "line %03d\n", i)
		}
		return err
	}
	m, _ := stagedTwo(t, f).Update(tea.WindowSizeMsg{Width: w, Height: h})
	m, cmd := m.Update(key("s"))
	m = settle(t, m, cmd)
	m, cmd = m.Update(key("y"))
	m = settle(t, m, cmd)
	if m.(Model).screen != resultScreen {
		t.Fatalf("no result screen:\n%s", plain(m))
	}
	return m
}

func TestTheModelsResultKeepsItsFooterAndWrapsItsStatusBetweenWords(t *testing.T) {
	failure := errors.New("the claude config directory could not be written because the disk is full")
	for _, size := range [][2]int{{40, 15}, {60, 20}, {110, 40}} {
		w, h := size[0], size[1]
		for _, c := range []struct {
			name  string
			lines int
			err   error
			words []string
		}{
			{"saved with long output", 200, nil, []string{"Restart", "open", "Claude", "Code", "sessions", "so", "they", "load", "the", "new", "agent", "models."}},
			{"saved with short output", 1, nil, []string{"sessions", "models."}},
			{"failed", 200, failure, []string{"Models", "failed:", "config", "directory", "written", "because", "disk", "full"}},
		} {
			name := fmt.Sprintf("%dx%d %s", w, h, c.name)
			v := plain(modelsResult(t, w, h, c.lines, c.err))
			lines := strings.Split(v, "\n")
			if len(lines) > h {
				t.Errorf("%s: %d lines on a %d-line terminal:\n%s", name, len(lines), h, v)
			}
			words := map[string]bool{}
			for _, l := range lines {
				if lipgloss.Width(l) > w {
					t.Errorf("%s: a %d-column line: %q", name, lipgloss.Width(l), l)
				}
				for _, f := range strings.Fields(l) {
					words[f] = true
				}
			}
			for _, want := range c.words {
				if !words[want] {
					t.Errorf("%s: the word %q is cut or missing:\n%s", name, want, v)
				}
			}
			if last := strings.TrimRight(lines[len(lines)-1], " "); !strings.HasSuffix(last, "esc home") && !strings.Contains(v[strings.LastIndex(v, "─"):], "esc home") {
				t.Errorf("%s: the footer is not the last lines:\n%s", name, v)
			}
		}
	}
}
