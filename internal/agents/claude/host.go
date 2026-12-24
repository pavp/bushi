package claude

import (
	"slices"

	"github.com/pavp/bushi/internal/agents"
)

// claudeHost is Claude Code, the runtime of an event that names none.
var claudeHost = agents.Host{
	Product:          "Claude Code",
	Install:          "bushi install",
	BackgroundOption: "run_in_background",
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

// unserved are the rules the running handler's runtime cannot serve, see agents.Host.
var unserved []string

func isUnserved(r rule) bool { return slices.Contains(unserved, string(r)) }

// begin starts one handler call: it memoizes git and sends the logs to the event's state directory. The
// returned function ends it; a hook process answers one event, so calls never overlap.
func begin(input agents.Event) func() {
	end, was := memoGit(), logDir
	unserved = hostOf(input).Unserved
	logDir = func() (string, error) {
		if input.StateDir == "" {
			return "", errNoStateDir
		}
		return input.StateDir, nil
	}
	return func() {
		logDir, unserved = was, nil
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
