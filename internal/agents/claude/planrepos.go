package claude

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/pavp/bushi/internal/agents"
	"github.com/pavp/bushi/internal/sessionstate"
)

const (
	// sessionPlans keeps the worktrees whose plan the session wrote or was stopped by, the latest last, so the
	// user's reply reaches them from any directory.
	sessionPlans     = "plans"
	sessionPlansKept = 20
)

// inRepository reports whether cwd, a session's directory, is in a repository.
func inRepository(cwd string) bool {
	if cwd == "" {
		return false
	}
	_, err := commonDir(cwd)
	return err == nil
}

// planDir is the directory whose plan an edit of path answers to: cwd, or the one holding path when cwd is in no
// repository.
func planDir(cwd, path string) string {
	if cwd == "" || inRepository(cwd) {
		return cwd
	}
	return nearestDir(resolveMissing(joinDir(cwd, path)))
}

// nearestDir is the closest directory above path that exists.
func nearestDir(path string) string {
	dir := filepath.Dir(path)
	for dir != filepath.Dir(dir) {
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			break
		}
		dir = filepath.Dir(dir)
	}
	return dir
}

// launchPlanDirs are the directories whose plan a writer launch answers to: cwd, or the repositories the prompt
// names when cwd is in none.
func launchPlanDirs(cwd, prompt string) []string {
	if cwd == "" || inRepository(cwd) {
		return []string{cwd}
	}
	return promptRepos(cwd, prompt)
}

// shellPlanDirs are the directories whose plan a Bash call may have written: cwd, or those its commands ran in and
// wrote to when cwd is in no repository.
func shellPlanDirs(command, cwd string) []string {
	if cwd == "" || inRepository(cwd) {
		return []string{cwd}
	}
	var dirs []string
	for _, sc := range shellCommands(command, cwd) {
		dirs = append(dirs, sc.dir)
		for _, target := range append(slices.Clone(sc.writes), writtenFiles(sc.words)...) {
			dirs = append(dirs, nearestDir(resolveMissing(joinDir(sc.dir, target))))
		}
	}
	return worktrees(dirs)
}

// worktrees are the top directories of the repositories dirs are in, each once.
func worktrees(dirs []string) []string {
	var tops []string
	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		if top, err := gitOutput(dir, "rev-parse", "--show-toplevel"); err == nil && !slices.Contains(tops, realPath(top)) {
			tops = append(tops, realPath(top))
		}
	}
	return tops
}

// rememberPlan makes dir's worktree the latest whose plan concerns the session.
func rememberPlan(stateDir, session, dir string) {
	tops := worktrees([]string{dir})
	if stateDir == "" || session == "" || len(tops) == 0 {
		return
	}
	defer lockState(filepath.Join(stateDir, "bushi", "session-work"))()
	kept := sessionLines(stateDir, sessionPlans, session)
	if len(kept) > 0 && kept[len(kept)-1] == tops[0] {
		return
	}
	kept = append(slices.DeleteFunc(kept, func(l string) bool { return l == "" || l == tops[0] }), tops[0])
	if err := sessionstate.Put(stateDir, sessionPlans, session, strings.Join(lastN(kept, sessionPlansKept), "\n"), time.Now()); err != nil {
		logGate("plan", err)
	}
}

// answerPlans gives the user's prompt to the plan of the session's directory and to those that concern the session
// elsewhere. The words that skip or release a plan name none, so they reach only the session's own repository, or
// the latest of the others when it is in none.
func answerPlans(input agents.Event) {
	if input.Cwd == "" {
		return
	}
	kept := worktrees(sessionLines(input.StateDir, sessionPlans, input.SessionID))
	dirs := kept
	words := collapse(input.Prompt)
	control := strings.EqualFold(words, skipWords) || strings.EqualFold(words, releaseWords)
	switch {
	case inRepository(input.Cwd) && control:
		dirs = []string{input.Cwd}
	case inRepository(input.Cwd):
		own := worktrees([]string{input.Cwd})
		dirs = append([]string{input.Cwd}, slices.DeleteFunc(kept, func(d string) bool { return slices.Contains(own, d) })...)
	case control:
		dirs = lastN(kept, 1)
	}
	for _, dir := range dirs {
		if err := answerPlan(dir, input.SessionID, input.Prompt); err != nil {
			logGate("user-prompt-submit", err)
		}
	}
}
