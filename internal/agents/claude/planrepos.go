package claude

import (
	"cmp"
	"fmt"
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
	// namedPathsKept bounds the paths of a prompt looked up.
	namedPathsKept = 400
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

// editHome is planDir for an edit of path, naming the top of its repository instead of each directory in it, so the
// files of one call share their git queries. A path under .git keeps its own directory, which has no plan.
func editHome(cwd, path string) string {
	home := planDir(cwd, path)
	if cwd == "" || inRepository(cwd) || slices.Contains(strings.Split(home, string(filepath.Separator)), ".git") {
		return home
	}
	return cmp.Or(repositoryAbove(home), home)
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
// hook reads every form a shell command can write a document or switch a branch in. The plan gets no session, as
// nothing tells who wrote it. A session in a repository has it recorded after each Bash call.
func settleOutside(cwd, dir string) {
	if cwd != "" && !inRepository(cwd) {
		settleShellWrite(dir, "")
	}
}

var (
	quotedText = regexp.MustCompile("\"[^\"\\n]+\"|'[^'\\n]+'|`[^`\\n]+`")
	pathBreaks = regexp.MustCompile("[\\s\"'`()<>\\[\\]{}=:;,|&*]+")
)

// namedRoots are the top directories of the repositories holding the paths text names, relative ones from cwd; a word
// without a slash is none. Prose does not mark where a path with spaces or signs ends, so some are missed; the edits of a
// writer launched past this are still held.
func namedRoots(text, cwd string) []string {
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
		if name == "" || seen[name] || !strings.Contains(name, "/") {
			continue
		}
		if seen[name] = true; len(seen) > namedPathsKept {
			break
		}
		// The child of the path makes the path itself the nearest directory when it is one.
		root := repositoryAbove(realPath(nearestDir(filepath.Join(joinDir(cwd, expandHome(name)), "x"))))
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

// sessionRoots are the worktrees a session's hooks answer for: the one of its directory or, when that is in no
// repository, those the session edited or committed in, the last one it reached first.
func sessionRoots(input agents.Event) []string {
	if input.Cwd == "" {
		return nil
	}
	if root, err := gitOutput(input.Cwd, "rev-parse", "--show-toplevel"); err == nil {
		return []string{root}
	}
	if inRepository(input.Cwd) {
		return nil
	}
	roots := worktrees(slices.DeleteFunc(sessionLines(input.StateDir, sessionTrees, input.SessionID), func(dir string) bool { return dir == "" }))
	slices.Reverse(roots)
	return roots
}

// folderReposRead bounds the repositories folderTasks reads, at some 100 milliseconds of git each.
const folderReposRead = 30

// folderTasks names the task documents of the branches checked out in the repositories directly inside cwd.
func folderTasks(cwd string) string {
	entries, _ := os.ReadDir(cwd)
	var b strings.Builder
	read, unread := 0, 0
	for _, e := range entries {
		dir := filepath.Join(cwd, e.Name())
		git, err := os.Stat(filepath.Join(dir, ".git"))
		if err != nil {
			continue
		}
		// A linked worktree, whose .git is a file, may have its document in the main checkout.
		if _, err := os.Stat(filepath.Join(dir, taskdoc.Dir)); err != nil && git.IsDir() {
			continue
		}
		if read++; read > folderReposRead {
			unread++
			continue
		}
		branch, err := gitOutput(dir, "rev-parse", "--abbrev-ref", "HEAD")
		if err != nil {
			continue
		}
		for _, doc := range branchDocuments(realPath(dir), branch) {
			fmt.Fprintf(&b, "- %s, branch %s: %s\n", e.Name(), branch, doc)
		}
	}
	if unread > 0 {
		fmt.Fprintf(&b, "%d more repositories here were not read.\n", unread)
	}
	if b.Len() == 0 {
		return ""
	}
	return "Task documents of the repositories in this directory; before working in one of them, read its document up to ## Log and reconcile it with the code:\n" + b.String()
}

// launchPlanDirs are the directories whose plan a writer launch answers to: cwd, or every worktree the prompt names
// when cwd is in no repository.
func launchPlanDirs(cwd, prompt string) []string {
	if cwd == "" || inRepository(cwd) {
		return []string{cwd}
	}
	return worktrees(namedRoots(prompt, cwd))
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
	var answered concernedPlan
	if last := len(waiting) - 1; last >= 0 && (!inside || !control) {
		p := waiting[last]
		answered = p
		file, _ := planGateFile(p.root)
		if inside && file == own {
			// A reply in the plan's own repository first goes to what the session's branch and the session have there.
			before := waitingDocuments(own)
			err = answerPlan(input.Cwd, input.SessionID, input.Prompt)
			after := waitingDocuments(own)
			if slices.ContainsFunc(before, func(doc string) bool { return !slices.Contains(after, doc) }) {
				answered = concernedPlan{}
			} else if err == nil && currentPlan(input.Cwd) != p.doc {
				err = answerDocument(p, input.SessionID, input.Prompt)
			}
		} else {
			err = answerDocument(p, input.SessionID, input.Prompt)
		}
	} else if inside {
		err = answerPlan(input.Cwd, input.SessionID, input.Prompt)
	}
	if err != nil {
		logGate("user-prompt-submit", err)
	}
	if control {
		answered = concernedPlan{}
	}
	// The reply was not about the other plans, so each must stop the session again before a later one approves it. The
	// one answered stays while a substack of it waits for its answer.
	changePlans(input.StateDir, input.SessionID, func(ps []concernedPlan) []concernedPlan {
		return slices.DeleteFunc(ps, func(p concernedPlan) bool { return p.doc != answered.doc || !p.waitsFor(input.SessionID) })
	})
}

// waitingDocuments are the documents in the state file whose plan waits for the user.
func waitingDocuments(file string) []string {
	st, err := loadPlanGate(file)
	if err != nil {
		return nil
	}
	var docs []string
	for doc, a := range st {
		src, err := os.ReadFile(doc)
		if err != nil {
			continue
		}
		if a, keep := settle(a, true, src); keep && planWaiting(a, src) {
			docs = append(docs, doc)
		}
	}
	return docs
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

// answerDocument gives the user's prompt to p's plan alone, whatever its worktree has checked out by now.
func answerDocument(p concernedPlan, session, prompt string) error {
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
	words := collapse(prompt)
	switch a, known, _ := planState(st, p.doc, src); {
	case !known:
		return nil
	case strings.EqualFold(words, skipWords):
		skipDocument(st, p.doc)
	case strings.EqualFold(words, releaseWords):
		if doc, _, _ := resolvePlan(p.root, st); doc != "" && realPath(doc) == p.doc {
			releaseBranch(p.root, st)
		}
		if a.Session == session {
			releasePlan(st, p.doc)
		}
	default:
		keepReply(st, p.doc, a, src, prompt)
	}
	return savePlanGate(file, "user-prompt-submit", st)
}
