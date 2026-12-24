package claude

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/pavp/bushi/internal/agents"
	"github.com/pavp/bushi/internal/sessionstate"
	"github.com/pavp/bushi/internal/taskdoc"
)

const (
	// sessionPlans keeps the plans the session wrote or was stopped by, the latest last, so the user's reply reaches
	// them from any directory.
	sessionPlans     = "plans"
	sessionPlansKept = 20
	// launchPathsKept bounds the paths of a writer launch looked up, since each costs a git call.
	launchPathsKept = 40
)

// concernedPlan is a plan the user's reply may be about: its document, the worktree it was met in and, when it
// stopped the session, its fingerprint then.
type concernedPlan struct{ root, doc, stoppedBy string }

func (p concernedPlan) line() string { return strings.Join([]string{p.root, p.doc, p.stoppedBy}, "\t") }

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

// settleOutside records the plan of dir's branch before a gate reads it for a session in no repository, since no
// hook reads every form a shell command can write a document or switch a branch in. A session in a repository has it
// recorded after each Bash call.
func settleOutside(cwd, dir, stateDir, session string) {
	if cwd != "" && !inRepository(cwd) {
		settleBash(dir, stateDir, session)
	}
}

// settleBash is settleShellWrite that keeps a plan the session wrote for the user's reply.
func settleBash(dir, stateDir, session string) {
	if doc := settleShellWrite(dir, session); doc != "" {
		rememberPlan(stateDir, session, dir, doc, "")
	}
}

var launchPath = regexp.MustCompile("[^\\s\"'`()<>\\[\\]=]*/[^\\s\"'`()<>\\[\\]]*")

// launchPlanDirs are the directories whose plan a writer launch answers to: cwd, or every worktree the prompt names
// when cwd is in no repository.
func launchPlanDirs(cwd, prompt string) []string {
	if cwd == "" || inRepository(cwd) {
		return []string{cwd}
	}
	var dirs []string
	for _, p := range launchPath.FindAllString(prompt, -1) {
		p = joinDir(cwd, expandHome(strings.TrimRight(p, ".,;:")))
		if len(dirs) == launchPathsKept || slices.Contains(dirs, p) {
			continue
		}
		if _, err := os.Stat(p); err == nil {
			dirs = append(dirs, p)
		}
	}
	return worktrees(dirs)
}

// expandHome is path with a leading ~ or HOME variable resolved, as the shell would.
func expandHome(path string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return path
	}
	for _, prefix := range []string{"~/", "$HOME/", "${HOME}/"} {
		if rest, ok := strings.CutPrefix(path, prefix); ok {
			return filepath.Join(home, rest)
		}
	}
	return path
}

// shellPlanDirs are the directories whose plan a Bash call may have written: cwd, or, when cwd is in no repository,
// those its commands ran in and those of the task documents it wrote.
func shellPlanDirs(command, cwd string) []string {
	if cwd == "" || inRepository(cwd) {
		return []string{cwd}
	}
	var dirs []string
	for _, sc := range shellCommands(command, cwd) {
		if rel, err := filepath.Rel(cwd, sc.dir); err == nil {
			dirs = append(dirs, joinDir(cwd, expandHome(rel)))
		}
		for _, target := range append(slices.Clone(sc.writes), writtenFiles(sc.words)...) {
			if strings.Contains(target, taskdoc.Dir+"/") {
				dirs = append(dirs, nearestDir(resolveMissing(joinDir(sc.dir, expandHome(target)))))
			}
		}
	}
	return worktrees(dirs)
}

// worktrees are the top directories of the repositories dirs, files included, are in, each once.
func worktrees(dirs []string) []string {
	var tops []string
	for _, dir := range dirs {
		if info, err := os.Stat(dir); err == nil && !info.IsDir() {
			dir = filepath.Dir(dir)
		}
		if dir == "" {
			continue
		}
		if top, err := gitOutput(dir, "rev-parse", "--show-toplevel"); err == nil && !slices.Contains(tops, realPath(top)) {
			tops = append(tops, realPath(top))
		}
	}
	return tops
}

func concernedPlans(stateDir, session string) []concernedPlan {
	var ps []concernedPlan
	for _, l := range sessionLines(stateDir, sessionPlans, session) {
		if f := strings.Split(l, "\t"); len(f) == 3 {
			ps = append(ps, concernedPlan{f[0], f[1], f[2]})
		}
	}
	return ps
}

// changePlans rewrites the plans kept for the session under the lock its other lines use.
func changePlans(stateDir, session string, change func([]concernedPlan) []concernedPlan) {
	if stateDir == "" || session == "" {
		return
	}
	defer lockState(filepath.Join(stateDir, "bushi", "session-work"))()
	kept := concernedPlans(stateDir, session)
	next := lastN(change(slices.Clone(kept)), sessionPlansKept)
	if slices.Equal(kept, next) {
		return
	}
	lines := make([]string, len(next))
	for i, p := range next {
		lines[i] = p.line()
	}
	if err := sessionstate.Put(stateDir, sessionPlans, session, strings.Join(lines, "\n"), time.Now()); err != nil {
		logGate("plan", err)
	}
}

// rememberPlan makes doc, met in dir's worktree, the latest plan that concerns the session; stoppedBy is its
// fingerprint when it stopped the session, empty when the session wrote it.
func rememberPlan(stateDir, session, dir, doc, stoppedBy string) {
	tops := worktrees([]string{dir})
	if len(tops) == 0 {
		return
	}
	p := concernedPlan{tops[0], realPath(doc), stoppedBy}
	changePlans(stateDir, session, func(ps []concernedPlan) []concernedPlan {
		return append(slices.DeleteFunc(ps, func(q concernedPlan) bool { return q.doc == p.doc }), p)
	})
}

// waitsFor reports whether p still waits for the user and is the plan session met: one it wrote last, or one that
// reads as when it stopped the session.
func (p concernedPlan) waitsFor(session string) bool {
	file, ok := planGateFile(p.root)
	if !ok {
		return false
	}
	st, err := loadPlanGate(file)
	src, readErr := os.ReadFile(p.doc)
	if err != nil || readErr != nil {
		return false
	}
	prev, known, _ := planState(st, p.doc, src)
	a, keep := settle(prev, known, src)
	if !known || !keep || a.Session != session && (p.stoppedBy == "" || a.Fingerprint != p.stoppedBy) {
		return false
	}
	_, substack := substackWaits(a)
	return planWaiting(a, src) || substack && !finished(src)
}

// answerPlans gives the user's prompt to the latest plan that concerns the session and still waits, wherever its
// repository is, so a reply never releases a second repository's plan; without one elsewhere it goes to the plan of
// the session's own repository. The words that skip or release a plan reach that own repository when there is one.
func answerPlans(input agents.Event) {
	if input.Cwd == "" || !typedByUser(input.Prompt) {
		return
	}
	var waiting []concernedPlan
	for _, p := range concernedPlans(input.StateDir, input.SessionID) {
		if p.waitsFor(input.SessionID) {
			waiting = append(waiting, p)
		}
	}
	words := collapse(input.Prompt)
	control := strings.EqualFold(words, skipWords) || strings.EqualFold(words, releaseWords)
	own, _ := planGateFile(input.Cwd)
	inside := inRepository(input.Cwd)
	var err error
	if last := len(waiting) - 1; last >= 0 && (!inside || !control) {
		p := waiting[last]
		file, _ := planGateFile(p.root)
		switch {
		case control:
			err = answerPlan(p.root, input.SessionID, input.Prompt)
		case inside && file == own:
			// A plan of another worktree or branch of this repository is not the one answerPlan reads.
			if err = answerPlan(input.Cwd, input.SessionID, input.Prompt); err == nil && currentPlan(input.Cwd) != p.doc && p.waitsFor(input.SessionID) {
				err = answerDocument(p, input.Prompt)
			}
		default:
			err = answerDocument(p, input.Prompt)
		}
	} else if inside {
		err = answerPlan(input.Cwd, input.SessionID, input.Prompt)
	}
	if err != nil {
		logGate("user-prompt-submit", err)
	}
	// A plan answered here or elsewhere no longer concerns the session, so a later one in its place is not released.
	changePlans(input.StateDir, input.SessionID, func(ps []concernedPlan) []concernedPlan {
		return slices.DeleteFunc(ps, func(p concernedPlan) bool { return !p.waitsFor(input.SessionID) })
	})
}

// currentPlan is the task document of cwd's branch, empty when it has none.
func currentPlan(cwd string) string {
	file, ok := planGateFile(cwd)
	if !ok {
		return ""
	}
	st, err := loadPlanGate(file)
	if err != nil {
		return ""
	}
	doc, _, _ := resolvePlan(cwd, st)
	if doc == "" {
		return ""
	}
	return realPath(doc)
}

// answerDocument gives the user's prompt to p's plan alone.
func answerDocument(p concernedPlan, prompt string) error {
	file, ok := planGateFile(p.root)
	if !ok {
		return nil
	}
	defer lockState(file)()
	st := loadForWrite(file, "user-prompt-submit")
	src, err := os.ReadFile(p.doc)
	if err != nil {
		return err
	}
	if a, known, _ := planState(st, p.doc, src); known {
		keepReply(st, p.doc, a, src, prompt)
		return savePlanGate(file, "user-prompt-submit", st)
	}
	return nil
}
