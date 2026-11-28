package main

import (
	"fmt"
	"io"
	"strings"

	"github.com/pavp/bushi/internal/config"
	"github.com/pavp/bushi/internal/install"
)

const (
	configSetUsage   = "bushi config: use config set <agent> [--model <model>] [--effort <level>] [--dry-run]"
	configResetUsage = "bushi config: use config reset <agent> [--dry-run]"
)

func runConfig(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || (args[0] != "set" && args[0] != "reset") {
		fmt.Fprintf(stderr, "bushi config: unknown subcommand; use config set or config reset\n")
		return 2
	}
	sub, rest := args[0], args[1:]
	change, dryRun, ok := parseAgentChange(rest, sub == "set")
	if !ok {
		fmt.Fprintln(stderr, map[string]string{"set": configSetUsage, "reset": configResetUsage}[sub])
		return 2
	}
	if code := runOperation("config "+sub, install.Install, install.Options{DryRun: dryRun, Agent: &change}, stdout, stderr); code != 0 || dryRun {
		return code
	}
	fmt.Fprintln(stdout, describeOverride(change))
	return 0
}

// parseAgentChange accepts an agent's short name (verifier) or its full name (bushi-verifier).
func parseAgentChange(args []string, set bool) (change install.AgentChange, dryRun, ok bool) {
	for i := 0; i < len(args); i++ {
		switch {
		case args[i] == "--dry-run":
			dryRun = true
		case set && args[i] == "--model" && i+1 < len(args):
			i++
			change.Override.Model = args[i]
		case set && args[i] == "--effort" && i+1 < len(args):
			i++
			change.Override.Effort = args[i]
		case change.Name == "" && !strings.HasPrefix(args[i], "-"):
			change.Name = args[i]
			if !strings.HasPrefix(change.Name, "bushi-") {
				change.Name = "bushi-" + change.Name
			}
		default:
			return change, false, false
		}
	}
	if change.Name == "" || (set && change.Override == (config.AgentOverride{})) {
		return change, false, false
	}
	return change, dryRun, true
}

func describeOverride(c install.AgentChange) string {
	o := c.Override
	switch {
	case o.Model == "" && o.Effort == "":
		return c.Name + ": inherits the session model and effort"
	case o.Model == "":
		return c.Name + ": session model, effort " + o.Effort
	case o.Effort == "":
		return c.Name + ": model " + o.Model + ", no effort setting"
	}
	return c.Name + ": model " + o.Model + ", effort " + o.Effort
}
