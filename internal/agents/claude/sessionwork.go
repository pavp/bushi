package claude

import (
	"crypto/sha256"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pavp/bushi/internal/agents"
	"github.com/pavp/bushi/internal/risk"
	"github.com/pavp/bushi/internal/sessionstate"
)

// The kinds of lines a session keeps about its own work: the author and time of its commits, which an amend and a
// rebase keep, the files it edited, the worktrees it did either in, what Stop already reminded it of and where each
// running git command started.
const (
	sessionCommits = "commits"
	sessionEdits   = "edits"
	sessionTrees   = "worktrees"
	// sessionQueue is the worktrees reached since a Stop last checked them, and sessionHeld those checked while a
	// verifier ran on them, whose reminder waits for it.
	sessionQueue = "unchecked"
	sessionHeld  = "held"
	// sessionPrints is the fingerprint of the work Stop last checked in each repository, for a session in none.
	sessionPrints = "fingerprints"
	// sessionRaised is each item the paths of the session's work raised, with its repository, for a session in none.
	sessionRaised   = "raised"
	sessionReminded = "reminded"
	sessionStarted  = "started"
	// sessionLinesKept bounds each kind.
	sessionLinesKept = 1000
	// commitOwner keeps, by sha, the session whose command first saw a commit land, so another session whose longer
	// command was running in the same worktree does not take it for its own.
	commitOwner = "commit-owner"
	// sessionRunning is the Bash calls that have not ended, and sessionWindows when each ended one started and ended.
	sessionRunning = "running"
	sessionWindows = "windows"
	// editOwner keeps, by editKey, the session whose edit tool last changed a file, and when.
	editOwner = "edit-owner"
)

func sessionLines(dir, kind, session string) []string {
	if dir == "" || session == "" {
		return nil
	}
	value, _, _ := sessionstate.Get(dir, kind, session)
	return strings.Split(value, "\n")
}

// addSessionLines keeps lines for session and reports whether any is new. A line it cannot keep is lost, which only
// makes Stop say less.
func addSessionLines(dir, kind, session string, lines ...string) bool {
	if dir == "" || session == "" {
		return false
	}
	defer lockState(filepath.Join(dir, "bushi", "session-work"))()
	kept := sessionLines(dir, kind, session)
	fresh := slices.DeleteFunc(slices.Clone(lines), func(l string) bool { return l == "" || slices.Contains(kept, l) })
	if len(fresh) == 0 {
		return false
	}
	all := slices.DeleteFunc(append(kept, fresh...), func(l string) bool { return l == "" })
	return sessionstate.Put(dir, kind, session, strings.Join(lastN(all, sessionLinesKept), "\n"), time.Now()) == nil
}

// takeSessionLines removes the lines of the calls, whose ids start them, and returns them.
func takeSessionLines(dir, kind, session string, calls []string) []string {
	if dir == "" || session == "" || len(calls) == 0 {
		return nil
	}
	defer lockState(filepath.Join(dir, "bushi", "session-work"))()
	var taken, left []string
	for _, line := range sessionLines(dir, kind, session) {
		if call, _, _ := strings.Cut(line, "\t"); line != "" && slices.Contains(calls, call) {
			taken = append(taken, line)
		} else {
			left = append(left, line)
		}
	}
	if len(taken) > 0 {
		_ = sessionstate.Put(dir, kind, session, strings.Join(left, "\n"), time.Now())
	}
	return taken
}

func addSessionEdit(dir, session, path string) {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		addSessionLines(dir, sessionEdits, session, real)
		now := time.Now()
		_ = sessionstate.Put(dir, editOwner, editKey(real), fmt.Sprintf("%s\t%d", session, now.UnixNano()), now)
		reachTrees(dir, session, repositoryAbove(filepath.Dir(real)))
	}
}

// reachTrees makes trees the worktrees the session worked in last.
func reachTrees(dir, session string, trees ...string) {
	trees = slices.DeleteFunc(trees, func(t string) bool { return t == "" })
	if dir == "" || session == "" || len(trees) == 0 {
		return
	}
	addSessionLines(dir, sessionQueue, session, trees...)
	defer lockState(filepath.Join(dir, "bushi", "session-work"))()
	kept := sessionLines(dir, sessionTrees, session)
	if kept[len(kept)-1] == trees[len(trees)-1] && len(trees) == 1 {
		return
	}
	kept = slices.DeleteFunc(kept, func(t string) bool { return t == "" || slices.Contains(trees, t) })
	// A line lost here only makes Stop say less.
	_ = sessionstate.Put(dir, sessionTrees, session, strings.Join(lastN(append(kept, trees...), sessionLinesKept), "\n"), time.Now())
}

// leaveQueue takes trees, just checked, out of the queue, and keeps those in held to be checked again.
func leaveQueue(dir, session string, trees, held []string) {
	if dir == "" || session == "" {
		return
	}
	defer lockState(filepath.Join(dir, "bushi", "session-work"))()
	left := func(kind string) []string {
		return slices.DeleteFunc(sessionLines(dir, kind, session), func(t string) bool { return t == "" || slices.Contains(trees, t) })
	}
	_ = sessionstate.Put(dir, sessionQueue, session, strings.Join(left(sessionQueue), "\n"), time.Now())
	_ = sessionstate.Put(dir, sessionHeld, session, strings.Join(append(left(sessionHeld), held...), "\n"), time.Now())
}

// unquoted is path as the file system has it: git quotes a name with characters outside ASCII.
func unquoted(path string) string {
	if name, err := strconv.Unquote(path); err == nil {
		return name
	}
	return path
}

// mayCommit are the git subcommands that make a commit of the session's own. Any other leaves no window open, or
// it would take a commit another session or the user lands meanwhile.
var mayCommit = []string{"commit", "merge", "revert", "cherry-pick"}

// gitDirs maps the git directory of each worktree the git commands of command run in to that worktree; it is empty
// when none of them may commit.
func gitDirs(command, cwd string) map[string]string {
	commits := false
	dirs := map[string]string{}
	add := func(dir string) {
		if gitDir, err := gitOutput(dir, "rev-parse", "--absolute-git-dir"); err == nil {
			dirs[gitDir] = dir
		}
	}
	add(cwd)
	for _, sc := range shellCommands(command, cwd) {
		if w := withoutKeywords(sc.words); len(w) > 1 && filepath.Base(w[0]) == "git" {
			sub, _, d := gitSubcommand(w[1:], sc.dir)
			commits = commits || slices.Contains(mayCommit, sub)
			add(d)
		}
	}
	if !commits {
		return nil
	}
	return dirs
}

// startSessionCommand marks where the reflog of each worktree a Bash call may commit in ends before it runs.
func startSessionCommand(input agents.Event) {
	if input.ToolUseID == "" || !strings.Contains(input.Tool.Command, "git") {
		return
	}
	var lines []string
	for gitDir := range gitDirs(input.Tool.Command, input.Cwd) {
		entries := headReflog(gitDir)
		lines = append(lines, strings.Join([]string{input.ToolUseID, gitDir, strconv.Itoa(len(entries)), anchorAt(entries, len(entries))}, "\t"))
	}
	addSessionLines(input.StateDir, sessionStarted, input.SessionID, lines...)
}

// addSessionCommits keeps the commits the Bash call made, those the reflogs hold since it started. A clean merge, a
// rebase or a cherry-pick brings work made elsewhere, so it is not the session's.
func addSessionCommits(input agents.Event) {
	var dirs map[string]string
	for _, line := range sessionLines(input.StateDir, sessionStarted, input.SessionID) {
		f := strings.SplitN(line, "\t", 4)
		if len(f) != 4 || f[0] != input.ToolUseID {
			continue
		}
		since, _ := strconv.Atoi(f[2])
		entries := headReflog(f[1])
		if since > len(entries) || !anchored(entries, since, f[3]) {
			continue
		}
		args := []string{"--git-dir=" + f[1], "log", "--no-walk=unsorted", "--format=%ae %at"}
		for _, e := range entries[since:] {
			if !strings.HasPrefix(e.subject, "commit") && !strings.HasPrefix(e.subject, "revert") {
				continue
			}
			if addSessionLines(input.StateDir, commitOwner, e.sha, input.SessionID) && len(sessionLines(input.StateDir, commitOwner, e.sha)) == 1 {
				args = append(args, e.sha)
			}
		}
		if len(args) == 4 {
			continue
		}
		if out, err := gitOutput(input.Cwd, args...); err == nil {
			addSessionLines(input.StateDir, sessionCommits, input.SessionID, strings.Split(out, "\n")...)
			if dirs == nil {
				dirs = gitDirs(input.Tool.Command, input.Cwd)
			}
			reachTrees(input.StateDir, input.SessionID, worktrees([]string{dirs[f[1]]})...)
		}
	}
}

func commitKey(email string, at int64) string { return fmt.Sprintf("%s %d", email, at) }

// declareReply stores the items of the reply's Risk line for the session's commits in roots that hold no declaration.
// What the paths raise is known for each commit, and which commit any other item is about is not, so the newest one of
// them all carries those: a verifier's range up to it holds the rest. An item the paths of
// the session's work in another repository raised, in this turn or before, is about that one. An unreadable store is its
// readers' to report.
func declareReply(roots []string, input agents.Event) {
	items, found := risk.Declared(input.LastMessage)
	if !found || len(sessionLines(input.StateDir, sessionCommits, input.SessionID)) == 0 {
		return
	}
	var files []string
	found = false
	undeclared, changed, declared := make([][]risk.Declaration, len(roots)), make([][]string, len(roots)), make([][]string, len(roots))
	eachRoot(roots, func(i int, root string) { undeclared[i], changed[i], declared[i] = undeclaredCommits(root, input) })
	folder := !inRepository(input.Cwd)
	newest := 0
	for i, root := range roots {
		ds := undeclared[i]
		files = append(files, changed[i]...)
		if folder {
			for _, f := range risk.Classify(append(declared[i], changed[i]...)) {
				addSessionLines(input.StateDir, sessionRaised, input.SessionID, fmt.Sprint(f.Item, " ", root))
			}
		}
		if len(ds) > 0 && (!found || ds[0].Time > undeclared[newest][0].Time) {
			newest, found = i, true
		}
	}
	if !found {
		return
	}
	raised := sessionLines(input.StateDir, sessionRaised, input.SessionID)
	for _, item := range items {
		if folder && slices.ContainsFunc(raised, func(l string) bool {
			return strings.HasPrefix(l, fmt.Sprint(item, " ")) && l != fmt.Sprint(item, " ", roots[newest])
		}) {
			continue
		}
		if !slices.ContainsFunc(risk.Classify(files), func(f risk.Finding) bool { return f.Item == item }) {
			undeclared[newest][0].Items = append(undeclared[newest][0].Items, item)
		}
	}
	if folder && len(undeclared[newest][0].Items) > 0 {
		// Its verifier may be due only now, however long ago the session worked there.
		addSessionLines(input.StateDir, sessionQueue, input.SessionID, roots[newest])
	}
	for i, root := range roots {
		if common, err := commonDir(root); err == nil && len(undeclared[i]) > 0 {
			_ = risk.RecordAll(risk.StorePath(common), undeclared[i])
		}
	}
}

// eachRoot runs read for each root, several at once.
func eachRoot(roots []string, read func(i int, root string)) {
	var wg sync.WaitGroup
	slots := make(chan struct{}, 8)
	for i, root := range roots {
		wg.Add(1)
		slots <- struct{}{}
		go func() {
			defer func() { <-slots; wg.Done() }()
			read(i, root)
		}()
	}
	wg.Wait()
}

// undeclaredCommits are the session's commits in root that hold no declaration, the newest first and without items,
// the files they and the session's uncommitted edits there change, and those its declared commits there do.
func undeclaredCommits(root string, input agents.Event) (ds []risk.Declaration, files, declared []string) {
	own := sessionLines(input.StateDir, sessionCommits, input.SessionID)
	args := slices.DeleteFunc(ownCommits(root, taskBase(root), "HEAD"), func(arg string) bool { return arg == "--no-merges" })
	out, err := gitOutput(root, append([]string{"log", "--name-only", "--format=%x00%H %at %ae", "--cc"}, args...)...)
	if err != nil {
		return nil, nil, nil
	}
	// An edit already committed is about that commit, which may be verified or on the default branch by now.
	changed := ownChange(input)
	uncommitted, _ := risk.ChangedPaths(root, "HEAD")
	for _, p := range uncommitted {
		if changed(filepath.Join(root, unquoted(p))) {
			files = append(files, p)
		}
	}
	stored := loadStored(root)
	for _, commit := range strings.Split(out, "\x00")[1:] {
		head, names, _ := strings.Cut(commit, "\n")
		f := strings.SplitN(head, " ", 3)
		at, _ := strconv.ParseInt(f[1], 10, 64)
		if !slices.Contains(own, commitKey(f[2], at)) {
			continue
		}
		if _, ok := stored.of(f[0], f[2], at); ok {
			declared = append(declared, strings.Fields(names)...)
			continue
		}
		files = append(files, strings.Fields(names)...)
		ds = append(ds, risk.Declaration{SHA: f[0], Email: f[2], Time: at, Items: []int{}})
	}
	return ds, files, declared
}

// clockSlack covers a file system whose clock runs a few milliseconds behind time.Now.
const clockSlack = 10 * time.Millisecond

// startCommandWindow marks when a Bash call starts, so the files that change while it runs can be told from the rest.
func startCommandWindow(input agents.Event) {
	if input.ToolUseID == "" {
		return
	}
	addSessionLines(input.StateDir, sessionRunning, input.SessionID, fmt.Sprintf("%s\t%d", input.ToolUseID, time.Now().UnixNano()))
}

// endCommandWindows ends the windows of the Bash calls whose ids calls holds.
func endCommandWindows(input agents.Event, calls []string) {
	dir, session := input.StateDir, input.SessionID
	if dir == "" || session == "" || len(calls) == 0 {
		return
	}
	now := time.Now()
	var windows, running []string
	func() {
		defer lockState(filepath.Join(dir, "bushi", "session-work"))()
		for _, line := range sessionLines(dir, sessionRunning, session) {
			call, start, _ := strings.Cut(line, "\t")
			switch {
			case start == "":
			case slices.Contains(calls, call):
				windows = append(windows, fmt.Sprintf("%s\t%d", start, now.UnixNano()))
			default:
				running = append(running, line)
			}
		}
		if len(windows) > 0 {
			_ = sessionstate.Put(dir, sessionRunning, session, strings.Join(running, "\n"), now)
		}
	}()
	addSessionLines(dir, sessionWindows, session, windows...)
}

func editKey(path string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(path))) }

// ownChange returns whether the session made the last change of an uncommitted file: with an edit tool, or while one
// of its Bash calls ran and no other session's edit tool did. A deleted file holds no time, so only an edited one counts.
func ownChange(input agents.Event) func(path string) bool {
	edits := sessionLines(input.StateDir, sessionEdits, input.SessionID)
	windows := sessionLines(input.StateDir, sessionWindows, input.SessionID)
	return func(path string) bool {
		if slices.Contains(edits, path) {
			return true
		}
		info, err := os.Lstat(path)
		if err != nil {
			return false
		}
		at := changedAt(info).UnixNano()
		if !slices.ContainsFunc(windows, func(w string) bool {
			from, to, _ := strings.Cut(w, "\t")
			start, err1 := strconv.ParseInt(from, 10, 64)
			end, err2 := strconv.ParseInt(to, 10, 64)
			return err1 == nil && err2 == nil && start-int64(clockSlack) <= at && at <= end
		}) {
			return false
		}
		owner, _, _ := sessionstate.Get(input.StateDir, editOwner, editKey(path))
		who, when, _ := strings.Cut(owner, "\t")
		edited, _ := strconv.ParseInt(when, 10, 64)
		return who == "" || who == input.SessionID || edited < at
	}
}
