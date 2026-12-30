package claude

import (
	"context"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/pavp/bushi/internal/agents"
	"github.com/pavp/bushi/internal/commitmsg"
	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/risk"
	"github.com/pavp/bushi/internal/sessionstate"
	"github.com/pavp/bushi/internal/size"
	"github.com/pavp/bushi/internal/taskdoc"
)

// commitCall is one git commit a Bash command runs, with the directory cd and -C left it in.
type commitCall struct {
	dir string
	// all is -a: tracked changes are committed without being staged.
	all bool
	// amend replaces HEAD, so the commit holds HEAD's changes too.
	amend bool
	// author is --author: the commit would be recorded as someone else's work.
	author bool
	// reuse is the commit -C, -c, --reuse-message or --reedit-message names, whose author git copies.
	reuse string
	paths []string
	// subject is the first -m line; known is false when the message comes from a file, an editor or a
	// command substitution the hook cannot evaluate.
	subject string
	known   bool
	// message is every -m paragraph, joined as git joins them; it is read only when known.
	message string
	// stagedIn holds the directories of git commands earlier in the same Bash command that change the
	// index; the hook runs before them, so the index it would read is stale.
	stagedIn []string
	// created holds the directories git init, git clone and git worktree add earlier in the same Bash command create.
	created []string
	// gitDir is GIT_DIR or --git-dir: the commit goes to a repository the hook does not follow.
	gitDir bool
	// emails are the author emails the command sets with -c, GIT_AUTHOR_EMAIL or GIT_CONFIG_KEY_n.
	emails []emailOverride
	// background is true when the command runs detached, ended by a lone &.
	background bool
	// riskTrailer is --trailer with a Risk key, which puts a Risk line in the message.
	riskTrailer bool
}

// emailOverride is one way a command sets the author email of its commit.
type emailOverride struct {
	// source names the option or variable, for the refusal.
	source string
	value  string
}

// readable reports whether the hook knows the value: a variable or command substitution is not evaluated.
func (o emailOverride) readable() bool { return !strings.ContainsAny(o.value, "$`") }

// GuardBash denies git push, gh pr create and gh pr merge while high-risk commits wait for a verifier,
// a push that deletes or force-pushes the default branch, a git clean -x/-X that would
// delete .bushi/, a git reset --hard, checkout, switch or restore that would discard uncommitted changes to
// tracked files outside a scratch repository, and a git commit that follows a staging command in the same Bash command, whose staged
// diff adds conflict markers or secrets or takes the slice over budget, that leaves the changed tests of
// its code unstaged or skips or deletes tests without an item 6 risk declaration, that has no echo risk
// declaration or puts a Risk line in its message, whose -m subject is not a Conventional Commit, that lands
// on the default branch while a task document owns open work, or that the plan gate holds while the branch's plan waits for the user, and any command that writes Bushi's state
// (stateProblems), names a secret file or deletes the whole home or disk (secretShellProblems). The staging and declaration rules are off by default (offByDefault). It runs in every agent, subagents included, since a subagent's commit lands on the same
// branch. It never asks.
func GuardBash(input agents.Event) (agents.Decision, error) {
	defer begin(input)()
	var problems []problem
	var secrets []string
	calls := commitCalls(input.Tool.Command, input.Cwd)
	// GIT_DIR, --git-dir and their work-tree pair send a commit to a repository other than the directory
	// it runs in, which the hook does not follow, so such a command never counts as scratch.
	if !gitDirRedirect.MatchString(input.Tool.Command) {
		calls = slices.DeleteFunc(calls, func(c commitCall) bool { return scratchRepository(input.Cwd, c.dir) })
	}
	var markers []int
	var marked bool
	var markerProblems []problem
	if len(calls) > 0 {
		markers, marked, markerProblems = riskMarkers(input.Tool.Command, input.Cwd)
	}
	for _, c := range calls {
		settleOutside(input.Cwd, c.dir)
		p, s := commitProblems(c, input.StateDir, input.SessionID, markers, marked)
		for _, q := range mainThread(input, p) {
			if q.text != "" && !slices.Contains(problems, q) {
				problems = append(problems, q)
			}
		}
		secrets = append(secrets, s...)
	}
	var landing []int
	if len(calls) > 0 {
		problems = append(problems, markerProblems...)
		if pushesIn(input.Tool.Command, input.Cwd) {
			landing = landingItems(calls, markers)
			if slices.ContainsFunc(calls, commitCall.unread) {
				problems = append(problems, problem{ruleCommitSecrets, "a git push in the same command as a commit this check cannot read before it runs would publish a secret nobody saw: run the staging and the commit first, then the push as its own command"})
			}
		}
		if input.Tool.RunInBackground || slices.ContainsFunc(calls, func(c commitCall) bool { return c.background }) {
			problems = addProblem(problems, "a commit run in the background cannot be bound to its risk declaration, since the hook cannot tell when it finishes: run it in the foreground, without "+backgroundWays(hostOf(input)))
		}
		for _, c := range calls {
			if reflogDisabled(c.dir) {
				problems = addProblem(problems, "the risk declaration is bound to the commit through the HEAD reflog, which this repository is set not to keep (core.logAllRefUpdates is false): run git config core.logAllRefUpdates true, then commit again")
			}
			if marked && !c.inExistingRepository() {
				problems = addProblem(problems, "the commit runs in a directory that is not a git repository yet (this command creates it, or it lies outside any repository), so its risk declaration cannot be bound to it: create the repository in one command, then run the commit with its echo declaration in the next")
			}
		}
	}
	published, warnings := publishProblems(input.Tool.Command, input.Cwd, input.StateDir, landing)
	if _, err := gitOutput(input.Cwd, "rev-parse", "--git-dir"); err != nil {
		for i := range published {
			if published[i].rule == ruleMergeUnverified {
				published[i].text += ". This session runs in no repository, so the bushi-verifier's launch prompt must name the repository's absolute path, or its verdict is not recorded"
			}
		}
	}
	for _, p := range slices.Concat(published, stateProblems(input.Tool.Command, input.Cwd, input.StateDir), secretShellProblems(input.Tool.Command, input.Cwd)) {
		if !slices.Contains(problems, p) {
			problems = append(problems, p)
		}
	}
	problems = slices.DeleteFunc(problems, func(p problem) bool { return isUnserved(p.rule) })
	problems, notices := byLevel(input.StateDir, problems)
	if len(secrets) > 0 {
		blocked, noted := byLevel(input.StateDir, []problem{{ruleCommitSecrets, "the commit may hold secrets: " + strings.Join(secrets, ", ") + "; take them out before it is pushed unless the user confirms they are not secrets"}})
		if len(blocked) == 0 {
			secrets, notices = nil, append(notices, noted...)
		}
	}
	if len(secrets) == 0 {
		var dirs []string
		for _, c := range calls {
			dirs = append(dirs, c.dir)
		}
		notePlanChange("pre-tool-use-bash", problems, notices, dirs...)
	}
	// Only a command the hook lets through leaves a pending entry: a denied one never runs, so nothing would close it,
	// nor would anything on a runtime without the hook that settles it.
	if len(problems) == 0 && len(secrets) == 0 && !isUnserved(ruleCommitRiskTrailer) {
		if err := recordPending(input.ToolUseID, calls, markers, marked); err != nil {
			unbound, noted := byLevel(input.StateDir, []problem{{ruleCommitRiskTrailer, fmt.Sprintf("the commit's risk declaration could not be recorded (%v), so it would not be bound to the commit: repair or remove the file it names, then run the commit again", err)}})
			problems, notices = append(problems, unbound...), append(notices, noted...)
		}
	}
	if len(problems) == 0 && len(secrets) == 0 {
		// Not knowing the default branch refuses nothing, whatever the level of the rules it silences.
		refused, noted := byLevel(input.StateDir, unknownDefaultBranch(input, calls))
		notices = slices.Concat(notices, refused, noted)
	}
	var decision, reason string
	defer func() {
		if decision != "deny" {
			startSessionCommand(input)
			startCommandWindow(input)
			noteWorktrees(input)
			for _, c := range calls {
				recordPreCheck(c.dir, !c.known || c.unread())
			}
		}
	}()
	switch {
	case len(problems) > 0:
		if len(secrets) > 0 {
			problems = append(problems, problem{ruleCommitSecrets, "the commit may hold secrets: " + strings.Join(secrets, ", ") + "; take them out of the commit unless the user confirms they are not secrets"})
		}
		what, again := "this commit", "commit"
		if len(calls) == 0 {
			what, again = "this command", "run it"
		}
		decision, reason = "deny", stamp("%s was not run; fix each problem, then %s again:\n- %s", what, again, joinProblems(problems, "\n- "))
	case len(secrets) > 0:
		decision, reason = "deny", stamp("this commit was not run: it may hold secrets (%s); take them out of the commit, or, when the user confirms they are not secrets, the user commits it from their own terminal", strings.Join(secrets, ", "))
		problems = []problem{{ruleCommitSecrets, ""}}
	default:
		return agents.Decision{Context: joinNotices(append([]string{notify(input, "pre-tool-use-bash", notices)}, warnings...)...)}, nil
	}
	if len(warnings) > 0 {
		reason += "\n" + strings.Join(warnings, "\n")
	}
	return deny(input, "pre-tool-use-bash", rulesOf(problems), refusal(reason))
}

var gitDirRedirect = regexp.MustCompile(`GIT_DIR|GIT_WORK_TREE|--git-dir|--work-tree`)

// scratchRoots are the temporary directories a probe or a scratch repository lives under; $TMPDIR is left
// out on purpose, since the hook sees Claude Code's, which a user may point anywhere.
var scratchRoots = []string{"/tmp", "/private/tmp", "/var/tmp", "/private/var/tmp", "/var/folders", "/private/var/folders"}

// scratchRepository reports whether dir is a throwaway repository: not the session's repository nor one
// of its worktrees, under a temporary root, and without a remote, so nothing committed there can leave
// except through the session's repository or a push, both still checked. A verifier's probes commit
// there by the dozen, and the commit checks only made them retry.
func scratchRepository(cwd, dir string) bool {
	session, err := commonDir(cwd)
	if cwd == "" || err != nil {
		return false
	}
	repo, err := commonDir(dir)
	return err == nil && repo != session && throwaway(dir)
}

// throwaway reports whether dir's repository is under a temporary root and has no remote.
func throwaway(dir string) bool {
	top, err := gitOutput(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return false
	}
	if resolved, err := filepath.EvalSymlinks(top); err == nil {
		top = resolved
	}
	if remotes, err := gitOutput(dir, "remote"); err != nil || remotes != "" {
		return false
	}
	return slices.ContainsFunc(scratchRoots, func(root string) bool {
		if resolved, err := filepath.EvalSymlinks(root); err == nil {
			root = resolved
		}
		return strings.HasPrefix(top, root+string(filepath.Separator))
	})
}

// commitProblems returns the problems that deny the commit and its secret findings.
func commitProblems(c commitCall, dir, session string, markers []int, marked bool) ([]problem, []string) {
	var problems []problem
	// GIT_DIR and --git-dir name a repository other than the one c.dir resolves to, so no later check or
	// the author lookup would read the repository the commit lands in.
	if c.gitDir {
		problems = append(problems, problem{ruleCommitIdentity, "GIT_DIR and --git-dir send the commit to a repository the hook does not follow, so its checks and its author cannot be read: run the commit from the repository's directory, with git -C when needed"})
	}
	root, err := gitOutput(c.dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return problems, nil
	}
	blind := stagesFirst(root, c)
	if blind {
		problems = append(problems, problem{ruleCommitStagedFirst, commitmsg.StagedFirst + ", so this check cannot see what the commit would hold: run the git add (or other staging command) as its own Bash command, then run only the echo declaration and git commit, as in echo \"Risk: none\" && git commit -m \"feat: x\""})
	} else {
		added := addedLines(root, c)
		if markers := conflictMarkers(added); len(markers) > 0 {
			problems = append(problems, problem{ruleCommitConflictMarkers, fmt.Sprintf("the commit adds conflict markers at %s: resolve the conflict, remove the markers and stage the files again", strings.Join(markers, ", "))})
		}
		if p := sizeProblem(root, dir, c); p != "" {
			problems = append(problems, problem{ruleCommitSliceBudget, p})
		}
		if p := unstagedTestsProblem(root, c); p != "" {
			problems = append(problems, problem{ruleCommitTestsUnstaged, p})
		}
		// A message the hook cannot read may name item 6, so the post-check checks it once it lands.
		if c.known {
			if p := weakenedTestsProblem(root, c, added, markers); p != "" {
				problems = append(problems, problem{ruleCommitTestWeakened, p})
			}
		}
	}
	secrets := secretFindings(committedFiles(root, c), addedLines(root, c))
	if blind {
		// The staging may replace what the index holds now, so only what the files still hold counts.
		now := c
		now.all = true
		kept := secretFindings(committedFiles(root, now), addedLines(root, now))
		secrets = slices.DeleteFunc(secrets, func(s string) bool { return !slices.Contains(kept, s) })
	}
	if c.known && !commitmsg.Conventional(c.subject) {
		problems = append(problems, problem{ruleCommitSubject, fmt.Sprintf("the subject %q is not a Conventional Commit: write it as type(scope): description, for example \"fix(hooks): keep the session id\"", c.subject)})
	}
	var files []string
	if !blind {
		files = committedPaths(root, c)
	}
	_, inMessage := risk.Trailer(c.message)
	lined := c.riskTrailer || c.known && inMessage
	if lined {
		problems = append(problems, problem{ruleCommitRiskTrailer, riskLineProblem})
	}
	if !rootExempt(root, c, files) && !concludesMerge(root) {
		// A message the hook cannot read is checked against the paths once it lands.
		if p := trailerProblem(files, markers, marked, false); p != "" && (marked && c.known || !marked && !lined) {
			problems = append(problems, problem{ruleCommitRiskTrailer, p})
		}
	}
	if p := identityProblem(root, c); p != "" {
		problems = append(problems, problem{ruleCommitIdentity, p})
	}
	problems = append(problems, rejudge(root, dir, false, func() []problem {
		ps := []problem{{ruleCommitDefaultBranch, defaultBranchProblem(root)}}
		if !blind {
			ps = append(ps, problem{ruleCommitDefaultBranchRisk, defaultBranchRiskProblem(root, c, markers)})
		}
		return ps
	})...)
	if p := planProblem(root, dir, c, blind, session); p.text != "" {
		problems = append(problems, p)
	}
	return problems, secrets
}

// identityProblem refuses a commit that would hide the agent's work under another author, since work
// authored by someone else never waits for a bushi-verifier: --author, reusing a foreign commit's message
// (git copies its author too), or --amend of a foreign HEAD, which keeps HEAD's author.
func identityProblem(root string, c commitCall) string {
	if c.author {
		return "--author records the commit as someone else's work, which no bushi-verifier checks: commit without --author; only the user records another author, from their own terminal"
	}
	own := ownEmail(root)
	if p := emailProblem(own, c.emails); p != "" {
		return p
	}
	if c.reuse != "" {
		if author, err := gitOutput(root, "log", "-1", "--format=%ae", c.reuse, "--"); err == nil && foreignAuthor(own, author) {
			return fmt.Sprintf("-C, -c, --reuse-message and --reedit-message copy the author of %s, %s, so your change would pass as their work, which no bushi-verifier checks: write the message with -m instead", c.reuse, strings.TrimSpace(author))
		}
	}
	if !c.amend {
		return ""
	}
	if author, err := gitOutput(root, "log", "-1", "--format=%ae", "HEAD"); err == nil && foreignAuthor(own, author) {
		return fmt.Sprintf("--amend keeps HEAD's author, %s, so your change would pass as their work, which no bushi-verifier checks: commit it as a new commit instead", strings.TrimSpace(author))
	}
	return ""
}

// emailProblem refuses an author email other than the repository's user.email, or one the hook cannot
// read: it would record the agent's work as someone else's.
func emailProblem(own string, overrides []emailOverride) string {
	for _, o := range overrides {
		if o.readable() && strings.EqualFold(own, strings.TrimSpace(o.value)) {
			continue
		}
		what := fmt.Sprintf("a value the hook cannot read (%s)", o.value)
		if o.readable() {
			what = fmt.Sprintf("%s, not this repository's user.email", strings.TrimSpace(o.value))
		}
		return fmt.Sprintf("%s sets the commit's author email to %s, so your change would pass as someone else's work, which no bushi-verifier checks: commit with the configured identity; only the user commits under another one, from their own terminal", o.source, what)
	}
	return ""
}

// planProblem refuses the commit as the edit gate refuses edits while the branch's plan waits for the
// user; a commit of task documents alone under .bushi/ passes.
func planProblem(root, dir string, c commitCall, blind bool, session string) problem {
	// Without an absolute directory the root is resolved from the process's own, not the session's.
	if !filepath.IsAbs(c.dir) {
		return problem{}
	}
	if !blind {
		files := committedPaths(root, c)
		if len(files) > 0 && !slices.ContainsFunc(files, func(f string) bool { return !strings.HasPrefix(f, ".bushi/") }) {
			return problem{}
		}
	}
	p, err := planCheck(root, dir, session, "commit", "pre-tool-use-bash")
	if err != nil {
		logGate("pre-tool-use-bash", err)
	}
	return p
}

// defaultSliceBudget is the slice budget a task document without one is measured against: the Bushi
// config's, else the built-in default.
func defaultSliceBudget(dir string) int {
	if dir == "" {
		return content.DefaultThresholds.SliceBudget
	}
	return hookConfig(dir).Resolve(nil).SliceBudget
}

func sizeProblem(root, dir string, c commitCall) string {
	branch, err := gitOutput(root, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return ""
	}
	for _, path := range branchDocuments(root, branch) {
		src, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		row, lines, err := size.Slice(root, src, branch, &size.Next{Worktree: c.all, Paths: c.paths})
		if err != nil || row.Start == "" {
			return ""
		}
		value := taskdoc.SliceBudget(src, row)
		if value == "" {
			value = strconv.Itoa(defaultSliceBudget(dir))
		}
		if !taskdoc.ValidBudget(value) {
			given := "budget: " + value
			if row.Budget != "" {
				given = "budget=" + value + " in its slices row"
			}
			return fmt.Sprintf("task document %s gives the current slice %s, which is invalid: end the slice's row with budget=<n> for a positive number of changed lines or budget=exception, or write a positive budget for every slice, with the user's words in its Log", path, given)
		}
		budget, nan := strconv.Atoi(value)
		if nan != nil || lines <= size.Ceiling(src, row, budget) {
			return ""
		}
		if feature := taskdoc.FrontmatterValue(src, "branch"); taskdoc.FrontmatterValue(src, "delivery") == "chain" && branch == feature {
			return fmt.Sprintf("with this commit the work committed directly on %s, the tracker of task document %s, measures %d changed lines since %s, over the document's budget of %d (binaries, lockfiles, snapshots, generated files and .bushi/ skipped); a slice row's budget does not apply here: commit the slice on its own branch, %s-<n>-<name>, and merge it, or, if the user accepts the overrun, write budget: with the number they accept in the frontmatter and record their words in its Log", feature, path, lines, row.Start, budget, feature)
		}
		return fmt.Sprintf("with this commit the current slice of task document %s measures %d changed lines since %s, over its budget of %d (binaries, lockfiles, snapshots, generated files and .bushi/ skipped): split it with bushi-slice-diff, or, if the user accepts the overrun, end this slice's row in slices with budget=<n> for the number they accept or budget=exception, rather than budget: exception for every slice, and record the user's words in its Log", path, lines, row.Start, budget)
	}
	return ""
}

// secretPatterns name the credential formats whose added lines make the hook ask; the reason names the
// kind and place, never the value.
var secretPatterns = []struct {
	name string
	re   *regexp.Regexp
}{
	{"private key", regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY(?: BLOCK)?-----`)},
	{"AWS access key", regexp.MustCompile(`\b(?:AKIA|ASIA)[0-9A-Z]{16}\b`)},
	{"GitHub token", regexp.MustCompile(`\b(?:gh[pousr]_[A-Za-z0-9]{36,}|github_pat_[A-Za-z0-9_]{60,})`)},
	{"GitLab token", regexp.MustCompile(`\bglpat-[A-Za-z0-9_-]{20,}`)},
	{"Anthropic API key", regexp.MustCompile(`\bsk-ant-[A-Za-z0-9_-]{20,}`)},
	{"OpenAI API key", regexp.MustCompile(`\bsk-(?:(?:proj|svcacct|admin)-[A-Za-z0-9_-]{40,}|[A-Za-z0-9]{40,})`)},
	{"Slack token", regexp.MustCompile(`\bxox[abprs]-[A-Za-z0-9-]{10,}`)},
	{"Google API key", regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{35}`)},
	{"Stripe live key", regexp.MustCompile(`\b[rs]k_live_[0-9A-Za-z]{20,}`)},
}

func secretFindings(files []string, added []addedLine) []string {
	var found []string
	for _, a := range added {
		for _, p := range secretPatterns {
			if m := p.re.FindString(a.text); m != "" && !strings.HasSuffix(m, "EXAMPLE") {
				found = append(found, fmt.Sprintf("%s at %s:%d", p.name, a.path, a.line))
				break
			}
		}
	}
	for _, f := range files {
		if base := filepath.Base(f); base == ".env" || strings.HasPrefix(base, ".env.") && !envTemplate(base) {
			found = append(found, "environment file "+f)
		}
	}
	return found
}

func envTemplate(base string) bool {
	for _, s := range []string{".example", ".sample", ".template", ".dist"} {
		if strings.HasSuffix(base, s) {
			return true
		}
	}
	return false
}

func committedFiles(root string, c commitCall) []string {
	return changedBy(root, c, "--diff-filter=AMR")
}

// committedPaths includes deletions: removing a migration is as risky as adding one.
func committedPaths(root string, c commitCall) []string {
	return changedBy(root, c, "--diff-filter=ACDMRT")
}

// changedBy lists the files the commit would change, against HEAD's parent for an amend; a rename lists
// both its paths unless opts holds -M, so a move out of a risky directory still names its source. A zero
// call (the post-check) reads the landed HEAD.
func changedBy(root string, c commitCall, opts ...string) []string {
	if c.dir == "" {
		out, err := gitOutput(root, append(append([]string{"diff-tree", "-r", "--root", "--no-commit-id", "--name-only"}, opts...), "HEAD")...)
		if err != nil || out == "" {
			return nil
		}
		return strings.Split(out, "\n")
	}
	base := headOrEmpty(root)
	if c.amend {
		base = parentOrEmpty(root)
	}
	args := append([]string{"diff", "--cached", base, "--name-only", "--no-renames"}, opts...)
	if c.all || len(c.paths) > 0 {
		args = append([]string{"diff", base, "--name-only", "--no-renames"}, opts...)
	}
	out, err := gitOutput(root, append(append(args, "--"), c.paths...)...)
	if err != nil || out == "" {
		return nil
	}
	return strings.Split(out, "\n")
}

func stagesFirst(root string, c commitCall) bool {
	for _, dir := range c.stagedIn {
		if r, err := gitOutput(dir, "rev-parse", "--show-toplevel"); err == nil && r == root {
			return true
		}
	}
	return false
}

// unread reports whether a staging command before the commit keeps the hook from reading what it will hold.
func (c commitCall) unread() bool {
	root, err := gitOutput(c.dir, "rev-parse", "--show-toplevel")
	return err == nil && stagesFirst(root, c)
}

// landingItems returns the risk items of the commits a command makes, as far as the hook can read them: the
// declared ones and those the paths raise in a commit that is neither an exempt root nor a merge's.
func landingItems(calls []commitCall, declared []int) []int {
	items := declared
	for _, c := range calls {
		root, err := gitOutput(c.dir, "rev-parse", "--show-toplevel")
		if err != nil || stagesFirst(root, c) || concludesMerge(root) {
			continue
		}
		if files := committedPaths(root, c); !rootExempt(root, c, files) {
			items = mergeItems(items, risk.Missing(risk.Classify(files), items))
		}
	}
	return items
}

type addedLine struct {
	path string
	line int
	text string
}

// conflictMarkers lists path:line for each added line that opens or closes a conflict; a bare =======
// is left alone, since it is also a Markdown heading underline.
func conflictMarkers(added []addedLine) []string {
	var found []string
	for _, a := range added {
		if isMarker(a.text) {
			found = append(found, a.path+":"+strconv.Itoa(a.line))
		}
	}
	return found
}

// addedLines reads the lines the commit would add: the staged diff, or the tracked changes for -a and
// pathspec commits.
func addedLines(root string, c commitCall) []addedLine {
	args := []string{"diff", "--cached"}
	if c.all || len(c.paths) > 0 {
		args = []string{"diff", headOrEmpty(root)}
	}
	args = append(args, "-U0", "--no-color", "--no-ext-diff", "--")
	diff, err := gitOutput(root, append(args, c.paths...)...)
	if err != nil {
		return nil
	}
	return parseAdded(diff)
}

// parseAdded reads the added lines of a -U0 diff.
func parseAdded(diff string) []addedLine {
	var added []addedLine
	var path, prev string
	line := 0
	for _, l := range strings.Split(diff, "\n") {
		switch {
		case strings.HasPrefix(l, "+++ ") && strings.HasPrefix(prev, "--- "):
			path = strings.TrimPrefix(strings.TrimPrefix(l, "+++ "), "b/")
		case strings.HasPrefix(l, "@@ "):
			line = hunkStart(l)
		case strings.HasPrefix(l, "+"):
			added = append(added, addedLine{path, line, l[1:]})
			line++
		}
		prev = l
	}
	return added
}

// rootExempt reports whether a commit without a parent may go without a risk declaration: only when its paths
// raise neither item 1 nor item 2. Once a repository has a commit, no range the Stop check or the verifier
// bound reads (see taskBase and ownCommits) holds its root, so its declaration is the only one data or
// security work committed at the root gets; a scaffold of manifests or CI files stays exempt.
func rootExempt(root string, c commitCall, files []string) bool {
	return rootCommit(root, c) && !slices.ContainsFunc(risk.Classify(files), func(f risk.Finding) bool {
		return f.Item == content.RiskData || f.Item == content.RiskSecurity
	})
}

// concludesMerge reports whether a commit in root concludes a merge, which needs no risk declaration: the
// merged branch was declared and measured where it was made.
func concludesMerge(root string) bool {
	_, err := gitOutput(root, "rev-parse", "--verify", "--quiet", "MERGE_HEAD")
	return err == nil
}

// rootCommit reports whether the commit has no parent: a repository's first commit, an orphan branch's
// first commit, or an amend of one.
func rootCommit(root string, c commitCall) bool {
	ref := "HEAD"
	if c.amend {
		ref = "HEAD^"
	}
	_, err := gitOutput(root, "rev-parse", "--verify", "--quiet", ref)
	return err != nil
}

// parentOrEmpty is HEAD's first parent, or git's empty tree for a root commit.
func parentOrEmpty(root string) string {
	if _, err := gitOutput(root, "rev-parse", "--verify", "--quiet", "HEAD^"); err != nil {
		return risk.EmptyTree
	}
	return "HEAD^"
}

// headOrEmpty is HEAD, or git's empty tree before the first commit.
func headOrEmpty(root string) string {
	if _, err := gitOutput(root, "rev-parse", "--verify", "--quiet", "HEAD"); err != nil {
		return risk.EmptyTree
	}
	return "HEAD"
}

func isMarker(l string) bool {
	for _, m := range []string{"<<<<<<<", ">>>>>>>"} {
		if rest, ok := strings.CutPrefix(l, m); ok && (rest == "" || rest[0] == ' ') {
			return true
		}
	}
	return false
}

// hunkStart reads the new-file start line of a hunk header: @@ -a,b +c,d @@.
func hunkStart(header string) int {
	_, after, _ := strings.Cut(header, " +")
	n, _ := strconv.Atoi(strings.FieldsFunc(after, func(r rune) bool { return r == ',' || r == ' ' })[0])
	return n
}

// rejudge returns what judge finds in root, judged again under the default branch origin names now when that is
// another one. It asks origin when the first answer would refuse the call or finds unverified work bound for another
// branch, which it then leaves out, and always when the call rewrites or deletes a branch, which an outdated name
// would let through.
func rejudge(root, stateDir string, rewrites bool, judge func() []problem) []problem {
	found := func() []problem {
		return slices.DeleteFunc(judge(), func(p problem) bool { return p.text == "" || isUnserved(p.rule) })
	}
	ps := found()
	elsewhere := func(p problem) bool { return p.rule == ruleOtherBranch }
	refused, _ := byLevel(stateDir, ps)
	if !rewrites && len(refused) == 0 && !slices.ContainsFunc(ps, elsewhere) {
		return ps
	}
	changed, cure := askOrigin(root)
	ps = slices.DeleteFunc(found(), elsewhere)
	if changed {
		return ps
	}
	if len(ps) > 0 {
		ps[len(ps)-1].text += cure
	}
	return ps
}

// unknownDefaultBranch says, once per session and repository, that the default branch of a repository the command
// commits in or publishes from is unknown.
func unknownDefaultBranch(input agents.Event, calls []commitCall) []problem {
	var out []problem
	tell := func(r rule, dir string) {
		if isUnserved(r) {
			return
		}
		root, err := gitOutput(dir, "rev-parse", "--show-toplevel")
		if err != nil || taskdoc.DefaultBranch(root) != "" {
			return
		}
		if _, err := gitOutput(root, "rev-parse", "--verify", "--quiet", "HEAD"); err != nil {
			return
		}
		told, _, _ := sessionstate.Get(input.StateDir, "default-branch", input.SessionID)
		if slices.Contains(strings.Split(told, "\n"), root) {
			return
		}
		// A state that cannot be written only tells it again.
		_ = sessionstate.Put(input.StateDir, "default-branch", input.SessionID, told+root+"\n", time.Now())
		out = append(out, problem{r, fmt.Sprintf("the default branch of %s is unknown, so Bushi cannot tell what lands on it nor which commits still need a bushi-verifier: run %s", root, taskdoc.DefaultBranchCure(root))})
	}
	for _, c := range calls {
		tell(ruleCommitDefaultBranch, c.dir)
	}
	for _, sc := range shellCommands(input.Tool.Command, input.Cwd) {
		w := sc.words
		if len(w) == 0 {
			continue
		}
		if sub, _, d := gitSubcommand(w[1:], sc.dir); w[0] == "git" && sub == "push" {
			tell(ruleMergeUnverified, d)
		} else if _, merges := parseGhMerge(w[1:], sc); w[0] == "gh" && merges {
			tell(ruleMergeUnverified, sc.dir)
		}
	}
	return out
}

func defaultBranchProblem(root string) string {
	branch, err := gitOutput(root, "rev-parse", "--abbrev-ref", "HEAD")
	def := taskdoc.DefaultBranch(root)
	if err != nil || branch != def {
		return ""
	}
	paths, _ := filepath.Glob(filepath.Join(root, taskdoc.Dir, "*.md"))
	for _, path := range paths {
		src, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		owner := taskdoc.FrontmatterValue(src, "branch")
		open := slices.ContainsFunc(taskdoc.Tasks(src), func(t taskdoc.Task) bool { return !t.Done })
		if open && owner != "" && owner != def {
			return fmt.Sprintf("the commit lands on the default branch %s while task document %s owns open work for branch %s: run git switch %s (or create that branch from here) and commit there; if that work already merged, run bushi task archive %s --yes instead (it refuses, naming why, when it cannot)", def, path, owner, owner, strings.TrimSuffix(filepath.Base(path), ".md"))
		}
	}
	return ""
}

// defaultBranchRiskProblem refuses item 1 or 2 work on the default branch, where no range the Stop check
// or the verifier bound reads holds it (see taskBase and ownCommits): the commit's paths raise the item, or
// its Risk line or echo declaration declares it. An amend answers only for what it adds to HEAD, so a message-only amend of a
// commit already there passes. A commit without a parent keeps the root commit rule (rootExempt), and the
// commit concluding a merge passes, since the merged branch was measured where it was made.
func defaultBranchRiskProblem(root string, c commitCall, markers []int) string {
	def := taskdoc.DefaultBranch(root)
	if branch, err := gitOutput(root, "rev-parse", "--abbrev-ref", "HEAD"); err != nil || branch != def || rootCommit(root, c) {
		return ""
	}
	if concludesMerge(root) {
		return ""
	}
	added := c
	added.amend = false
	var declared []int
	if c.known && !c.amend {
		declared, _ = risk.Trailer(c.message)
	}
	if c.amend {
		markers = nil
	}
	if items := verifierItems(changedBy(root, added, "--diff-filter=ACDMRT"), declared, markers); len(items) > 0 {
		return fmt.Sprintf("the commit puts %s work on the default branch %s, where no bushi-verifier check counts it: create a feature branch from here (git switch -c <branch>) and commit there, or leave the commit to the user", strings.Join(items, " and "), def)
	}
	return ""
}

// verifierItems describes the items 1 and 2 that paths raise or the Risk trailer or the echo declaration
// names, one entry per item, with the source of one only declared.
func verifierItems(paths []string, trailer, echoed []int) []string {
	var out []string
	for _, item := range []int{content.RiskData, content.RiskSecurity} {
		var raised []string
		for _, f := range risk.Classify(paths) {
			if f.Item == item {
				raised = append(raised, f.Class+": "+f.Path)
			}
		}
		switch {
		case len(raised) > 0:
			out = append(out, fmt.Sprintf("item %d (%s)", item, strings.Join(raised, ", ")))
		case slices.Contains(trailer, item) && slices.Contains(echoed, item):
			out = append(out, fmt.Sprintf("item %d (declared in the Risk trailer and by its echo line)", item))
		case slices.Contains(trailer, item):
			out = append(out, fmt.Sprintf("item %d (declared in the Risk trailer)", item))
		case slices.Contains(echoed, item):
			out = append(out, fmt.Sprintf("item %d (declared by its echo line)", item))
		}
	}
	return out
}

// commitCalls finds the git commit invocations of a Bash command, following cd and git -C. It reads the
// command as plain words: variables, globs and command substitutions stay unevaluated.
func commitCalls(command, cwd string) []commitCall {
	calls := commitCallsOf(shellCommands(command, cwd))
	if slices.ContainsFunc(calls, hasUnreadableEmail) {
		return calls
	}
	// shellSegments cuts a command at an unquoted $( or backtick, so a commit whose email value holds
	// one is never parsed; read the command again with the substitution kept in its word.
	for _, c := range commitCallsOf(shellCommandsIn(command, cwd, nil, true)) {
		if hasUnreadableEmail(c) {
			calls = append(calls, c)
		}
	}
	return calls
}

func hasUnreadableEmail(c commitCall) bool {
	return slices.ContainsFunc(c.emails, func(o emailOverride) bool { return !o.readable() })
}

func commitCallsOf(commands []shellCommand) []commitCall {
	var calls []commitCall
	var staged, created []string
	for _, sc := range commands {
		words := sc.words
		if len(words) == 0 || words[0] != "git" {
			continue
		}
		if c, ok := parseCommit(words[1:], sc.dir, sc.env); ok {
			c.stagedIn = slices.Clone(staged)
			c.created = slices.Clone(created)
			c.background = sc.background
			calls = append(calls, c)
		} else if sub, args, d := gitSubcommand(words[1:], sc.dir); changesIndex(sub, args) {
			staged = append(staged, d)
		} else if dir := createdDir(sub, args, d); dir != "" {
			created = append(created, dir)
		}
	}
	return calls
}

type shellCommand struct {
	words []string
	dir   string
	// writes are the targets of the command's output redirections.
	writes []string
	// env is the environment the command runs in as far as the hook can tell: what an enclosing shell
	// exported or assigned earlier, then the command's own leading assignments and env operands.
	env map[string]string
	// assigned are the command's own assignments in env, the ones it certainly gets.
	assigned []string
	// background is true when the command runs detached, ended by a lone &.
	background bool
}

// shellCommands reads each simple command of a Bash command, without its leading keywords, variable assignments
// and env, command or timeout wrappers, with the directory earlier cd commands leave it in; cd itself is not
// returned, and the script of sh -c, bash -c or zsh -c is read as its own commands. A cd, a shell or a
// bare redirection with output redirections is returned without words.
func shellCommands(command, cwd string) []shellCommand {
	return shellCommandsIn(command, cwd, nil, false)
}

// shellCommandsIn is shellCommands for a script that inherits env. An assignment on a line of its own and
// an export persist for the commands after it, whether or not the shell would export the first: a variable
// the hook cannot tell is exported counts as one. A leading assignment persists only when its value holds
// a substitution. With whole, an unquoted substitution stays in its word (see shellSegmentsIn).
func shellCommandsIn(command, cwd string, inherited map[string]string, whole bool) []shellCommand {
	var out []shellCommand
	dir := cwd
	shellEnv := maps.Clone(inherited)
	if shellEnv == nil {
		shellEnv = map[string]string{}
	}
	for _, seg := range shellSegmentsIn(command, whole) {
		words, at, assigned := unwrapCommand(seg.words, dir)
		env := maps.Clone(shellEnv)
		for _, a := range assigned {
			name, value, _ := strings.Cut(a, "=")
			env[name] = value
			// The hook reads a substitution's words as commands of their own, so the command an assignment
			// holding one prefixes may be one the hook never sees.
			if strings.ContainsAny(value, "$`") {
				shellEnv[name] = value
			}
		}
		sc := shellCommand{words: words, dir: at, writes: seg.writes, env: env, assigned: assigned, background: seg.background}
		switch {
		case len(words) == 0:
			maps.Copy(shellEnv, env)
		case words[0] == "export" || exportsWithDeclare(words):
			maps.Copy(shellEnv, env)
			for _, w := range words[1:] {
				if name, value, ok := strings.Cut(w, "="); ok {
					shellEnv[name] = value
				}
			}
		case words[0] == "cd":
			// Behind a keyword, a brace or timeout, a cd may not run, or may run in a process of its own (a piped or
			// background group), so it does not move the commands after it.
			wrapped := slices.ContainsFunc(seg.words[:slices.Index(seg.words, "cd")], func(w string) bool {
				return w != "-p" && slices.Contains(compoundKeywords, w) || isTimeout(w)
			})
			if len(words) > 1 && !wrapped {
				dir = joinDir(dir, words[1])
			}
			sc.words = nil
		case shells[filepath.Base(words[0])]:
			if script, _ := shellInput(words); script != "" {
				inner := shellCommandsIn(script, at, env, whole)
				for i := range inner {
					inner[i].background = inner[i].background || seg.background
				}
				out = append(out, inner...)
			}
			sc.words = nil
		}
		if len(sc.words) > 0 || len(sc.writes) > 0 {
			out = append(out, sc)
		}
	}
	return out
}

// exportsWithDeclare reports whether words are declare -x or typeset -x, which export like export does.
func exportsWithDeclare(words []string) bool {
	return (words[0] == "declare" || words[0] == "typeset") && slices.ContainsFunc(words[1:], func(w string) bool {
		return strings.HasPrefix(w, "-") && !strings.HasPrefix(w, "--") && strings.Contains(w, "x")
	})
}

var shells = map[string]bool{"sh": true, "bash": true, "zsh": true, "dash": true, "ksh": true}

// envDirectory is env's -C with its directory in the same word, alone or after options that take no value.
var envDirectory = regexp.MustCompile(`^-[0iv]*C(.+)$`)

// compoundKeywords are the words the parser leaves on the command a compound command or a prefix opens.
var compoundKeywords = []string{"{", "if", "elif", "then", "while", "until", "do", "else", "!", "time", "-p", "nohup", "builtin"}

// unwrapCommand drops the keywords, variable assignments and env, command and timeout wrappers before a command, in
// any order, returning the command they run, the directory env -C runs it in and the assignments it dropped;
// command -v and -V only look a name up, so they run nothing.
func unwrapCommand(words []string, dir string) ([]string, string, []string) {
	var assigned []string
	for len(words) > 0 {
		switch w := words[0]; {
		case slices.Contains(compoundKeywords, w):
			words = words[1:]
		case strings.Contains(w, "=") && !strings.HasPrefix(w, "-"):
			assigned = append(assigned, w)
			words = words[1:]
		case filepath.Base(w) == "env":
			words = words[1:]
			for len(words) > 0 && strings.HasPrefix(words[0], "-") {
				opt := words[0]
				if !strings.HasPrefix(opt, "--") && len(opt) > 2 {
					// -C/dir, alone or after other letters, names the directory in the same word.
					if m := envDirectory.FindStringSubmatch(opt); m != nil {
						opt = "--chdir=" + m[1]
					} else {
						opt = "-" + opt[len(opt)-1:]
					}
				}
				switch opt {
				case "-u", "--unset", "-C", "--chdir":
					if len(words) > 1 && (opt == "-C" || opt == "--chdir") {
						dir = joinDir(dir, words[1])
					}
					words = words[min(2, len(words)):]
				default:
					if v, ok := strings.CutPrefix(opt, "--chdir="); ok {
						dir = joinDir(dir, v)
					}
					words = words[1:]
				}
			}
		case filepath.Base(w) == "command":
			words = words[1:]
			for len(words) > 0 && strings.HasPrefix(words[0], "-") {
				if strings.ContainsAny(words[0], "vV") {
					return nil, dir, assigned
				}
				words = words[1:]
			}
		case isTimeout(w):
			words = timedCommand(words[1:])
		default:
			return words, dir, assigned
		}
	}
	return words, dir, assigned
}

func isTimeout(word string) bool {
	return filepath.Base(word) == "timeout" || filepath.Base(word) == "gtimeout"
}

// timedCommand returns the command timeout runs, given the words after it: its options, the duration, the command.
func timedCommand(words []string) []string {
	for len(words) > 0 && strings.HasPrefix(words[0], "-") {
		opt := words[0]
		words = words[1:]
		if opt == "--" {
			break
		}
		// -s and -k take a value, in the same word when letters follow them.
		short := !strings.HasPrefix(opt, "--") && strings.IndexAny(opt, "sk") == len(opt)-1
		// timeout takes a long option cut short, such as --sig.
		if short || strings.HasPrefix("--signal", opt) || strings.HasPrefix("--kill-after", opt) {
			words = words[min(1, len(words)):]
		}
	}
	return words[min(1, len(words)):]
}

// shellInput returns what the shell command words runs: the script it takes with -c, or else the file it names. With
// neither, it runs its standard input.
func shellInput(words []string) (script, file string) {
	name := filepath.Base(words[0])
	attaches := name == "zsh" || name == "ksh"
	command, input := false, false
	i := 1
	for ; i < len(words) && (strings.HasPrefix(words[i], "-") || strings.HasPrefix(words[i], "+")) && words[i] != "--"; i++ {
		a := words[i]
		if strings.HasPrefix(a, "--") {
			continue
		}
		// zsh and ksh take an option's name in the same word too, as in -opipefail, where bash reads more options.
		if at := strings.Index(a, "o"); attaches && at > 0 {
			if at == len(a)-1 {
				i++
			}
			a = a[:at]
		} else if !attaches {
			i += strings.Count(a, "o") + strings.Count(a, "O")
		}
		command = command || a[0] == '-' && strings.Contains(a, "c")
		input = input || a[0] == '-' && strings.Contains(a, "s")
	}
	if i < len(words) && words[i] == "--" {
		i++
	}
	switch {
	case i >= len(words):
		return "", ""
	case command:
		return words[i], ""
	case input || words[i] == "/dev/stdin":
		return "", ""
	}
	return "", words[i]
}

// publishProblems returns the problems of each git push, git clean and gh pr merge in a Bash
// command, and of each git reset, checkout, switch or restore that would discard uncommitted changes, and the warnings for the risk declarations it could not settle before the publish check read the
// commits' risk. landing holds the risk items of the commits the same command makes, which no push check can
// read yet.
func publishProblems(command, cwd, stateDir string, landing []int) (out []problem, warnings []string) {
	settle := func(dir string) {
		if w := settleWarning(dir); w != "" && !slices.Contains(warnings, w) {
			warnings = append(warnings, w)
		}
	}
	add := func(ps ...problem) {
		for _, p := range ps {
			if p.text != "" && !slices.Contains(out, p) {
				out = append(out, p)
			}
		}
	}
	commands := shellCommands(command, cwd)
	gits := slices.DeleteFunc(slices.Clone(commands), func(sc shellCommand) bool {
		if w := sc.words; len(w) > 1 && w[0] == "git" {
			switch sub, _, _ := gitSubcommand(w[1:], sc.dir); sub {
			case "status", "log", "diff", "show", "fetch", "rev-parse":
				return true
			}
		}
		return !namesGit.MatchString(strings.Join(sc.words, " "))
	})
	branches := callBranches{}
	for _, sc := range commands {
		w := sc.words
		if len(w) == 0 {
			continue
		}
		switch path.Base(w[0]) {
		case "git":
			sub, args, d := gitSubcommand(w[1:], sc.dir)
			if slices.Contains([]string{"merge", "rebase", "reset", "switch", "checkout"}, sub) {
				if b := branches.in(d); b != nil {
					b.run(sub, args)
				}
			}
			switch sub {
			case "push":
				// A hook that outlives its timeout lets the whole command run unchecked.
				if gitMemo.left() < recheckTime {
					add(problem{rulePushScope, "the command holds more pushes than the hook can check in time: run each git push as its own command"})
					continue
				}
				settle(d)
				// Read as HEAD only in a push that is plain that way, since the base check of any other must see it
				// unread, and without git options such as -C, since the shell runs it in its own directory.
				named := slices.Clone(args)
				for i, a := range named {
					if a == "$(git branch --show-current)" && w[1] == "push" {
						named[i] = "HEAD"
					}
				}
				add(rejudge(d, stateDir, rewritesBranch(args), func() []problem {
					plain, pushed := plainPush(command, commands, d, named), args
					if plain {
						pushed = named
					}
					problems := pushProblems(d, pushed, len(gits) == 1)
					if b := branches.in(d); b != nil {
						for _, rev := range b.landed(pushed) {
							problems = append(problems, problem{ruleMergeUnverified, unverifiedProblem(d, rev)})
						}
					}
					if len(landing) > 0 {
						problems = append(problems, problem{ruleMergeUnverified, "a git push in the same command as a high-risk commit would publish it unverified, since the push check reads only commits that already landed: run the commit alone, then the push as its own command"})
					}
					return append(pushConfigProblems(parseGit(w[1:], sc.dir), sc.env), levelPush(problems, plain)...)
				})...)
			case "clean":
				add(problem{ruleGitClean, cleanProblem(d, args)})
			case "reset", "checkout", "switch", "restore":
				if gitDirRedirect.MatchString(command) || !scratchRepository(cwd, d) {
					add(problem{ruleGitDiscard, discardProblem(d, sub, args)})
				}
			}
		case "gh":
			if merge, ok := parseGhMerge(w[1:], sc); ok {
				settle(sc.dir)
				ref, unread := mergedRef(sc.dir, merge)
				add(problem{ruleMergeUnverified, unread})
				if ref != "" {
					add(rejudge(sc.dir, stateDir, false, func() []problem {
						return []problem{{ruleMergeUnverified, unverifiedProblem(sc.dir, ref)}}
					})...)
				}
			}
		}
	}
	// The commands above are cut at an unquoted substitution, which hides a merge whose repository is one before
	// the word merge; read them again with it kept in its word.
	for _, sc := range shellCommandsIn(command, cwd, nil, true) {
		if len(sc.words) == 0 || path.Base(sc.words[0]) != "gh" {
			continue
		}
		if merge, ok := parseGhMerge(sc.words[1:], sc); ok && merge.computesRepo() {
			_, unread := mergedRef(sc.dir, merge)
			add(problem{ruleMergeUnverified, unread})
		}
	}
	return out, warnings
}

// rewritesBranch reports whether a git push forces or deletes something.
func rewritesBranch(args []string) bool {
	return slices.ContainsFunc(args, func(a string) bool {
		return strings.HasPrefix(a, "+") || strings.HasPrefix(a, ":") || strings.HasPrefix(a, "--force") || a == "--delete" ||
			!strings.HasPrefix(a, "--") && strings.HasPrefix(a, "-") && strings.ContainsAny(a, "fd")
	})
}

// ruleOtherBranch marks what would hold a push to the default branch found in one that goes to another branch: nobody
// is told, but it makes rejudge ask origin whether that other branch is the default one now. No level applies to it.
const ruleOtherBranch rule = "other-branch"

// levelPush marks the problems of a plain push, except a secret, as ruleOtherBranch.
func levelPush(problems []problem, plain bool) []problem {
	for i, p := range problems {
		if plain && (p.rule == rulePushScope || p.rule == ruleMergeUnverified) {
			problems[i].rule = ruleOtherBranch
		}
	}
	return problems
}

var (
	plainRef = regexp.MustCompile(`^[\w./@+-]+$`)
	// plainPushFlags are the git push options that never change which branches it pushes to, and --tags.
	plainPushFlags = regexp.MustCompile(`^(-[ufqvn]+|-d|--(set-upstream|force|force-with-lease(=.*)?|force-if-includes|tags|follow-tags|no-verify|quiet|verbose|progress|porcelain|dry-run|atomic|delete))$`)
	namesGit       = regexp.MustCompile(`\bgit\b`)
	// keepsBranch are the git subcommands that leave the current branch and the git config as they are.
	// safeBranchFlags are the git branch options that change no upstream and no branch's name.
	safeBranchFlags = regexp.MustCompile(`^(-[dDravf]+|-vv|--(delete|list|all|remotes|verbose|show-current|merged|no-merged)(=.*)?)$`)
	keepsBranch     = []string{"add", "cherry-pick", "commit", "diff", "fetch", "log", "ls-files", "merge", "mv", "pull", "push", "reset", "restore", "rev-parse", "rm", "show", "status", "tag", "worktree"}
)

// plainPush reports whether a git push can be read, from its own words, the rest of its command and git's config,
// to go only to branches other than the default one. Anything it does not know makes the push not plain, so a form
// nobody thought of keeps the full check.
func plainPush(command string, commands []shellCommand, dir string, args []string) bool {
	root, err := gitOutput(dir, "rev-parse", "--show-toplevel")
	if err != nil || strings.Contains(command, "`") {
		return false
	}
	mode, _ := gitOutput(root, "config", "--get", "push.default")
	specs, _ := gitOutput(root, "config", "--get-regexp", `^remote\..*\.(push|mirror)$`)
	if specs != "" || !slices.Contains([]string{"", "simple", "current"}, mode) {
		return false
	}
	def := taskdoc.DefaultBranch(root)
	other := func(ref string) bool {
		name := strings.TrimPrefix(strings.TrimPrefix(ref, "refs/"), "heads/")
		return plainRef.MatchString(ref) && !strings.EqualFold(name, def) && !gitMemo.originDefault(name)
	}
	var positional []string
	tags, force, del := false, false, false
	for _, a := range args {
		if !strings.HasPrefix(a, "-") {
			positional = append(positional, a)
			continue
		}
		if !plainPushFlags.MatchString(a) {
			return false
		}
		tags = tags || a == "--tags"
		force = force || strings.HasPrefix(a, "--force") || !strings.HasPrefix(a, "--") && strings.Contains(a, "f")
		del = del || a == "-d" || a == "--delete"
	}
	// git push --tags without a refspec pushes tags alone.
	fromHead := len(positional) < 2 && (!tags || force)
	for i, a := range positional {
		if i == 0 {
			if strings.ContainsAny(a, "$*?[{") {
				return false
			}
			continue
		}
		src, dst, mapped := strings.Cut(strings.TrimPrefix(a, "+"), ":")
		if !mapped {
			dst = src
		}
		if dst == "HEAD" || dst == "@" {
			if del || src == "" {
				return false
			}
			fromHead = true
		} else if !other(dst) || src != "" && !plainRef.MatchString(src) {
			return false
		}
	}
	if branch, _ := gitOutput(root, "rev-parse", "--abbrev-ref", "HEAD"); fromHead && (branch == "HEAD" || !other(branch)) {
		return false
	}
	return !slices.ContainsFunc(commands, func(sc shellCommand) bool { return movesPush(sc.words, fromHead) })
}

// movesPush reports whether a command of the same call may change where a push goes: the git config, or, for a push
// of the current branch, which branch that is.
func movesPush(words []string, fromHead bool) bool {
	if len(words) == 0 {
		return false
	}
	switch words[0] {
	case "git":
		sub, args, _ := gitSubcommand(words[1:], "")
		names := slices.DeleteFunc(slices.Clone(args), func(a string) bool { return strings.HasPrefix(a, "-") && a != "-" })
		switch sub {
		case "branch":
			return slices.ContainsFunc(args, func(a string) bool { return strings.HasPrefix(a, "-") && !safeBranchFlags.MatchString(a) })
		case "remote":
			return len(names) > 0 && !slices.Contains([]string{"prune", "show", "get-url"}, names[0])
		case "stash":
			return len(names) > 0 && names[0] == "branch"
		case "rebase":
			return fromHead && len(names) > 1
		case "switch", "checkout":
			return fromHead
		}
		return !slices.Contains(keepsBranch, sub)
	case "gh":
		return slices.Contains(words, "checkout")
	case "echo", "printf":
		return false
	}
	return namesGit.MatchString(strings.Join(words, " "))
}

// pushProblems checks a git push: it must not delete or force the default branch, no commit it carries may hold a secret found once the commit landed, and
// anything else it pushes waits for the verifier like gh pr merge. alone says that no other git command of
// the call may change what it carries.
func pushProblems(dir string, args []string, alone bool) []problem {
	root, err := gitOutput(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return nil
	}
	def := taskdoc.DefaultBranch(root)
	branch, _ := gitOutput(root, "rev-parse", "--abbrev-ref", "HEAD")
	del, force := false, false
	var positional []string
	var problems []problem
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--":
			positional = append(positional, args[i+1:]...)
			i = len(args)
		case a == "--delete":
			del = true
		case a == "--force" || strings.HasPrefix(a, "--force-with-lease"):
			force = true
		case a == "--mirror" || a == "--prune":
			problems = append(problems, problem{rulePushScope, fmt.Sprintf("git push %s can delete or overwrite any remote branch, the default branch included: push named branches instead, or leave it to the user", a)})
		case a == "--all" || a == "--branches" || a == "--tags":
			what := "branch"
			if a == "--tags" {
				what = "tag"
			}
			problems = append(problems, problem{rulePushScope, fmt.Sprintf("git push %s pushes every local %s, which the hook cannot check in time: push named branches instead", a, what)})
		case a == "--repo" || a == "--push-option" || a == "--receive-pack" || a == "--exec":
			i++
		case strings.HasPrefix(a, "--"):
		case strings.HasPrefix(a, "-") && len(a) > 1:
			force = force || strings.Contains(a, "f")
			del = del || strings.Contains(a, "d")
			if strings.HasSuffix(a, "o") {
				i++
			}
		default:
			positional = append(positional, a)
		}
	}
	var refspecs []string
	if len(positional) > 0 {
		refspecs = positional[1:]
	}
	var deleted, sources []string
	pushes := len(refspecs) == 0 && !del
	if pushes {
		problems = append(problems, defaultPushProblems(root)...)
		sources = append(sources, "HEAD")
	}
	isDefault := func(name string) bool { return name == def || gitMemo.originDefault(name) }
	if pushes && force && isDefault(branch) {
		problems = append(problems, problem{rulePushScope, forcePushProblem(branch)})
	}
	for _, r := range refspecs {
		if del {
			deleted = append(deleted, r)
			continue
		}
		plus := strings.HasPrefix(r, "+")
		src, dst, mapped := strings.Cut(strings.TrimPrefix(r, "+"), ":")
		if strings.Contains(r, "*") || strings.TrimPrefix(r, "+") == ":" {
			problems = append(problems, problem{rulePushScope, fmt.Sprintf("git push %s pushes every branch it matches, which the hook cannot check in time: push named branches instead", r)})
			continue
		}
		if mapped && src == "" {
			deleted = append(deleted, dst)
			continue
		}
		pushes = true
		sources = append(sources, src)
		if !mapped {
			dst = src
		}
		if dst == "HEAD" || dst == "@" {
			dst = branch
		}
		if name := strings.TrimPrefix(dst, "refs/heads/"); (force || plus) && isDefault(name) {
			problems = append(problems, problem{rulePushScope, forcePushProblem(name)})
		}
	}
	for _, d := range deleted {
		name := strings.TrimPrefix(strings.TrimPrefix(d, "refs/"), "heads/")
		if strings.EqualFold(name, def) || gitMemo.originDefault(name) {
			problems = append(problems, problem{rulePushScope, fmt.Sprintf("the push deletes the default branch %s: leave that to the user", name)})
		}
	}
	if del || len(deleted) > 0 {
		// Any word the shell expands, the remote and the options included, can add the default branch's name.
		if i := slices.IndexFunc(args, func(a string) bool { return strings.ContainsAny(a, "$`*?[{~^") }); i >= 0 {
			problems = append(problems, problem{rulePushScope, fmt.Sprintf("the push deletes a branch and %s could stand for the default one: write out the remote and the branch names instead", args[i])})
		}
	}
	read := sources
	if pushes && !alone || len(sources) > maxPushedRefs || slices.Contains(rulesOf(problems), rulePushScope) {
		read = append(slices.Clone(sources), "--all")
	}
	// Read before the branches are checked, which can take the rest of the hook's time.
	secrets := carriedSecrets(root, read)
	if pushes {
		problems = append(problems, pushedProblems(dir, root, sources)...)
	}
	return append(problems, secrets...)
}

// maxPushedRefs bounds the sources besides HEAD one push may name, and pushBudget the time their scans may take:
// a PreToolUse hook that outlives its timeout lets the command run unchecked, so a slow check denies instead.
const maxPushedRefs = 20

var pushBudget = 3 * time.Second

// pushConfigProblems denies a push whose own command line or environment sets git config, which can change what
// it pushes (push.default, remote.<name>.push, push remotes) without the hook seeing it.
func pushConfigProblems(g gitInvocation, env map[string]string) []problem {
	set := len(g.config) > 0 || len(g.configEnv) > 0
	for key := range env {
		set = set || strings.HasPrefix(key, "GIT_CONFIG")
	}
	if !set {
		return nil
	}
	return []problem{{rulePushScope, "git push with git config set on its command line or in its environment can push branches the hook does not see: push named branches without -c, --config-env or GIT_CONFIG variables"}}
}

// defaultPushProblems denies a push without refspecs that would push more than the current branch:
// push.default=matching, or any remote's own push refspecs.
func defaultPushProblems(root string) []problem {
	mode, _ := gitOutput(root, "config", "--get", "push.default")
	// Any remote counts: remote.pushDefault, branch.<name>.pushRemote and branch.<name>.remote pick which one.
	specs, _ := gitOutput(root, "config", "--get-regexp", `^remote\..*\.push$`)
	if mode != "matching" && specs == "" {
		return nil
	}
	return []problem{{rulePushScope, "git push without a branch pushes what push.default or a remote's push refspecs name, which the hook cannot check in time: push named branches instead"}}
}

// pushedProblems checks each pushed source on its own commits, HEAD's own way when the source is HEAD's commit
// (the task base and fork point count there), and denies a source that names no commit.
func pushedProblems(dir, root string, sources []string) []problem {
	named := map[string]bool{}
	for _, src := range sources {
		if src != "HEAD" && src != "@" {
			named[src] = true
		}
	}
	if len(named) > maxPushedRefs {
		return []problem{{rulePushScope, fmt.Sprintf("git push names %d branches or tags, more than the hook can check in time: push named branches, at most %d per command", len(named), maxPushedRefs)}}
	}
	head, _ := gitOutput(root, "rev-parse", "HEAD")
	var problems []problem
	type scan struct{ src, ref string }
	var scans []scan
	seen := map[string]bool{}
	for _, src := range sources {
		if src == "@" {
			src = "HEAD"
		}
		sha, err := gitOutput(root, "rev-parse", "--verify", "--quiet", src+"^{commit}")
		if err != nil {
			problems = append(problems, problem{rulePushScope, fmt.Sprintf("git push names %s, which is no commit here: push named branches instead", src)})
			continue
		}
		if seen[sha] {
			continue
		}
		seen[sha] = true
		ref := src
		if sha == head {
			ref = "HEAD"
		}
		scans = append(scans, scan{src, ref})
	}
	results := make([]string, len(scans))
	var wg sync.WaitGroup
	for i, s := range scans {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i] = unverifiedProblem(dir, s.ref)
		}()
	}
	done := make(chan struct{})
	go func() { wg.Wait(); close(done) }()
	select {
	case <-done:
	case <-time.After(min(pushBudget, gitMemo.left())):
		return append(problems, problem{rulePushScope, "the push check did not finish in time, so its commits were not all checked: push fewer branches per command"})
	}
	for i, s := range scans {
		if p := results[i]; p != "" {
			if s.ref != "HEAD" {
				p = "pushing " + s.src + ": " + p
			}
			problems = append(problems, problem{ruleMergeUnverified, p})
		}
	}
	return problems
}

func forcePushProblem(def string) string {
	return fmt.Sprintf("the push force-pushes the default branch %s, which rewrites shared history: push to a feature branch instead, or leave it to the user", def)
}

// lookupLeft is what the hook call has left for asking gh, keeping enough to answer.
func lookupLeft() time.Duration { return gitMemo.left() - recheckTime/2 }

// prHead asks gh for a pull request's head commit, within the probe timeout and what the hook call has left, since
// a hook that outlives its own timeout lets the merge run unchecked.
var prHead = func(dir, target, repoFlag string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), min(probeTimeout, lookupLeft()))
	defer cancel()
	args := []string{"pr", "view", target, "--json", "headRefOid", "-q", ".headRefOid"}
	if repoFlag != "" {
		args = append(args, "-R", repoFlag)
	}
	cmd := exec.CommandContext(ctx, "gh", args...)
	cmd.Dir = dir
	// A child gh leaves behind keeps its output open past the timeout.
	cmd.WaitDelay = 100 * time.Millisecond
	out, err := cmd.Output()
	return strings.TrimSpace(string(out)), err
}

// ghMergeValueFlags are the gh pr merge options that take a value, and ghMergeValueLetters their short forms.
var ghMergeValueFlags = []string{"--body", "--body-file", "--subject", "--match-head-commit", "--author-email", "--repo"}

const ghMergeValueLetters = "bFtAR"

// ghMerge is what a gh pr merge names: its pull request and, when not the one gh finds itself, its repository.
type ghMerge struct {
	target, repo string
	// maybeRepo is a GH_REPO an earlier command set, which this one may not get: it may be unset or never exported.
	maybeRepo string
}

// computesRepo reports whether the shell works out the repository when the command runs.
func (m ghMerge) computesRepo() bool { return strings.ContainsAny(m.repo, "$`") }

const unreadRepo = "gh pr merge names its repository with a variable or a command substitution, which this check cannot read: write the repository itself, as in -R owner/name"

// parseGhMerge reads the words after gh as gh does, which takes an option anywhere, before pr and merge too, a value
// joined to its option or not, and several short options in one word. ok is false when they merge nothing.
func parseGhMerge(args []string, sc shellCommand) (m ghMerge, ok bool) {
	var words []string
	for i := 0; i < len(args); i++ {
		a, next := args[i], ""
		if i+1 < len(args) {
			next = args[i+1]
		}
		switch {
		case a == "--":
			words = append(words, args[i+1:]...)
			i = len(args)
		case a == "--help":
			return m, false
		case strings.HasPrefix(a, "--"):
			name, value, joined := strings.Cut(a, "=")
			if !joined && slices.Contains(ghMergeValueFlags, name) {
				value = next
				i++
			}
			if name == "--repo" {
				m.repo = value
			}
		case len(a) > 1 && a[0] == '-':
			for j := 1; j < len(a) && a[j] != '='; j++ {
				rest := a[j+1:]
				if strings.IndexByte(ghMergeValueLetters, a[j]) >= 0 {
					value := strings.TrimPrefix(rest, "=")
					if rest == "" {
						value = next
						i++
					}
					if a[j] == 'R' {
						m.repo = value
					}
					break
				}
				if a[j] == 'h' && !strings.HasPrefix(rest, "=") {
					return m, false
				}
			}
		default:
			words = append(words, a)
		}
	}
	if len(words) < 2 || words[0] != "pr" || words[1] != "merge" {
		return m, false
	}
	if len(words) > 2 {
		m.target = words[2]
	}
	if m.repo != "" {
		return m, true
	}
	if slices.ContainsFunc(sc.assigned, func(a string) bool { return strings.HasPrefix(a, "GH_REPO=") }) {
		m.repo = sc.env["GH_REPO"]
	} else {
		m.maybeRepo = sc.env["GH_REPO"]
	}
	return m, true
}

// mergedRef names what gh pr merge merges: the current branch without an argument, else the named local branch when
// no repository is named, else the head commit gh reports; a lookup that fails gives the problem that denies it.
func mergedRef(dir string, m ghMerge) (ref, unread string) {
	if m.computesRepo() {
		return "", unreadRepo
	}
	target := m.target
	root, err := gitOutput(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", ""
	}
	ref = "HEAD"
	if branch, _ := gitOutput(root, "rev-parse", "--abbrev-ref", "HEAD"); target != "" && (target != branch || m.repo != "" || m.maybeRepo != "") {
		if strings.ContainsAny(m.maybeRepo, "$`") {
			return "", unreadRepo
		}
		if m.maybeRepo != "" {
			return "", fmt.Sprintf("gh pr merge %s runs after GH_REPO was set to %s, and this check cannot tell whether gh gets it: add -R %s, or -R with the repository you mean", target, m.maybeRepo, m.maybeRepo)
		}
		ref = "refs/heads/" + target
		if _, err := gitOutput(root, "rev-parse", "--verify", "--quiet", ref); err != nil || m.repo != "" {
			short := lookupLeft() < probeTimeout
			oid, err := prHead(root, target, m.repo)
			if (err != nil || oid == "") && short {
				return "", fmt.Sprintf("gh pr merge %s names a pull request this check could not look up in the time left: run it as its own command, or check out the pull request's branch and run gh pr merge with no number", target)
			}
			if err != nil || oid == "" {
				return "", fmt.Sprintf("gh pr merge %s names a pull request this check could not look up: check out the pull request's branch, then run gh pr merge with no number", target)
			}
			if _, err := gitOutput(root, "cat-file", "-e", oid+"^{commit}"); err != nil {
				unread := fmt.Sprintf("gh pr merge %s: the pull request's head %s is not in this repository: run %s as its own command, since this check reads the whole command before any of it runs, then gh pr merge again; or check out the pull request's branch, then run gh pr merge with no number", target, oid, fetchCommand(root, target))
				if m.repo != "" {
					unread += fmt.Sprintf("; when origin is not %s, merge it from a clone of %s instead", m.repo, m.repo)
				}
				return "", unread
			}
			ref = oid
		}
	}
	return ref, ""
}

// fetchCommand names the fetch that brings a pull request's head, by number or URL, or its branch, along
// with the default branch, so the range the check reads is current.
func fetchCommand(root, target string) string {
	ref := target
	n := target
	if i := strings.LastIndex(target, "/pull/"); i >= 0 {
		n, _, _ = strings.Cut(target[i+len("/pull/"):], "/")
	}
	if _, err := strconv.Atoi(n); err == nil {
		ref = "pull/" + n + "/head"
	}
	return strings.Join(strings.Fields("git fetch origin "+taskdoc.DefaultBranch(root)+" "+ref), " ")
}

// cleanProblem denies a git clean that removes ignored files while .bushi/ exists: git ignores the task
// documents by design, so -x or -X would delete them.
func cleanProblem(dir string, args []string) string {
	ignored, dry := false, false
	for i := 0; i < len(args); i++ {
		switch a := args[i]; {
		case a == "--":
			i = len(args)
		case a == "--dry-run":
			dry = true
		case a == "-e" || a == "--exclude":
			if i+1 < len(args) && excludesBushi(args[i+1]) {
				return ""
			}
			i++
		case strings.HasPrefix(a, "--exclude="):
			if excludesBushi(strings.TrimPrefix(a, "--exclude=")) {
				return ""
			}
		case strings.HasPrefix(a, "-") && !strings.HasPrefix(a, "--"):
			flags, value, attached := strings.Cut(a[1:], "e")
			ignored = ignored || strings.ContainsAny(flags, "xX")
			dry = dry || strings.Contains(flags, "n")
			if attached && value == "" && i+1 < len(args) {
				i++
				value = args[i]
			}
			if attached && excludesBushi(value) {
				return ""
			}
		}
	}
	root, err := gitOutput(dir, "rev-parse", "--show-toplevel")
	if !ignored || dry || err != nil {
		return ""
	}
	if info, err := os.Stat(filepath.Join(root, ".bushi")); err != nil || !info.IsDir() {
		return ""
	}
	return "git clean -x/-X would delete .bushi/, the task documents git ignores by design: drop -x/-X, or add -e .bushi"
}

func excludesBushi(pattern string) bool {
	return strings.Trim(pattern, "/") == ".bushi"
}

func joinDir(dir, path string) string {
	if filepath.IsAbs(path) {
		return path
	}
	return filepath.Join(dir, path)
}

// gitValueOptions are the global git options that take the next word as their value.
var gitValueOptions = map[string]bool{"-C": true, "-c": true, "--git-dir": true, "--work-tree": true, "--namespace": true, "--config-env": true, "--exec-path": true}

// gitInvocation is a git command split into its global options and its subcommand.
type gitInvocation struct {
	sub  string
	args []string
	// dir is the directory -C leaves the command in.
	dir string
	// config holds the name=value of each -c, and configEnv the name=variable of each --config-env.
	config, configEnv []string
	// gitDir is --git-dir.
	gitDir bool
}

func parseGit(args []string, dir string) gitInvocation {
	g := gitInvocation{dir: dir}
	i := 0
	for ; i < len(args) && strings.HasPrefix(args[i], "-"); i++ {
		a := args[i]
		if v, ok := strings.CutPrefix(a, "--config-env="); ok {
			g.configEnv = append(g.configEnv, v)
		}
		g.gitDir = g.gitDir || a == "--git-dir" || strings.HasPrefix(a, "--git-dir=")
		if gitValueOptions[a] && i+1 < len(args) {
			switch a {
			case "-C":
				g.dir = joinDir(g.dir, args[i+1])
			case "-c":
				g.config = append(g.config, args[i+1])
			case "--config-env":
				g.configEnv = append(g.configEnv, args[i+1])
			}
			i++
		}
	}
	if i < len(args) {
		g.sub, g.args = args[i], args[i+1:]
	}
	return g
}

// gitSubcommand skips git's global options, returning the subcommand, its arguments and the directory -C
// leaves it in.
func gitSubcommand(args []string, dir string) (string, []string, string) {
	g := parseGit(args, dir)
	return g.sub, g.args, g.dir
}

// authorEmails lists what the command sets the author email to, through -c, --config-env, GIT_AUTHOR_EMAIL
// and GIT_CONFIG_KEY_n with its GIT_CONFIG_VALUE_n. A name or value the hook cannot read, as a missing
// GIT_CONFIG_VALUE_n or the variable --config-env names, is listed with a value it never accepts.
func authorEmails(g gitInvocation, env map[string]string) []emailOverride {
	var out []emailOverride
	for _, kv := range g.config {
		if name, value, _ := strings.Cut(kv, "="); authorEmailKey(name) {
			out = append(out, emailOverride{"-c " + name, value})
		}
	}
	for _, kv := range g.configEnv {
		if name, variable, _ := strings.Cut(kv, "="); authorEmailKey(name) {
			out = append(out, emailOverride{"--config-env " + name, "$" + variable})
		}
	}
	if value, ok := env["GIT_AUTHOR_EMAIL"]; ok {
		out = append(out, emailOverride{"GIT_AUTHOR_EMAIL", value})
	}
	for _, key := range slices.Sorted(maps.Keys(env)) {
		n, ok := strings.CutPrefix(key, "GIT_CONFIG_KEY_")
		if !ok || !authorEmailKey(env[key]) {
			continue
		}
		value, ok := env["GIT_CONFIG_VALUE_"+n]
		if !ok {
			value = "$GIT_CONFIG_VALUE_" + n
		}
		out = append(out, emailOverride{key + "=" + env[key], value})
	}
	return out
}

// authorEmailKey reports whether a git config name sets the author email; git reads names case-insensitively.
func authorEmailKey(name string) bool {
	name = strings.ToLower(name)
	return name == "user.email" || name == "author.email"
}

func changesIndex(sub string, args []string) bool {
	switch sub {
	case "add", "rm", "mv", "reset", "checkout", "switch", "merge", "cherry-pick", "revert", "pull", "rebase", "am":
		return true
	case "restore":
		return slices.Contains(args, "--staged") || slices.Contains(args, "-S")
	case "stash":
		return len(args) == 0 || slices.Contains([]string{"push", "save", "pop", "apply"}, args[0])
	case "apply":
		return slices.Contains(args, "--index") || slices.Contains(args, "--cached")
	}
	return false
}

func parseCommit(args []string, dir string, env map[string]string) (commitCall, bool) {
	g := parseGit(args, dir)
	if g.sub != "commit" {
		return commitCall{}, false
	}
	rest := g.args
	_, envGitDir := env["GIT_DIR"]
	c := commitCall{dir: g.dir, gitDir: g.gitDir || envGitDir, emails: authorEmails(g, env)}
	message, other := "", false
	var paragraphs []string
	setMessage := func(m string) {
		paragraphs = append(paragraphs, m)
		if message == "" {
			message, c.known = m, true
		}
	}
	for j := 0; j < len(rest); j++ {
		a := expandLongOption(rest[j])
		next := func() string {
			if j+1 < len(rest) {
				j++
				return rest[j]
			}
			return ""
		}
		switch {
		case a == "--":
			c.paths = append(c.paths, rest[j+1:]...)
			j = len(rest)
		case a == "--all":
			c.all = true
		case a == "--amend":
			c.amend = true
		case a == "--message":
			setMessage(next())
		case strings.HasPrefix(a, "--message="):
			setMessage(strings.TrimPrefix(a, "--message="))
		case a == "--reuse-message" || a == "--reedit-message":
			c.reuse = next()
			other = true
		case strings.HasPrefix(a, "--reuse-message=") || strings.HasPrefix(a, "--reedit-message="):
			_, c.reuse, _ = strings.Cut(a, "=")
			other = true
		case a == "--file" || a == "--fixup" || a == "--squash" || a == "--template":
			next()
			other = true
		case strings.HasPrefix(a, "--file=") || strings.HasPrefix(a, "--fixup=") || strings.HasPrefix(a, "--squash=") || strings.HasPrefix(a, "--template="):
			other = true
		case a == "--author":
			c.author = true
			next()
		case strings.HasPrefix(a, "--author="):
			c.author = true
		case a == "--trailer":
			c.riskTrailer = c.riskTrailer || riskTrailerOption(next())
		case strings.HasPrefix(a, "--trailer="):
			c.riskTrailer = c.riskTrailer || riskTrailerOption(strings.TrimPrefix(a, "--trailer="))
		case a == "--date" || a == "--cleanup" || a == "--pathspec-from-file":
			next()
		case strings.HasPrefix(a, "--"):
		case strings.HasPrefix(a, "-") && len(a) > 1:
			for k := 1; k < len(a); k++ {
				switch a[k] {
				case 'a':
					c.all = true
					continue
				case 'm':
					m := a[k+1:]
					if m == "" {
						m = next()
					}
					setMessage(m)
				case 'F', 'C', 'c', 't':
					v := a[k+1:]
					if v == "" {
						v = next()
					}
					if a[k] == 'C' || a[k] == 'c' {
						c.reuse = v
					}
					other = true
				default:
					continue
				}
				break
			}
		default:
			c.paths = append(c.paths, a)
		}
	}
	if other && message == "" {
		c.known = false
	}
	c.subject, c.known = subjectOf(message, c.known)
	if c.known && strings.ContainsAny(strings.Join(paragraphs[1:], ""), "$`") {
		c.known = false
	}
	c.message = strings.Join(paragraphs, "\n\n")
	return c, true
}

// commitLongOptions are the git commit options parseCommit reads, for expandLongOption.
var commitLongOptions = []string{"all", "amend", "author", "cleanup", "date", "file", "fixup", "message", "pathspec-from-file", "reedit-message", "reuse-message", "squash", "template", "trailer"}

// expandLongOption spells out an abbreviated long option, as git accepts any unique prefix (--auth for
// --author). A prefix git finds ambiguous fails in git, so matching it here only refuses a failing command.
func expandLongOption(a string) string {
	name, value, hasValue := strings.Cut(strings.TrimPrefix(a, "--"), "=")
	if !strings.HasPrefix(a, "--") || name == "" || slices.Contains(commitLongOptions, name) {
		return a
	}
	full := ""
	for _, o := range commitLongOptions {
		if strings.HasPrefix(o, name) {
			if full != "" {
				return a
			}
			full = o
		}
	}
	if full == "" {
		return a
	}
	if hasValue {
		return "--" + full + "=" + value
	}
	return "--" + full
}

// subjectOf is the first line of an -m message; a heredoc message, $(cat <<'EOF' ... EOF), starts on the
// line after the heredoc opener, and any other substitution or variable leaves it unknown.
func subjectOf(message string, known bool) (string, bool) {
	if !known {
		return "", false
	}
	if strings.HasPrefix(message, "$(cat <<") {
		lines := strings.Split(message, "\n")
		if len(lines) < 2 {
			return "", false
		}
		return strings.TrimSpace(lines[1]), true
	}
	if strings.ContainsAny(message, "$`") {
		return "", false
	}
	subject, _, _ := strings.Cut(message, "\n")
	return strings.TrimSpace(subject), true
}

// shellSegment is the words of one simple command and the targets of its output redirections.
type shellSegment struct {
	words  []string
	writes []string
	// background is true when a lone & ends the list the command belongs to, so it runs detached.
	background bool
}

// shellSegments splits a command into the words of each simple command, honouring quotes and
// backslashes; ;, &, |, newlines and comments end a command, heredoc bodies are dropped, and redirections
// are left out of the words, keeping the targets of those that write a file. An unquoted $( or backtick
// ends the command, and the words inside the substitution are commands of their own.
func shellSegments(command string) []shellSegment {
	return shellSegmentsIn(command, false)
}

// substitutionEnd returns the index of the rune that closes the command substitution opened at r[i], a $(
// or a backtick, or the last index when it never closes.
func substitutionEnd(r []rune, i int) int {
	if r[i] == '`' {
		for i++; i < len(r) && r[i] != '`'; i++ {
			if r[i] == '\\' {
				i++
			}
		}
		return min(i, len(r)-1)
	}
	depth := 0
	for ; i < len(r); i++ {
		switch r[i] {
		case '\\':
			i++
		case '\'', '"':
			quote := r[i]
			for i++; i < len(r) && r[i] != quote; i++ {
				if r[i] == '\\' && quote == '"' {
					i++
				}
			}
		case '(':
			depth++
		case ')':
			if depth--; depth == 0 {
				return i
			}
		}
	}
	return len(r) - 1
}

// shellSegmentsIn is shellSegments; with whole, an unquoted $(...) or backtick pair stays inside its word
// instead of ending the command.
func shellSegmentsIn(command string, whole bool) []shellSegment {
	var segments []shellSegment
	// listStart is where the segments of the and-or list being read begin: a lone & backgrounds all of them.
	// A compound command opened by a keyword is one command of its list, so groups keep the listStart of each
	// one still open and its closing keyword restores it.
	listStart := 0
	var groups []int
	var words, writes []string
	var word strings.Builder
	inWord, dropNext, writeNext := false, false, false
	type heredoc struct {
		delim string
		strip bool
	}
	var heredocs []heredoc
	endWord := func() {
		if inWord {
			if dropNext {
				if writeNext {
					writes = append(writes, word.String())
				}
				dropNext, writeNext = false, false
			} else {
				words = append(words, word.String())
			}
			word.Reset()
			inWord = false
		}
	}
	endSegment := func() {
		endWord()
	scan:
		for _, w := range words {
			switch w {
			case "{", "if", "while", "until", "for", "select", "case":
				groups = append(groups, listStart)
			case "}", "fi", "done", "esac":
				if n := len(groups); n > 0 {
					listStart, groups = groups[n-1], groups[:n-1]
				}
				break scan
			case "then", "do", "else", "elif", "!", "time":
			default:
				break scan
			}
		}
		if len(words) > 0 || len(writes) > 0 {
			segments = append(segments, shellSegment{words: words, writes: writes})
			words, writes = nil, nil
		}
	}
	r := []rune(command)
	peek := func(i int) rune {
		if i < len(r) {
			return r[i]
		}
		return 0
	}
	for i := 0; i < len(r); i++ {
		switch ch := r[i]; {
		case ch == '\'':
			inWord = true
			for i++; i < len(r) && r[i] != '\''; i++ {
				word.WriteRune(r[i])
			}
		case ch == '"':
			inWord = true
			for i++; i < len(r) && r[i] != '"'; i++ {
				if r[i] == '\\' && i+1 < len(r) && strings.ContainsRune("\"\\$`", r[i+1]) {
					i++
				}
				word.WriteRune(r[i])
			}
		case ch == '\\':
			if i+1 < len(r) && r[i+1] != '\n' {
				inWord = true
				word.WriteRune(r[i+1])
			}
			i++
		case whole && (ch == '`' || ch == '$' && peek(i+1) == '('):
			inWord = true
			end := substitutionEnd(r, i)
			word.WriteString(string(r[i : end+1]))
			i = end
		case ch == '#' && !inWord:
			for i < len(r) && r[i] != '\n' {
				i++
			}
			i--
		case ch == '<' && peek(i+1) == '<' && peek(i+2) != '<':
			endWord()
			i += 2
			strip := peek(i) == '-'
			if strip {
				i++
			}
			for peek(i) == ' ' || peek(i) == '\t' {
				i++
			}
			var delim strings.Builder
			for ; i < len(r) && !strings.ContainsRune(" \t\n;&|<>()", r[i]); i++ {
				if r[i] != '\'' && r[i] != '"' && r[i] != '\\' {
					delim.WriteRune(r[i])
				}
			}
			i--
			heredocs = append(heredocs, heredoc{delim.String(), strip})
		case ch == '>' || ch == '<' || ch == '&' && peek(i+1) == '>':
			if inWord && strings.Trim(word.String(), "0123456789") == "" {
				word.Reset()
				inWord = false
			}
			endWord()
			op := string(ch)
			for strings.ContainsRune("<>&|", peek(i+1)) {
				i++
				op += string(r[i])
			}
			// >&2 duplicates a descriptor; &> and >| write a file.
			dropNext, writeNext = true, strings.Contains(op, ">") && !strings.HasSuffix(op, "&")
		case ch == '\n':
			endSegment()
			listStart = len(segments)
			for _, h := range heredocs {
				for i+1 < len(r) {
					end := i + 1
					for end < len(r) && r[end] != '\n' {
						end++
					}
					line := string(r[i+1 : end])
					i = end
					if h.strip {
						line = strings.TrimLeft(line, "\t")
					}
					if line == h.delim {
						break
					}
				}
			}
			heredocs = nil
		case ch == ';' || ch == '&' || ch == '|' || ch == '(' || ch == ')':
			endSegment()
			switch {
			case ch == ';':
				listStart = len(segments)
			case ch == '&' && peek(i+1) != '&' && (i == 0 || r[i-1] != '&' && r[i-1] != '|'):
				for j := listStart; j < len(segments); j++ {
					segments[j].background = true
				}
				listStart = len(segments)
			}
		case ch == ' ' || ch == '\t':
			endWord()
		default:
			inWord = true
			word.WriteRune(ch)
		}
	}
	endSegment()
	return segments
}

// riskLineProblem refuses a Risk line in a new commit's message, from -m or --trailer.
const riskLineProblem = `the commit message carries a Risk line (a "Risk:" line or --trailer "Risk: ..."), which every reader of the history sees: drop it and declare the risk with one plain echo of literal text in the same Bash command instead, echo "Risk: none" or echo "Risk: item N (reason)", for example echo "Risk: none" && git commit -m "feat: x"`

// riskTrailerOption reports whether a --trailer value adds a Risk trailer; git takes "key: value" and "key=value".
func riskTrailerOption(v string) bool {
	i := strings.IndexAny(v, ":=")
	return i >= 0 && strings.EqualFold(strings.TrimSpace(v[:i]), "risk")
}

// trailerProblem names the fix for a commit without a risk declaration, or whose declarations together omit an
// item risk.Classify raises on the committed files. A landed commit is declared again by an amend, whose echo
// replaces what the commit declared, so its fix repeats the declared items.
func trailerProblem(files []string, declared []int, found, landed bool) string {
	if !found && landed {
		return `it has no risk declaration: declare it with echo "Risk: ..." && git commit --amend --no-edit, writing "Risk: none" or "Risk: item N (reason)" for the high-risk items it touches`
	}
	if !found {
		return `the commit has no risk declaration: run it with one plain echo of literal text in the same Bash command, echo "Risk: none" or echo "Risk: item N (reason)", in English whatever the reply's language (a translated line or a code such as [R2] is not one), naming the high-risk items the commit touches, for example echo "Risk: none" && git commit -m "feat: x"; before writing "Risk: none", check whether the diff changes code that existing behavior the request did not mention also uses (shared options, parsers, helpers): that is item 3`
	}
	raised := risk.Classify(files)
	missing := risk.Missing(raised, declared)
	if len(missing) == 0 {
		return ""
	}
	byItem := map[int][]string{}
	for _, f := range raised {
		if slices.Contains(missing, f.Item) {
			byItem[f.Item] = append(byItem[f.Item], f.Class+": "+f.Path)
		}
	}
	var echoes []string
	if landed && len(declared) > 0 {
		echoes = append(echoes, echoOf(declared))
	}
	for _, item := range missing {
		echoes = append(echoes, fmt.Sprintf(`echo "Risk: item %d (%s)"`, item, strings.Join(byItem[item], ", ")))
	}
	if landed {
		return "the risk declaration omits items the committed paths raise; declare them with the items it already declares: " + strings.Join(echoes, " && ") + " && git commit --amend --no-edit"
	}
	return "the risk declaration omits items the committed paths raise; declare them in the same command: " + strings.Join(echoes, "; ")
}

// echoOf is the echo line that declares items, those a marker can name: "Risk: none" when there are none.
func echoOf(items []int) string {
	var words []string
	for _, i := range mergeItems(items, nil) {
		if i >= 1 && i <= 6 {
			words = append(words, strconv.Itoa(i))
		}
	}
	if len(words) == 0 {
		return `echo "Risk: none"`
	}
	return fmt.Sprintf(`echo "Risk: item %s"`, strings.Join(words, ", "))
}

// pushesIn reports whether a Bash command runs a git push.
func pushesIn(command, cwd string) bool {
	return slices.ContainsFunc(shellCommands(command, cwd), func(sc shellCommand) bool {
		words := sc.words
		if len(words) == 0 || path.Base(words[0]) != "git" {
			return false
		}
		sub, _, _ := gitSubcommand(words[1:], sc.dir)
		return sub == "push"
	})
}
