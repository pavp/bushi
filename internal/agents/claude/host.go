package claude

import (
	"github.com/pavp/bushi/internal/agents"
)

// claudeHost is Claude Code, the runtime of an event that names none.
var claudeHost = agents.Host{
	Product:          "Claude Code",
	Install:          "bushi install",
	BackgroundOption: "run_in_background",
	ZoneWindow:       "auto-compact window",
	RenderVersion:    RenderVersion,
	SessionWarnings:  sessionWarnings,
}

func hostOf(input agents.Event) agents.Host {
	if input.Host == nil {
		return claudeHost
	}
	return *input.Host
}

// logDir is where the running handler's logs go: the event's state directory, or Claude Code's outside a handler.
var logDir = configDir

// begin starts one handler call: it memoizes git and sends the logs to the event's state directory. The
// returned function ends it; a hook process answers one event, so calls never overlap.
func begin(input agents.Event) func() {
	end, was := memoGit(), logDir
	logDir = func() (string, error) {
		if input.StateDir == "" {
			return "", errNoStateDir
		}
		return input.StateDir, nil
	}
	return func() {
		logDir = was
		end()
	}
}

// backgroundWays names the ways to run a shell command in the background on h.
func backgroundWays(h agents.Host) string {
	if h.BackgroundOption == "" {
		return "a trailing &"
	}
	return h.BackgroundOption + " or a trailing &"
}
