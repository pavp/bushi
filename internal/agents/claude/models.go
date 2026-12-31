package claude

import (
	"fmt"
	"slices"
	"strings"

	"github.com/pavp/bushi/internal/content"
)

var (
	allEfforts = content.EffortLevels
	noXHigh    = []string{"low", "medium", "high", "max"}
)

// models follows the effort table in Claude Code's model configuration docs; models it does not list
// have no effort setting. Aliases accept every level because the model behind them moves.
var models = []content.Model{
	{ID: "sonnet", Efforts: allEfforts, Alias: true},
	{ID: "opus", Efforts: allEfforts, Alias: true},
	{ID: "haiku", Efforts: allEfforts, Alias: true},
	{ID: "fable", Efforts: allEfforts, Alias: true},
	{ID: "claude-fable-5-2", Efforts: allEfforts},
	{ID: "claude-fable-5-1", Efforts: allEfforts},
	{ID: "claude-fable-5", Efforts: allEfforts},
	{ID: "claude-opus-5-6", Efforts: allEfforts},
	{ID: "claude-sonnet-5-6", Efforts: allEfforts},
	{ID: "claude-opus-5-5", Efforts: allEfforts},
	{ID: "claude-sonnet-5-5", Efforts: allEfforts},
	{ID: "claude-haiku-5-5", Efforts: allEfforts},
	{ID: "claude-opus-5", Efforts: allEfforts},
	{ID: "claude-sonnet-5", Efforts: allEfforts},
	{ID: "claude-opus-4-8", Efforts: allEfforts},
	{ID: "claude-opus-4-7", Efforts: allEfforts},
	{ID: "claude-opus-4-6", Efforts: noXHigh},
	{ID: "claude-sonnet-4-6", Efforts: noXHigh},
	{ID: "claude-sonnet-4-5"},
	{ID: "claude-haiku-4-5"},
	{ID: "claude-opus-4-1"},
}

// CheckOverride refuses OpenCode's built-in agent, and a model for Claude Code's own that is not an alias: its
// override reaches Claude Code as the launch's model parameter, which takes an alias only.
func (a Adapter) CheckOverride(agent, model, _ string) error {
	builtin := a.Features().Vocabulary.BuiltinAgent()
	names := append(content.AgentNames(), builtin)
	switch {
	case !slices.Contains(names, agent):
		return fmt.Errorf("%s is an agent of OpenCode; on Claude Code set one of %s", agent, strings.Join(names, ", "))
	case agent != builtin || model == "":
		return nil
	}
	var aliases []string
	for _, m := range models {
		if m.Alias {
			aliases = append(aliases, m.ID)
		}
	}
	if !slices.Contains(aliases, model) {
		return fmt.Errorf("%s: model %q is not a model alias; use one of %s", agent, model, strings.Join(aliases, ", "))
	}
	return nil
}

// Models returns the model catalog the override is checked against.
func (a Adapter) Models() []content.Model { return models }
