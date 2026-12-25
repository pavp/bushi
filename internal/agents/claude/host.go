package claude

import (
	"slices"

	"github.com/pavp/bushi/internal/agents"
	"github.com/pavp/bushi/internal/config"
)

// claudeHost is Claude Code, the runtime of an event that names none.
var claudeHost = agents.Host{
	Product:          "Claude Code",
	Install:          "bushi install",
	BackgroundOption: "run_in_background",
	// Its own permission list does what these do.
	Unserved:        []string{string(ruleSecretFiles), string(ruleDestructiveCommand)},
	RenderVersion:   RenderVersion,
	SessionWarnings: sessionWarnings,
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

// ownEfforts is the running handler's Host.OwnEfforts.
var ownEfforts bool

// loadConfig reads the Bushi config in dir as the running handler's runtime does.
func loadConfig(dir string) (*config.Config, error) { return config.LoadFor(dir, ownEfforts) }

func isUnserved(r rule) bool { return slices.Contains(unserved, string(r)) }

// begin starts one handler call: it memoizes git and sends the logs to the event's state directory. The
// returned function ends it; a hook process answers one event, so calls never overlap.
func begin(input agents.Event) func() {
	end, was := memoGit(), logDir
	host := hostOf(input)
	unserved, ownEfforts = host.Unserved, host.OwnEfforts
	logDir = func() (string, error) {
		if input.StateDir == "" {
			return "", errNoStateDir
		}
		return input.StateDir, nil
	}
	return func() {
		logDir, unserved, ownEfforts = was, nil, false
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
