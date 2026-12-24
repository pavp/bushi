package tui

import (
	"slices"
	"strings"

	"github.com/pavp/bushi/internal/agents/opencode"
)

// product is a runtime's name on every screen; a status that names none is Claude Code's.
func product(runtimeID string) string {
	if runtimeID == opencode.RuntimeID {
		return "OpenCode"
	}
	return "Claude Code"
}

// products joins the names of runtimeIDs as a sentence reads them.
func products(runtimeIDs []string) string {
	if len(runtimeIDs) == 0 {
		return product("")
	}
	names := make([]string, len(runtimeIDs))
	for i, id := range runtimeIDs {
		names[i] = product(id)
	}
	return strings.Join(names, " and ")
}

// RestartLine is what an upgrade that refreshed runtimeIDs' installs asks for.
func RestartLine(runtimeIDs []string) string {
	kept := "hooks and engram"
	if slices.Contains(runtimeIDs, opencode.RuntimeID) {
		kept = "plugin and agents"
		if len(runtimeIDs) > 1 {
			kept = "hooks, plugin and engram"
		}
	}
	return "Restart your " + products(runtimeIDs) + " sessions: running ones keep the old " + kept + "."
}

// runs names what carries Bushi's calls in a runtime, as a sentence about the bushi it runs starts.
func runs(runtimeID string) string {
	if runtimeID == opencode.RuntimeID {
		return "plugin runs"
	}
	return "hooks run"
}
