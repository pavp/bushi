package tui

import (
	"slices"

	"github.com/pavp/bushi/internal/agents/claude"
	"github.com/pavp/bushi/internal/agents/opencode"
	"github.com/pavp/bushi/internal/ops"
)

// product is a runtime's name on every screen; a status that names none is Claude Code's.
func product(runtimeID string) string {
	if runtimeID == opencode.RuntimeID {
		return "OpenCode"
	}
	return "Claude Code"
}

// UpgradeNotes is what the runtimes u refreshed need before they run what it upgraded, one line each. From is empty
// when bushi was already current, and engram may have changed all the same.
func UpgradeNotes(u ops.Upgraded) []string {
	var lines []string
	onOpenCode := slices.Contains(u.Runtimes, opencode.RuntimeID)
	if u.From != "" && (len(u.Runtimes) == 0 || slices.Contains(u.Runtimes, claude.RuntimeID)) {
		lines = append(lines, "Restart your Claude Code sessions: running ones keep the old hooks and engram.")
	}
	if u.From != "" && onOpenCode {
		lines = append(lines, "A running OpenCode loads the new version by itself.")
	}
	if u.EngramFrom != u.EngramTo && onOpenCode {
		lines = append(lines, "To use the new engram in OpenCode, run opencode service restart; it ends the sessions running in it.")
	}
	return lines
}

// runs names what carries Bushi's calls in a runtime, as a sentence about the bushi it runs starts.
func runs(runtimeID string) string {
	if runtimeID == opencode.RuntimeID {
		return "plugin runs"
	}
	return "hooks run"
}
