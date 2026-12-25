package tui

import (
	"errors"
	"regexp"
	"strings"
	"testing"

	"charm.land/lipgloss/v2"

	"github.com/pavp/bushi/internal/content"
)

var highlightedM = regexp.MustCompile(`▸ . m\d\d`)

func TestThePickerGroupsOpenCodesModelsByProvider(t *testing.T) {
	_, m := openCodeModels(t, 120, 24)
	m, _ = press(t, m, "down", "enter")
	hasAll(t, "picker", plain(m), "Model for bushi-explorer OpenCode · now: opencode/deepseek · low", "/ filter 46 models by provider or name",
		"○ Session model what you run OpenCode with (default)", "claude-agent 2 models", "○ opus", "○ sonnet", "opencode 44 models",
		"▸ ● deepseek effort: low, high, max", "more below", "Other model… type it as provider/model",
		"↑/↓ move • enter choose • / filter • t type a model • esc back")
	m, _ = press(t, m, "up", "enter")
	hasAll(t, "chosen", plain(m), "▸ bushi-explorer claude-agent/sonnet —")
	for _, size := range [][2]int{{120, 24}, {80, 24}, {60, 20}, {40, 15}} {
		_, m := openCodeModels(t, size[0], size[1])
		m, _ = press(t, m, "enter")
		for range 48 {
			view := plain(m)
			if !strings.HasSuffix(strings.TrimSpace(view), "esc back") || strings.Count(view, "\n") >= size[1] || lipgloss.Width(view) > size[0] || !strings.Contains(view, "▸ ") {
				t.Fatalf("%v: the footer, the highlight or a line is off screen:\n%s", size, view)
			}
			if highlightedM.MatchString(view) && !strings.Contains(view, "  opencode  44 models") {
				t.Fatalf("%v: a model is listed without its provider:\n%s", size, view)
			}
			m, _ = press(t, m, "down")
		}
	}
}

func TestThePickerFiltersOpenCodesModels(t *testing.T) {
	_, m := openCodeModels(t, 80, 30)
	m, _ = press(t, m, "enter", "/", "D", "e", "e", "p")
	hasAll(t, "filter", plain(m), "/ Deep_ 1 of 46 models", "opencode", "▸ ○ deepseek", "↑/↓ move • enter choose • esc clear filter")
	if v := plain(m); strings.Contains(v, "Session model") || strings.Contains(v, "sonnet") {
		t.Errorf("the filter keeps what does not match:\n%s", v)
	}
	chosen, _ := press(t, m, "enter")
	hasAll(t, "filtered choice", plain(chosen), "bushi-writer opencode/deepseek —")
	m, _ = press(t, m, "x")
	hasAll(t, "no match", plain(m), "/ Deepx_ 0 of 46 models", `No model matches "Deepx".`, "Press enter to type it as provider/model.", "enter type a model • esc clear filter")
	typed, _ := press(t, m, "enter")
	hasAll(t, "typed from the filter", plain(typed), "› Deepx_", "● write it as provider/model")
	m, _ = press(t, m, "esc")
	hasAll(t, "cleared", plain(m), "/ filter 46 models", "Session model")
}

func TestThePickerWhileAndWithoutOpenCodesList(t *testing.T) {
	f, m := onOpenCode(t, 80, 24)
	f.models.CatalogErr = errors.New("no service")
	m, cmd := pickItem(t, m, "Models")
	reading, _ := press(t, m, "enter")
	hasAll(t, "reading", plain(reading), "Reading OpenCode's model list", "Session model", "Other model…")
	m = settle(t, reading, cmd)
	hasAll(t, "unreadable", plain(m), "● Could not read OpenCode's model list: no service", "○ Session model", "Other model… type it as provider/model",
		"A typed model is saved as given, not checked.", "r read again • esc back")
	f.models.CatalogErr, f.models.Catalog = nil, []content.Model{{ID: "acme/x", EffortOptional: true}}
	m, cmd = press(t, m, "r")
	hasAll(t, "read again", plain(settle(t, m, cmd)), "acme 1 model", "○ x")
	m, _ = press(t, settle(t, m, cmd), "t")
	hasAll(t, "t", plain(m), "Model ID for bushi-writer")
}

func TestThePickerShowsAndFiltersByOpenCodesModelNames(t *testing.T) {
	f, m := onOpenCode(t, 120, 40)
	f.models.Catalog = []content.Model{{ID: "claude-agent/fable", Name: "Claude Fable 5.2", EffortOptional: true},
		{ID: "claude-agent/opus", Name: "Claude Opus 5.6", Efforts: []string{"low", "max"}, EffortOptional: true}, {ID: "opencode/plain", EffortOptional: true}}
	m, cmd := pickItem(t, m, "Models")
	m, _ = press(t, settle(t, m, cmd), "enter")
	hasAll(t, "names", plain(m), "○ fable Claude Fable 5.2", "○ opus Claude Opus 5.6 · effort: low, max", "○ plain")
	m, _ = press(t, m, "/", "O", "P", "U", "S", " ", "5", ".", "6")
	hasAll(t, "by name", plain(m), "/ OPUS 5.6_ 1 of 3 models", "▸ ○ opus Claude Opus 5.6")
	m, _ = press(t, m, "enter")
	hasAll(t, "chosen", plain(m), "▸ bushi-writer claude-agent/opus —")
}
