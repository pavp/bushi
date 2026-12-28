package claude

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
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

// filesOff reports whether the user turned the copy off, or may have: a config that cannot be read may hold the opt-out.
func filesOff(input agents.Event) bool {
	if input.StateDir == "" {
		return false
	}
	cfg, err := loadConfig(input.StateDir)
	return err != nil || cfg.OptedOut(config.OptOutWorktreeFiles)
}

// copyLocalFiles brings the main checkout's ignored local files into the linked worktree that holds dir, and says
// which, by name only, or why it could not. It is "" when there was nothing to copy.
func copyLocalFiles(input agents.Event, dir string) string {
	if dir == "" || filesOff(input) {
		return ""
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

// treesBefore keeps, for each running command that may add a worktree, the linked worktrees each repository it names
// had, or no repository when Bushi cannot tell which one it adds to.
const treesBefore = "worktrees-before"

// noteWorktrees records them before the command runs: afterwards neither its text, which may hold variables or a loop,
// nor the directory Claude Code reports, where the command ended, says which worktree is new.
func noteWorktrees(input agents.Event) {
	if input.ToolUseID == "" || !strings.Contains(input.Tool.Command, "worktree") {
		return
	}
	dirs := []string{input.Cwd}
	unknown := false
	for _, sc := range shellCommands(input.Tool.Command, input.Cwd) {
		words := withoutKeywords(sc.words)
		if len(words) == 0 || filepath.Base(words[0]) != "git" {
			continue
		}
		if sub, args, dir := gitSubcommand(words[1:], sc.dir); sub == "worktree" && len(args) > 0 && args[0] == "add" {
			dirs = append(dirs, dir)
			_, err := commonDir(dir)
			unknown = unknown || err != nil
		}
	}
	var lines []string
	for _, dir := range dirs {
		if common, err := commonDir(dir); err == nil {
			had := slices.Sorted(maps.Keys(linkedWorktrees(common)))
			lines = append(lines, strings.Join([]string{input.ToolUseID, common, strings.Join(had, "/")}, "\t"))
		}
	}
	if unknown {
		lines = append(lines, input.ToolUseID+"\t\t")
	}
	slices.Sort(lines)
	addSessionLines(input.StateDir, treesBefore, input.SessionID, slices.Compact(lines)...)
}

// linkedWorktrees maps the linked worktrees of a repository to their directories. The key holds when git wrote a file
// it never rewrites, since a worktree removed and added again keeps its name.
func linkedWorktrees(common string) map[string]string {
	trees := map[string]string{}
	entries, _ := os.ReadDir(filepath.Join(common, "worktrees"))
	for _, e := range entries {
		admin := filepath.Join(common, "worktrees", e.Name())
		made, err := os.Stat(filepath.Join(admin, "commondir"))
		link, linkErr := os.ReadFile(filepath.Join(admin, "gitdir"))
		if err != nil || linkErr != nil {
			continue
		}
		trees[fmt.Sprintf("%s@%d", e.Name(), made.ModTime().UnixNano())] = filepath.Dir(joinDir(admin, strings.TrimSpace(string(link))))
	}
	return trees
}

// copyIntoAdded brings the files into each worktree the commands that ended, whose ids calls holds, added.
func copyIntoAdded(input agents.Event, calls []string) []string {
	var msgs []string
	unknown := false
	for _, line := range takeSessionLines(input.StateDir, treesBefore, input.SessionID, calls) {
		f := strings.SplitN(line, "\t", 3)
		if len(f) != 3 {
			continue
		}
		if f[1] == "" {
			unknown = true
			continue
		}
		now, had := linkedWorktrees(f[1]), strings.Split(f[2], "/")
		for _, key := range slices.Sorted(maps.Keys(now)) {
			if slices.Contains(had, key) {
				continue
			}
			if s := toldFiles(copyLocalFiles(input, now[key])); s != "" {
				msgs = append(msgs, s)
			}
		}
	}
	if unknown && len(msgs) == 0 && !filesOff(input) {
		msgs = append(msgs, "Bushi could not tell which repository the command adds a worktree to, so it copied no local files there. They arrive when a session starts in that worktree. Never copy them yourself; if the project needs them now, tell the user.\n")
	}
	return msgs
}
