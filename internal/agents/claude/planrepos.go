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
	// namedPathsKept bounds the paths looked up in a prompt or a command.
	namedPathsKept = 400
	// freshPlan is how recent a task document found near a Bash call must be to count as written by it; no call in the
	// foreground runs longer.
	freshPlan = 10 * time.Minute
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

var (
	quotedText = regexp.MustCompile("\"[^\"\\n]+\"|'[^'\\n]+'|`[^`\\n]+`")
	pathBreaks = regexp.MustCompile("[\\s\"'`()<>\\[\\]{}=:;,|&*]+")
)

// namedRoots are the top directories of the repositories holding the paths text names, relative ones from cwd; a word
// without a slash counts as one only when words is set.
func namedRoots(text, cwd string, words bool) []string {
	// A home variable loses its braces, which end a path elsewhere.
	text = strings.ReplaceAll(text, "${HOME}/", "$HOME/")
	var names []string
	for _, q := range quotedText.FindAllString(text, -1) {
		names = append(names, q[1:len(q)-1])
	}
	names = append(names, pathBreaks.Split(text, -1)...)
	seen := map[string]bool{}
	var roots []string
	for _, name := range names {
		name = strings.TrimRight(name, ".!?")
		if name == "" || seen[name] || !words && !strings.Contains(name, "/") {
			continue
		}
		if seen[name] = true; len(seen) > namedPathsKept {
			break
		}
		// The child of the path makes the path itself the nearest directory when it is one.
		root := repositoryAbove(nearestDir(filepath.Join(joinDir(cwd, expandHome(name)), "x")))
		if root != "" && !slices.Contains(roots, root) {
			roots = append(roots, root)
		}
	}
	return roots
}

// repositoryAbove is the closest directory from dir up that holds a .git, found without running git; empty when none.
func repositoryAbove(dir string) string {
	for {
		if _, err := os.Stat(filepath.Join(dir, ".git")); err == nil {
			return dir
		}
		up := filepath.Dir(dir)
		if up == dir {
			return ""
		}
		dir = up
	}
}

// launchPlanDirs are the directories whose plan a writer launch answers to: cwd, or every worktree the prompt names
// when cwd is in no repository.
func launchPlanDirs(cwd, prompt string) []string {
	if cwd == "" || inRepository(cwd) {
		return []string{cwd}
	}
	return worktrees(namedRoots(prompt, cwd, false))
}

// freshPlanRoots are the repositories command names or that lie up to two levels below cwd, a session's directory in
// none, with a task document written just now, the latest last: a script or a variable hides where a command wrote.
func freshPlanRoots(command, cwd string) []string {
	roots := namedRoots(command, cwd, true)
	// The home directory's folders are left alone, since macOS asks the user before a program reads some of them.
	if home, err := os.UserHomeDir(); err != nil || realPath(home) != realPath(cwd) {
		for _, below := range []string{"*", filepath.Join("*", "*")} {
			dirs, _ := filepath.Glob(filepath.Join(cwd, below, taskdoc.Dir))
			for _, dir := range dirs {
				if root := repositoryAbove(dir); root != "" && !slices.Contains(roots, root) {
					roots = append(roots, root)
				}
			}
		}
	}
	written := map[string]time.Time{}
	for _, root := range roots {
		docs, _ := filepath.Glob(filepath.Join(root, taskdoc.Dir, "*.md"))
		for _, doc := range docs {
			if info, err := os.Stat(doc); err == nil && time.Since(info.ModTime()) < freshPlan && info.ModTime().After(written[root]) {
				written[root] = info.ModTime()
			}
		}
	}
	roots = slices.DeleteFunc(roots, func(r string) bool { return written[r].IsZero() })
	slices.SortStableFunc(roots, func(a, b string) int { return written[a].Compare(written[b]) })
	return roots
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
// those its commands ran in, those of the task documents it wrote and those with a plan written just now.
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
	return worktrees(append(dirs, freshPlanRoots(command, cwd)...))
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
