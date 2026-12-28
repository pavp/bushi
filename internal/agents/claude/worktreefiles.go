package claude

import (
	"fmt"
	"strings"

	"github.com/pavp/bushi/internal/agents"
	"github.com/pavp/bushi/internal/config"
	"github.com/pavp/bushi/internal/worktree"
)

// localFilesRule follows what copyLocalFiles says when the agent is told it.
const localFilesRule = " The project reads them there: never read or copy them yourself, nor ask the user to.\n"

// copyLocalFiles brings the main checkout's ignored local files into the linked worktree that holds dir, and says
// which, by name only, or why it could not. It is "" when there was nothing to copy.
func copyLocalFiles(input agents.Event, dir string) string {
	if dir == "" || optedOut(input.StateDir, config.OptOutWorktreeFiles) {
		return ""
	}
	copied, err := worktree.CopyIgnored(dir)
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
		said += fmt.Sprintf(" It stopped there: %v.", err)
	}
	return said
}
