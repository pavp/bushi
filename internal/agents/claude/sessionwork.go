package claude

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/pavp/bushi/internal/risk"
	"github.com/pavp/bushi/internal/sessionstate"
)

// The kinds of lines a session keeps about its own work: the author and time of its commits, which an amend and a
// rebase keep, the files it edited, and what Stop already reminded it of.
const (
	sessionCommits  = "commits"
	sessionEdits    = "edits"
	sessionReminded = "reminded"
	// sessionLinesKept bounds each kind.
	sessionLinesKept = 1000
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
	kept := sessionLines(dir, kind, session)
	fresh := slices.DeleteFunc(slices.Clone(lines), func(l string) bool { return l == "" || slices.Contains(kept, l) })
	if len(fresh) == 0 {
		return false
	}
	all := slices.DeleteFunc(append(kept, fresh...), func(l string) bool { return l == "" })
	return sessionstate.Put(dir, kind, session, strings.Join(lastN(all, sessionLinesKept), "\n"), time.Now()) == nil
}

func addSessionEdit(dir, session, path string) {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		addSessionLines(dir, sessionEdits, session, real)
	}
}

// addSessionCommits keeps the commits the Bash call id of session made in the worktree of gitDir: those its reflog
// holds since the call's pending entry opened (see recordPending). A clean merge, a rebase or a cherry-pick brings
// work made elsewhere, so it is not the session's.
func addSessionCommits(dir, session, id, repo, gitDir string) {
	ps, _ := risk.LoadPending(risk.PendingPath(gitDir))
	i := slices.IndexFunc(ps, func(p risk.Pending) bool { return id != "" && p.ID == id })
	entries := headReflog(gitDir)
	if i < 0 || !anchored(entries, ps[i].Since, ps[i].SinceAnchor) {
		return
	}
	args := []string{"log", "--no-walk=unsorted", "--format=%ae %at"}
	for _, e := range entries[ps[i].Since:] {
		if strings.HasPrefix(e.subject, "commit") {
			args = append(args, e.sha)
		}
	}
	if len(args) == 3 {
		return
	}
	if out, err := gitOutput(repo, args...); err == nil {
		addSessionLines(dir, sessionCommits, session, strings.Split(out, "\n")...)
	}
}

func commitKey(email string, at int64) string { return fmt.Sprintf("%s %d", email, at) }

// declareReply stores the items of the reply's Risk line for the session's commits among args (git log arguments)
// that hold no declaration.
func declareReply(root string, args, own []string, items []int) error {
	common, err := commonDir(root)
	if err != nil {
		return err
	}
	out, err := gitOutput(root, append([]string{"log", "--format=%H"}, args...)...)
	if err != nil {
		return err
	}
	stored := loadStored(root)
	for _, sha := range strings.Fields(out) {
		d, err := landedDeclaration(root, sha)
		if err != nil {
			return err
		}
		if _, declared := stored.of(d.SHA, d.Email, d.Time); declared || !slices.Contains(own, commitKey(d.Email, d.Time)) {
			continue
		}
		d.Items = append([]int{}, items...)
		if err := risk.Record(risk.StorePath(common), d); err != nil {
			return err
		}
	}
	return nil
}
