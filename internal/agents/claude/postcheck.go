package claude

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/pavp/bushi/internal/atomicfile"
	"github.com/pavp/bushi/internal/commitmsg"
	"github.com/pavp/bushi/internal/risk"
	"github.com/pavp/bushi/internal/taskdoc"
)

// preCheckWindow bounds how long a pre-check record stands for the commit after it; an ask can wait on
// the user, and a commit reflog entry older than recentCommit predates the command that fired the hook.
const (
	preCheckWindow = 10 * time.Minute
	recentCommit   = 2 * time.Minute
)

// unbornHead stands for HEAD in a pre-check record made before the first commit.
const unbornHead = "unborn"

type postCheckState struct {
	// PreChecked is HEAD when the commit hook last let a commit run.
	PreChecked string    `json:"pre_checked"`
	At         time.Time `json:"at"`
	// Unread is true when the pre-check could not read the message (-F, an editor), so its Risk line and
	// its declaration are checked once the commit lands.
	Unread bool `json:"unread,omitempty"`
	// Handled is the last commit the post-check looked at, so each is reported once.
	Handled string `json:"handled"`
}

func postCheckFile(dir string) (string, bool) {
	gitDir, err := gitOutput(dir, "rev-parse", "--absolute-git-dir")
	return filepath.Join(gitDir, "bushi", "commit-check.json"), err == nil
}

func loadPostCheck(file string) postCheckState {
	var st postCheckState
	if data, err := os.ReadFile(file); err == nil {
		_ = json.Unmarshal(data, &st)
	}
	return st
}

func savePostCheck(file string, st postCheckState) {
	data, err := json.Marshal(st)
	if err != nil || os.MkdirAll(filepath.Dir(file), 0o755) != nil {
		return
	}
	_, _ = atomicfile.Write(file, data, 0o644)
}

func recordPreCheck(dir string, unread bool) {
	file, ok := postCheckFile(dir)
	if !ok {
		return
	}
	head, err := gitOutput(dir, "rev-parse", "--verify", "--quiet", "HEAD")
	if err != nil {
		head = unbornHead
	}
	st := loadPostCheck(file)
	st.PreChecked, st.At, st.Unread = head, time.Now(), unread
	savePostCheck(file, st)
}

// commitLanded reports whether HEAD's last move is a commit recent enough to come from the current command.
func commitLanded(cwd string) bool {
	entry, err := gitOutput(cwd, "reflog", "-1", "--date=unix", "--format=%gd%x00%gs")
	selector, subject, _ := strings.Cut(entry, "\x00")
	when, _ := strconv.ParseInt(strings.TrimSuffix(strings.TrimPrefix(selector, "HEAD@{"), "}"), 10, 64)
	return err == nil && strings.HasPrefix(subject, "commit") && time.Since(time.Unix(when, 0)) <= recentCommit
}

// postCheck reports, once per commit, a commit that landed without the commit hook letting it run (an
// alias, a hook that failed open, an older bushi), with what the checks find on the landed commit;
// landed reports whether this call is the first to see HEAD as a commit that just landed. A commit
// changing only the tests its parent's code-only change covers is reported either way (testSplitWarning).
// It first settles the pending risk declarations of the worktree, and a settle that failed adds its warning.
func postCheck(cwd string) (report string, landed bool) {
	warning := settleWarning(cwd)
	report, landed = checkLanded(cwd)
	return joinLines(warning, report), landed
}

func checkLanded(cwd string) (report string, landed bool) {
	file, ok := postCheckFile(cwd)
	if !ok {
		return "", false
	}
	head, err := gitOutput(cwd, "rev-parse", "HEAD")
	if err != nil {
		return "", false
	}
	st := loadPostCheck(file)
	if st.Handled == head {
		return "", false
	}
	if !commitLanded(cwd) {
		return "", false
	}
	st.Handled = head
	parent, _ := gitOutput(cwd, "rev-parse", "HEAD@{1}")
	// The reflog cannot name what came before a first commit (nothing, or on an orphan branch the commit
	// itself), so a commit without a parent answers for it.
	if st.PreChecked == unbornHead && rootCommit(cwd, commitCall{amend: true}) {
		parent = unbornHead
	}
	checked := st.PreChecked != "" && st.PreChecked == parent && time.Since(st.At) < preCheckWindow
	unread := st.Unread
	st.PreChecked, st.Unread = "", false
	savePostCheck(file, st)
	root, err := gitOutput(cwd, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", true
	}
	split := testSplitWarning(root)
	if checked && !unread {
		return split, true
	}
	message, _ := gitOutput(root, "log", "-1", "--format=%B")
	trailer := landedDeclarationProblem(root, message)
	short, _ := gitOutput(root, "rev-parse", "--short", "HEAD")
	diff, _ := gitOutput(root, "diff-tree", "-p", "-U0", "--no-color", "--no-ext-diff", "--root", "--no-commit-id", "HEAD")
	added := parseAdded(diff)
	if checked {
		var found []string
		if trailer != "" {
			found = append(found, trailer)
		}
		if p := weakenedTestsProblem(root, commitCall{message: message}, added, loadStored(root).head(root)); p != "" {
			found = append(found, p+"; fix it with git commit --amend")
		}
		if p := landedDefaultBranchRisk(root, message); p != "" {
			found = append(found, p)
		}
		if len(found) == 0 {
			return split, true
		}
		return joinLines(stamp("commit %s: %s.", short, strings.Join(found, "; ")), split), true
	}
	var found []string
	if trailer != "" {
		found = append(found, trailer)
	}
	if markers := conflictMarkers(added); len(markers) > 0 {
		found = append(found, "conflict markers at "+strings.Join(markers, ", "))
	}
	if s, _ := gitOutput(root, "log", "-1", "--format=%s"); !commitmsg.Conventional(s) {
		found = append(found, fmt.Sprintf("the subject %q is not a Conventional Commit", s))
	}
	if secrets := secretFindings(root, commitCall{}, added); len(secrets) > 0 {
		found = append(found, "possible secrets: "+strings.Join(secrets, ", "))
	}
	if p := defaultBranchProblem(root); p != "" {
		found = append(found, p)
	}
	if p := landedDefaultBranchRisk(root, message); p != "" {
		found = append(found, p)
	}
	result := "the checks run on it now found nothing"
	if len(found) > 0 {
		result = "the checks run on it now found: " + strings.Join(found, "; ")
	}
	return joinLines(stamp("commit %s landed without the commit checks (no pre-check let it run: an alias, a wrapper, or a commit hook that failed); %s.", short, result), split), true
}

// landedDeclarationProblem reports a Risk line in HEAD's message, with the amend that removes it and declares the
// commit's items by echo, or else a missing or incomplete declaration. A commit without a parent and a merge need
// no declaration, as the commit hook leaves them; a Risk line is reported on them too.
func landedDeclarationProblem(root, message string) string {
	files := committedPaths(root, commitCall{})
	exempt := rootExempt(root, commitCall{amend: true}, files) || mergeCommit(root)
	stored, bound := loadStored(root).headDeclared(root)
	lineItems, lined := risk.Trailer(message)
	declared := mergeItems(lineItems, stored)
	if !lined {
		if exempt {
			return ""
		}
		return trailerProblem(files, declared, bound, true)
	}
	if !exempt {
		declared = mergeItems(declared, risk.Missing(risk.Classify(files), declared))
	}
	return "its message carries a Risk line, which every reader of the history sees: remove it and declare the commit's risk by echo with " + echoOf(declared) + " && git log -1 --format=%B | grep -iv '^[[:space:]]*risk:' | git commit --amend -F -"
}

// mergeCommit reports whether root's HEAD has more than one parent.
func mergeCommit(root string) bool {
	parents, _ := gitOutput(root, "rev-list", "--parents", "-n", "1", "HEAD")
	return len(strings.Fields(parents)) > 2
}

// joinLines joins the non-empty reports, one per line.
func joinLines(reports ...string) string {
	return strings.Join(slices.DeleteFunc(reports, func(s string) bool { return s == "" }), "\n")
}

// landedDefaultBranchRisk states that a commit landed on the default branch holds item 1 or 2 work, by its paths,
// its Risk trailer or its echo declaration, that no verifier bound counts, and how to check it anyway; with
// an unreadable store it says the commit may hold such work, since the store may declare it. A commit without a
// parent and a merge are left out, as the commit hook leaves them.
func landedDefaultBranchRisk(root, message string) string {
	if branch, err := gitOutput(root, "rev-parse", "--abbrev-ref", "HEAD"); err != nil || branch != taskdoc.DefaultBranch(root) {
		return ""
	}
	parents, _ := gitOutput(root, "rev-list", "--parents", "-n", "1", "HEAD")
	if len(strings.Fields(parents)) != 2 {
		return ""
	}
	trailer, _ := risk.Trailer(message)
	store := loadStored(root)
	items := verifierItems(committedPaths(root, commitCall{}), trailer, store.head(root))
	parent, _ := gitOutput(root, "rev-parse", "--short", "HEAD^")
	def := taskdoc.DefaultBranch(root)
	switch {
	case len(items) > 0:
		return fmt.Sprintf("it puts %s work on the default branch %s, where no bushi-verifier check counts it: launch a bushi-verifier on it with %s as baseline", strings.Join(items, " and "), def, parent)
	case store.err != nil:
		return fmt.Sprintf("it may put item 1 or 2 work on the default branch %s, where no bushi-verifier check counts it: the risk declarations in %s could not be read (%v), so one it declares is unknown; launch a bushi-verifier on it with %s as baseline", def, store.path, store.err, parent)
	}
	return ""
}
