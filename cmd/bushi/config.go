package main

import (
	"cmp"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/pavp/bushi/internal/agents/opencode"
	"github.com/pavp/bushi/internal/config"
	"github.com/pavp/bushi/internal/install"
)

const (
	configSetUsage   = "bushi config: use config set <agent> [--model <model>] [--effort <level>] [--dry-run] [--runtime <runtime>]"
	configResetUsage = "bushi config: use config reset <agent> [--dry-run] [--runtime <runtime>]"
)

func runConfig(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || (args[0] != "set" && args[0] != "reset") {
		fmt.Fprintf(stderr, "bushi config: unknown subcommand; use config set or config reset\n")
		return 2
	}
	sub, rest := args[0], args[1:]
	change, runtimeID, dryRun, ok := parseAgentChange(rest, sub == "set")
	if !ok {
		fmt.Fprintln(stderr, map[string]string{"set": configSetUsage, "reset": configResetUsage}[sub])
		return 2
	}
	if code := runOperation("config "+sub, operations.Install, install.Options{RuntimeID: runtimeID, DryRun: dryRun, Agents: []install.AgentChange{change}}, stdout, stderr); code != 0 || dryRun {
		return code
	}
	// Read back, since the install drops an effort the model does not have.
	adapter, _, err := resolveRuntime(cmp.Or(runtimeID, selectedRuntime))
	if err == nil {
		var cfg *config.Config
		if cfg, err = config.LoadFor(adapter.ConfigDir(), adapter.Features().OwnEfforts); err == nil {
			fmt.Fprintln(stdout, change.Name+": "+cfg.Agents[change.Name].Describe())
			return 0
		}
	}
	fmt.Fprintf(stderr, "bushi config %s: %v\n", sub, err)
	return 1
}

// parseAgentChange accepts an agent's short name (verifier), its full name (bushi-verifier) or a built-in's name (general-purpose, general).
func parseAgentChange(args []string, set bool) (change install.AgentChange, runtimeID string, dryRun, ok bool) {
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--dry-run":
			dryRun = true
		case args[i] == "--runtime" && i+1 < len(args):
			i++
			runtimeID = args[i]
		case set && args[i] == "--model" && i+1 < len(args):
			i++
			change.Override.Model = args[i]
		case set && args[i] == "--effort" && i+1 < len(args):
			i++
			change.Override.Effort = args[i]
		case change.Name == "" && !strings.HasPrefix(args[i], "-"):
			change.Name = args[i]
			if !strings.HasPrefix(change.Name, "bushi-") && !slices.Contains(config.BuiltinAgents, change.Name) {
				change.Name = "bushi-" + change.Name
			}
		default:
			return change, runtimeID, false, false
		}
	}
	// OpenCode names a model's variant after a #; Bushi keeps it as the effort.
	if model, variant, found := strings.Cut(change.Override.Model, "#"); found && runtimeID == opencode.RuntimeID {
		if change.Override.Effort != "" {
			return change, runtimeID, false, false
		}
		change.Override = config.AgentOverride{Model: model, Effort: variant}
	}
	if change.Name == "" || (set && change.Override == (config.AgentOverride{})) {
		return change, runtimeID, false, false
	}
	return change, runtimeID, dryRun, true
}
