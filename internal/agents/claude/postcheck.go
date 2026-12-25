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
	// Unread is true when the pre-check could not read the message (-F, an editor) or what the commit would hold
	// (a staging command before it), so both are checked once the commit lands.
	Unread bool `json:"unread,omitempty"`
	// Handled is the last commit the post-check looked at, so each is reported once.
	Handled string `json:"handled"`
	// Secrets are the landed commits found to hold a possible secret; only the state in the git common dir
	// has them, since any worktree may push them.
	Secrets []string `json:"secrets,omitempty"`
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

// secretsFile is the state that keeps the commits with a secret for every worktree of dir's repository.
func secretsFile(dir string) string {
	common, _ := commonDir(dir)
	return filepath.Join(common, "bushi", "commit-check.json")
}

// movesSince returns the moves of HEAD in dir's worktree from since on, oldest first.
func movesSince(dir string, since time.Time) []headMove {
	gitDir, err := gitOutput(dir, "rev-parse", "--absolute-git-dir")
	if err != nil {
		return nil
	}
	entries := headReflog(gitDir)
	i := len(entries)
	for ; i > 0; i-- {
		fields := strings.Fields(strings.Split(entries[i-1].line, "\t")[0])
		if at, _ := strconv.ParseInt(fields[max(len(fields)-2, 0)], 10, 64); at < since.Unix() {
			break
		}
	}
	return entries[i:]
}

// landedSecrets names, once each, the possible secrets of the commits that landed in dir's worktree since the
// last commit the post-check handled, and keeps those commits so that a push carrying one is refused. It reads
// every one of them, since a command may commit more than once or leave the branch afterwards.
func landedSecrets(dir string) string {
	file, _ := postCheckFile(dir)
	shared, st, since := secretsFile(dir), loadPostCheck(file), time.Now().Add(-recentCommit)
	if time.Since(st.At) < preCheckWindow && st.At.Before(since) {
		since = st.At
	}
	stateDir, _ := logDir()
	var reports []string
	for _, e := range slices.Backward(movesSince(dir, since)) {
		if !strings.HasPrefix(e.subject, "commit") {
			continue
		}
		if e.sha == st.Handled {
			break
		}
		kept := loadPostCheck(shared)
		secrets := commitSecrets(dir, e.sha)
		if len(secrets) == 0 || slices.Contains(kept.Secrets, e.sha) {
			continue
		}
		if refused, notices := byLevel(stateDir, problemsOf(ruleCommitSecrets, "")); len(refused)+len(notices) == 0 {
			return ""
		}
		kept.Secrets = append(kept.Secrets, e.sha)
		savePostCheck(shared, kept)
		reports = append(reports, stamp("commit %.12s may hold secrets: %s. Take them out before anything is pushed: run git reset --soft %.12s^ on its branch (git update-ref -d HEAD for a first commit), remove them from the files, then stage and commit again; when the user confirms they are not secrets, the user pushes it from their own terminal.", e.sha, strings.Join(secrets, ", "), e.sha))
	}
	return joinLines(reports...)
}

// commitSecrets finds the possible secrets the commit sha adds; a merge adds only what none of its parents has.
func commitSecrets(root, sha string) []string {
	parents, _ := gitOutput(root, "log", "-1", "--format=%P", sha)
	from := strings.Fields(parents)
	if len(from) == 0 {
		return diffSecrets(root, "--root", sha)
	}
	found := diffSecrets(root, from[0], sha)
	for _, p := range from[1:] {
		if len(found) == 0 {
			break
		}
		other := diffSecrets(root, p, sha)
		found = slices.DeleteFunc(found, func(s string) bool { return !slices.Contains(other, s) })
	}
	return found
}

func diffSecrets(root string, revs ...string) []string {
	diff, _ := gitOutput(root, append([]string{"diff-tree", "-p", "-U0", "--no-textconv", "--no-color", "--no-ext-diff", "--no-commit-id"}, revs...)...)
	files, _ := gitOutput(root, append([]string{"-c", "core.quotePath=false", "diff-tree", "-r", "--no-commit-id", "--name-only", "--diff-filter=AMR"}, revs...)...)
	return secretFindings(strings.Split(files, "\n"), parseAdded(diff))
}

// secretBudget is the time the pushes of one command may take together to read their commits; the hook's other work
// does not count.
var secretBudget = 2500 * time.Millisecond

// carriedSecrets refuses a push that would publish a commit with a possible secret. It reads every commit no remote
// holds, not a record of what landed, since no record sees each way a commit lands. A revision that names no commit
// yet stands for every branch and tag; commits it cannot read in time are left to the user.
func carriedSecrets(root string, revs []string) []problem {
	if len(revs) == 0 {
		return nil
	}
	args := []string{"-c", "log.showRoot=true", "-c", "core.quotePath=false", "log", "-p", "--raw", "-U0", "--no-renames", "--no-textconv", "--no-color", "--no-ext-diff", "--format=%x00%H %P"}
	shas := map[string]string{}
	for _, rev := range revs {
		if sha, err := gitOutput(root, "rev-parse", "--verify", "--quiet", rev+"^{commit}"); err == nil {
			shas[rev] = sha
		}
	}
	all := slices.ContainsFunc(revs, func(rev string) bool { return shas[rev] == "" })
	if all {
		args = append(args, "--branches", "--tags")
	}
	for _, rev := range revs {
		if all {
			// Leaving out what --branches and --tags hold lets the pushes of one command share one reading.
			name, _ := gitOutput(root, "rev-parse", "--symbolic-full-name", rev)
			if strings.HasPrefix(name, "refs/heads/") || strings.HasPrefix(name, "refs/tags/") {
				continue
			}
		}
		if sha := shas[rev]; sha != "" {
			args = append(args, sha)
		}
	}
	key := root + "\x00" + strings.Join(args, "\x00")
	gitMemo.mu.Lock()
	known, ok := gitMemo.read[key]
	gitMemo.mu.Unlock()
	if ok {
		return slices.Clone(known)
	}
	defer gitMemo.spendReading(time.Now())
	done := make(chan []problem, 1)
	go func() {
		out, err := gitOutput(root, append(args, "--not", "--remotes")...)
		var problems []problem
		if err != nil {
			problems = append(problems, problem{ruleCommitSecrets, "the commits of this push could not be read for secrets: leave it to the user"})
		}
		for _, commit := range strings.Split(out, "\x00")[1:] {
			ids, diff, _ := strings.Cut(commit, "\n")
			sha, parents, _ := strings.Cut(ids, " ")
			// The raw lines name every file, also one whose diff git does not show; a deleted one has status D.
			var files []string
			for _, l := range strings.Split(diff, "\n") {
				if meta, name, ok := strings.Cut(l, "\t"); ok && strings.HasPrefix(l, ":") && !strings.HasSuffix(meta, "D") {
					files = append(files, strings.Trim(name, "\""))
				}
			}
			// git log shows no diff for a merge.
			secrets := secretFindings(files, parseAdded(diff))
			if strings.Contains(parents, " ") {
				secrets = commitSecrets(root, sha)
			}
			if len(secrets) > 0 {
				problems = append(problems, problem{ruleCommitSecrets, fmt.Sprintf("the push may carry commit %.12s, which may hold secrets: %s; take them out of that commit first (git reset --soft %.12s^, then commit again without them), push a branch without it as its own command, or, when the user confirms they are not secrets, leave the push to the user", sha, strings.Join(secrets, ", "), sha)})
			}
		}
		done <- problems
	}()
	select {
	case problems := <-done:
		gitMemo.mu.Lock()
		if gitMemo.out != nil {
			gitMemo.read[key] = problems
		}
		gitMemo.mu.Unlock()
		return slices.Clone(problems)
	case <-time.After(gitMemo.readingLeft(secretBudget)):
		return []problem{{ruleCommitSecrets, "the hook ran out of time before it read every commit of the push for secrets: push fewer branches, with one git push per command, or leave the push to the user"}}
	}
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
	// One command may move HEAD more than once, so any move since the pre-check may be the one from its HEAD.
	checked := st.PreChecked != "" && time.Since(st.At) < preCheckWindow && (st.PreChecked == parent || st.PreChecked != unbornHead &&
		slices.ContainsFunc(movesSince(cwd, st.At), func(e headMove) bool { return e.prev == st.PreChecked }))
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
	stateDir, _ := logDir()
	if refused, notices := byLevel(stateDir, problemsOf(ruleCommitRiskTrailer, trailer)); len(refused)+len(notices) == 0 {
		trailer = ""
	}
	short, _ := gitOutput(root, "rev-parse", "--short", "HEAD")
	diff, _ := gitOutput(root, "diff-tree", "-p", "-U0", "--no-color", "--no-ext-diff", "--root", "--no-commit-id", "HEAD")
	added := parseAdded(diff)
	if checked {
		var found []string
		if trailer != "" {
			found = append(found, trailer)
		}
		if markers := conflictMarkers(added); len(markers) > 0 {
			found = append(found, "conflict markers at "+strings.Join(markers, ", "))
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
	if slices.Contains(loadPostCheck(secretsFile(root)).Secrets, head) {
		found = append(found, "the possible secrets named above")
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
