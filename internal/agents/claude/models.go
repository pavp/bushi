package claude

import (
	"fmt"
	"slices"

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

// CheckOverride refuses an effort level Claude Code does not know, which the shared config accepts for other runtimes.
func (a Adapter) CheckOverride(agent, _, effort string) error {
	if effort != "" && !slices.Contains(allEfforts, effort) {
		return fmt.Errorf("agents.%s: unknown effort %q (known: %v)", agent, effort, allEfforts)
	}
	return nil
}

// Models returns the model catalog the override is checked against.
func (a Adapter) Models() []content.Model { return models }
