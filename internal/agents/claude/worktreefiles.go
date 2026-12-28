package claude

import (
	"fmt"
	"strings"

	"github.com/pavp/bushi/internal/agents"
	"github.com/pavp/bushi/internal/config"
	"github.com/pavp/bushi/internal/worktree"
)

// toldFiles is what copyLocalFiles said as the agent is told it.
func toldFiles(said string) string {
	if said == "" {
		return ""
	}
	return said + " Never read or copy such files yourself; if the project needs one that is missing, tell the user.\n"
}

// copyLocalFiles brings the main checkout's ignored local files into the linked worktree that holds dir, and says
// which, by name only, or why it could not. It is "" when there was nothing to copy.
func copyLocalFiles(input agents.Event, dir string) string {
	if dir == "" {
		return ""
	}
	if input.StateDir != "" {
		// A config that cannot be read may hold the opt-out.
		if cfg, err := loadConfig(input.StateDir); err != nil || cfg.OptedOut(config.OptOutWorktreeFiles) {
			return ""
		}
	}
	copied, err := worktree.CopyIgnored(dir)
	if top, topErr := gitOutput(dir, "rev-parse", "--show-toplevel"); topErr == nil {
		dir = top
	}
	said := ""
	if n := len(copied); n > 0 {
		names := strings.Join(copied[:min(n, 10)], ", ")
		if n > 10 {
			names += fmt.Sprintf(" and %d more", n-10)
		}
		said = fmt.Sprintf("Bushi copied %s from the main checkout into the worktree %s.", names, dir)
	}
	switch {
	case err != nil && said == "":
		said = fmt.Sprintf("Bushi copied no local files from the main checkout into the worktree %s: %v.", dir, err)
	case err != nil:
		said += fmt.Sprintf(" It could not copy the rest: %v.", err)
	}
	return said
}

// AfterWorktree answers Claude Code's EnterWorktree, whose event comes from inside the worktree it entered.
func AfterWorktree(input agents.Event) (agents.Decision, error) {
	defer begin(input)()
	return agents.Decision{Context: toldFiles(copyLocalFiles(input, input.Cwd))}, nil
}

// copyIntoAdded does it for each worktree a shell command that ended added.
func copyIntoAdded(input agents.Event) []string {
	var msgs []string
	for _, sc := range shellCommands(input.Tool.Command, input.Cwd) {
		words := withoutKeywords(sc.words)
		if len(words) == 0 || words[0] != "git" {
			continue
		}
		if sub, args, dir := gitSubcommand(words[1:], sc.dir); sub == "worktree" {
			if s := toldFiles(copyLocalFiles(input, createdDir(sub, args, dir))); s != "" {
				msgs = append(msgs, s)
			}
		}
	}
	return msgs
}
