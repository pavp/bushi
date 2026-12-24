package tui

import (
	"fmt"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/pavp/bushi/internal/config"
	"github.com/pavp/bushi/internal/content"
)

// openCodeModels is the Models table on an OpenCode install once its list of 2 + 44 models is read.
func openCodeModels(t *testing.T, w, h int) (*fakeOps, tea.Model) {
	t.Helper()
	f, m := onOpenCode(t, w, h)
	f.models.Catalog = []content.Model{{ID: "claude-agent/opus", EffortOptional: true}, {ID: "claude-agent/sonnet", EffortOptional: true},
		{ID: "opencode/deepseek", Efforts: []string{"low", "high", "max"}, EffortOptional: true}}
	for i := range 43 {
		f.models.Catalog = append(f.models.Catalog, content.Model{ID: fmt.Sprintf("opencode/m%02d", i), EffortOptional: true})
	}
	m, cmd := pickItem(t, m, "Models")
	return f, settle(t, m, cmd)
}

func hasAll(t *testing.T, state, view string, want ...string) {
	t.Helper()
	words, at := flat(view), 0
	for _, w := range want {
		i := strings.Index(words[at:], flat(w))
		if i < 0 {
			t.Errorf("%s: %q is missing or out of order:\n%s", state, w, view)
			return
		}
		at += i + len(flat(w))
	}
}

func TestTheModelsTableOnOpenCode(t *testing.T) {
	f, m := openCodeModels(t, 120, 40)
	hasAll(t, "table", plain(m), "Models OpenCode · ~/.config/opencode", "▸ bushi-writer claude-agent/sonnet —", "bushi-explorer opencode/deepseek ‹ low ›",
		"bushi-verifier session model default —", "Saved for this OpenCode install only. Claude Code installs keep their own models.")
	if v := plain(m); strings.Contains(v, "pinned") || strings.Contains(v, "general-purpose") {
		t.Errorf("the table speaks of Claude Code's models:\n%s", v)
	}
	m, _ = press(t, m, "right")
	hasAll(t, "no efforts", plain(m), "claude-agent/sonnet has no effort setting")
	m, _ = press(t, m, "down", "left")
	hasAll(t, "effort left out", plain(m), "bushi-explorer opencode/deepseek —", "● was opencode/deepseek · low")
	m, _ = press(t, m, "down", "right")
	hasAll(t, "session model", plain(m), "choose a model first")
	m, cmd := press(t, m, "s")
	settle(t, m, cmd)
	if n := len(f.installs); n != 1 || len(f.installs[0].Agents) != 1 || f.installs[0].Agents[0].Override != (config.AgentOverride{Model: "opencode/deepseek"}) {
		t.Errorf("saved %+v, want only the explorer's model without an effort", f.installs)
	}
}

func TestATypedOpenCodeModelIsCheckedAgainstItsList(t *testing.T) {
	_, m := openCodeModels(t, 120, 40)
	m, _ = press(t, m, "enter")
	picker := m.(Model)
	picker.sel = len(picker.options()) - 1
	m, _ = press(t, picker, "enter")
	typed := func(id string) tea.Model {
		out := m
		for _, r := range id {
			out, _ = press(t, out, string(r))
		}
		return out
	}
	hasAll(t, "listed", plain(typed("opencode/deepseek")), "Model ID for bushi-writer OpenCode", "✓ in OpenCode's list · effort: low, high, max", "enter choose • esc back")
	hasAll(t, "unlisted", plain(typed("example/some")), "● not in OpenCode's list; it is written as given and its effort is not checked", "enter choose")
	bare, _ := press(t, typed("sonnet"), "enter")
	hasAll(t, "no provider", plain(bare), "› sonnet_", "● write it as provider/model")
	if strings.Contains(plain(bare), "enter") {
		t.Errorf("enter is offered for a model without its provider:\n%s", plain(bare))
	}
	variant, _ := press(t, typed("opencode/deepseek#max"), "enter")
	hasAll(t, "variant", plain(variant), "bushi-writer opencode/deepseek ‹ max ›")
}

func TestTheModelsTableOpensBeforeOpenCodesListIsRead(t *testing.T) {
	f, m := onOpenCode(t, 120, 40)
	f.models.Catalog = []content.Model{{ID: "opencode/deepseek", Efforts: []string{"low", "high"}, EffortOptional: true}}
	m, cmd := pickItem(t, m, "Models")
	m, _ = press(t, m, "down", "right")
	hasAll(t, "reading", plain(m), "bushi-explorer opencode/deepseek ‹ low ›", "still reading the model list")
	m, _ = press(t, settle(t, m, cmd), "right")
	hasAll(t, "read", plain(m), "bushi-explorer opencode/deepseek ‹ high ›")
}
