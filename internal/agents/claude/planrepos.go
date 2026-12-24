package claude

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/pavp/bushi/internal/agents"
	"github.com/pavp/bushi/internal/sessionstate"
)

const (
	// sessionPlans keeps the plans the session wrote or was stopped by, the latest last, so the user's reply reaches
	// them from any directory.
	sessionPlans     = "plans"
	sessionPlansKept = 20
	// namedPathsKept bounds the paths of a prompt looked up.
	namedPathsKept = 400
	// folderWordsKept bounds the words of a folder name looked back for.
	folderWordsKept = 10
	// longestFileName is what file systems allow.
	longestFileName = 255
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
// hook reads every form a shell command can write a document or switch a branch in. The plan gets no session, as
// nothing tells who wrote it. A session in a repository has it recorded after each Bash call.
func settleOutside(cwd, dir string) {
	if cwd != "" && !inRepository(cwd) {
		settleShellWrite(dir, "")
	}
}

var (
	// slashWord is a word with a slash; its group is what stands before the first.
	slashWord = regexp.MustCompile("([^\\s\"'`()<>\\[\\]{}=:;,|&*“”‘’«»…/]*)/[^\\s\"'`()<>\\[\\]{}=:;,|&*“”‘’«»…]*")
	// escapes are the forms a space, a quote and a line end take in a prompt or a command.
	escapes = strings.NewReplacer("\\ ", " ", "\\\"", "\"", "\\n", "\n", "${HOME}/", "$HOME/")
)

// namedRoots are the top directories of the repositories holding the paths text names, relative ones from cwd; a word
// without a slash is none.
func namedRoots(text, cwd string) []string {
	var roots []string
	seen, folders := map[string]bool{}, map[string]bool{}
	for _, line := range strings.Split(escapes.Replace(text), "\n") {
		for _, at := range slashWord.FindAllStringSubmatchIndex(line, -1) {
			slash := at[3]
			dir, rest := namedStart(cwd, line[:slash], line[at[2]:slash], folders), line[slash+1:]
			if dir == "" || seen[dir+"\x00"+rest] {
				continue
			}
			if seen[dir+"\x00"+rest] = true; len(seen) > namedPathsKept {
				return roots
			}
			root := repositoryAbove(realPath(nearestDir(filepath.Join(descend(dir, rest), "x"))))
			if root != "" && !slices.Contains(roots, root) {
				roots = append(roots, root)
			}
		}
	}
	return roots
}

// namedStart is the directory a path begins in, empty when there is none: before is the line up to the path's first
// slash and word its last word. A folder of cwd may hold spaces or quotes, so it is the longest end of before that
// names one; folders remembers those looked up.
func namedStart(cwd, before, word string, folders map[string]bool) string {
	isFolder := func(dir string) bool {
		is, known := folders[dir]
		if !known {
			info, err := os.Stat(dir)
			is = err == nil && info.IsDir()
			folders[dir] = is
		}
		return is
	}
	if word == "~" || word == "$HOME" {
		return expandHome(word + "/")
	}
	if word != "" {
		runes := []rune(before[strings.LastIndex(before, "/")+1:])
		found, words := "", 0
		for i := len(runes) - 1; i >= 0 && words < folderWordsKept; i-- {
			// Right after a slash is the middle of another path.
			if i == 0 && len(string(runes)) < len(before) {
				break
			}
			if unicode.IsSpace(runes[i]) || i > 0 && (unicode.IsLetter(runes[i-1]) || unicode.IsDigit(runes[i-1])) {
				continue
			}
			words++
			if dir := filepath.Join(cwd, string(runes[i:])); isFolder(dir) {
				found = dir
			}
		}
		if found != "" {
			return found
		}
	}
	// Markers such as an underscore may stand right before an absolute path.
	if strings.Trim(word, "_-#@!") == "" {
		return "/"
	}
	return ""
}

// descend follows rest, a path the text after it runs into, from dir as far as it exists: nothing marks where a path
// with spaces ends in prose, so each name is the longest one there is.
func descend(dir, rest string) string {
	for _, name := range strings.Split(rest, "/") {
		found := longestName(dir, name)
		if found == "" && name != "" {
			break
		}
		dir = filepath.Join(dir, found)
		if found != name {
			break
		}
	}
	return dir
}

// longestName is the longest start of text, cut at the end of a word, that names an entry of dir.
func longestName(dir, text string) string {
	runes := []rune(text)
	word := func(i int) bool { return i < len(runes) && (unicode.IsLetter(runes[i]) || unicode.IsDigit(runes[i])) }
	for end := min(len(runes), longestFileName); end > 0; end-- {
		if word(end) || end < len(runes) && strings.ContainsRune("-_.", runes[end]) && word(end+1) {
			continue
		}
		name := string(runes[:end])
		if _, err := os.Stat(filepath.Join(dir, name)); err == nil {
			return name
		}
	}
	return ""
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
