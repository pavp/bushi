package claude

import (
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/pavp/bushi/internal/agents"
	"github.com/pavp/bushi/internal/config"
	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/risk"
	"github.com/pavp/bushi/internal/sessionstate"
	"github.com/pavp/bushi/internal/taskdoc"
	"github.com/pavp/bushi/internal/zones"
)

// OnStop checks the finished work in the main thread and tells the user a context zone the answer crossed,
// which no tool batch reads; the model gets it with the next prompt, because Stop additionalContext would
// make Claude reply once more.
func OnStop(input agents.Event) (agents.Decision, error) {
	defer begin(input)()
	if input.AgentType != "" {
		return agents.Decision{}, nil
	}
	d, err := checkWork(input)
	if err != nil {
		return agents.Decision{}, err
	}
	// An unreadable transcript stays silent here: AfterBatch reports it.
	if use, err := readZone(input, "stop"); err == nil && use.zone.AtLeast(zones.High) {
		d.UserMessage = joinNotices(d.UserMessage, zoneMessage(zones.TellUser(input.StateDir, input.SessionID)))
	}
	return d, nil
}

// checkWork settles the pending risk declarations of the worktree, warning when that fails, then checks the final message's Risk line, with the declarations (echo or Risk trailer) of the branch's commits for committed
// work, when the work changed since the last check. It blocks when the changed paths raise an item nobody declares, and once
// when the high-risk work-unit commits since the last passing bushi-verifier verdict reach the bound, unless
// a bushi-verifier started on HEAD still runs in the background. Both read only the session's own work. It also blocks once per session when a
// finished substack waits for the user's answer, deliver now or later; a missing declaration only tells the user,
// because Stop additionalContext would make Claude reply once more. Pending background tasks never skip the Risk line,
// since most delegated turns end with one; the other two blocks wait for them as workPending says.
func checkWork(input agents.Event) (agents.Decision, error) {
	if !inRepository(input.Cwd) {
		return checkFolderWork(input)
	}
	root, err := gitOutput(input.Cwd, "rev-parse", "--show-toplevel")
	if err != nil {
		return agents.Decision{}, nil
	}
	warning := settleWarning(root)
	// A Risk line that comes in a later reply, or in the one Stop asked for, still declares the commits.
	declareReply([]string{root}, input)
	if input.StopActive {
		return agents.Decision{}, nil
	}
	block, notice, err := riskLine(root, input)
	if err != nil {
		return agents.Decision{}, err
	}
	var problems []problem
	if block != "" {
		problems = append(problems, problem{ruleStopRisk, block})
	}
	reminders, waiting, told, _ := remindersOf(root, input)
	problems, notices := byLevel(input.StateDir, append(problems, reminders...))
	told = joinNotices(told, notify(input, "stop", notices))
	if len(problems) > 0 {
		return deny(input, "stop", rulesOf(problems), agents.Decision{Block: true, BlockReason: limit(joinProblems(problems, "\n")), UserMessage: joinNotices(warning, waiting, told)})
	}
	if msg := joinNotices(warning, notice, waiting, told); msg != "" {
		return agents.Decision{UserMessage: msg}, nil
	}
	return agents.Decision{}, nil
}

// remindersOf is what waits in root besides the Risk line: a due verifier and a finished substack for the model, and
// for the user a waiting plan and a run of blocked verdicts. While the session waits for its own work those for the
// model are left, unspent, for the turn the end of that work starts; held says a due verifier is.
func remindersOf(root string, input agents.Event) (problems []problem, waiting, blocked string, held bool) {
	pending := workPending(root, input)
	reason, held := verifierReason(root, input, pending)
	if reason != "" {
		problems = append(problems, problem{ruleStopVerifier, reason})
	}
	if !pending {
		// A broken gate state must not cost the blocks already built.
		ask, err := substackAsk(root, input.StateDir, input.SessionID)
		if err != nil {
			logGate("stop", err)
		}
		if ask != "" {
			problems = append(problems, problem{ruleStopSubstack, stamp("%s", ask)})
		}
	}
	waiting, err := planNotice(root, input)
	if err != nil {
		logGate("stop", err)
	}
	return problems, waiting, blockedNotice(root), held
}

// checkFolderWork is checkWork for a session in no repository: it checks each one the session worked in, throwaway ones
// aside, and names it in every message. The reply's Risk line answers for all of them, since which one an item is
// about shows only in them all. Checking them all could outlast the hook, so it takes the first ones of sortForStop, and
// one it does not reach stays in the queue for the next turn. What cannot be read of one repository does not cost the
// others their check.
func checkFolderWork(input agents.Event) (agents.Decision, error) {
	roots := slices.DeleteFunc(sessionRoots(input), throwaway)
	told := make([]string, len(roots))
	eachRoot(roots, func(i int, root string) { told[i] = settleWarning(root) })
	declareReply(roots, input)
	if input.StopActive {
		return agents.Decision{}, nil
	}
	sortForStop(roots, input)
	roots = roots[:min(len(roots), folderReposChecked)]
	var problems []problem
	var held []string
	for i, root := range roots {
		if i > 0 && gitMemo.left() < recheckTime {
			roots = roots[:i]
			break
		}
		gitMemo.askAgain()
		block, notice, err := riskLine(root, input)
		if err != nil {
			logGate("stop", err)
		}
		if block != "" {
			problems = append(problems, problem{ruleStopRisk, placed(root, block)})
		}
		reminders, waiting, blocked, waits := remindersOf(root, input)
		for _, p := range reminders {
			problems = append(problems, problem{p.rule, placed(root, p.text)})
		}
		told = append(told, placed(root, notice), placed(root, waiting), placed(root, blocked))
		if file, ok := verifierFile(root); waits || ok && verifierRunning(root, loadVerifier(file), input) {
			held = append(held, root)
		}
	}
	leaveQueue(input.StateDir, input.SessionID, roots, held)
	// Each was recorded as told, so none may fall past the limit of the joined text.
	for i, p := range problems {
		if share := fieldLimit/len(problems) - 100; len(p.text) > share {
			problems[i].text = strings.ToValidUTF8(p.text[:share], "") + "\n... (more in this repository, not shown)"
		}
	}
	problems, notices := byLevel(input.StateDir, problems)
	msg := joinNotices(append(told, notify(input, "stop", notices))...)
	if len(problems) > 0 {
		return deny(input, "stop", rulesOf(problems), agents.Decision{Block: true, BlockReason: limit(joinProblems(problems, "\n")), UserMessage: msg})
	}
	return agents.Decision{UserMessage: msg}, nil
}

// folderReposChecked bounds the repositories one Stop checks, at up to a second each.
const folderReposChecked = 5

// sortForStop puts roots, the one worked in last first, in the order Stop takes them: those in the queue, those held for
// a verifier or for the session's own work, then the others.
func sortForStop(roots []string, input agents.Event) {
	queue, held := sessionLines(input.StateDir, sessionQueue, input.SessionID), sessionLines(input.StateDir, sessionHeld, input.SessionID)
	rank := func(root string) int {
		switch {
		case slices.Contains(queue, root):
			return 0
		case slices.Contains(held, root):
			return 1
		}
		return 2
	}
	slices.SortStableFunc(roots, func(a, b string) int { return rank(a) - rank(b) })
}

// placed is a stamped message with the repository it is about named first.
func placed(root, msg string) string {
	return strings.Replace(msg, stamp(""), stamp("in %s, ", root), 1)
}

func joinNotices(notices ...string) string {
	return strings.Join(slices.DeleteFunc(notices, func(s string) bool { return s == "" }), "\n")
}

// blockedNotice tells the user, once per new blocked verdict, that the branch's bushi-verifier verdicts since
// its last pass are two or more blocked ones, naming the blockers of the last; it never blocks, since the
// correction is the model's to run until the launch guard hands the next recheck to the user. A verdict
// recorded before verdicts had a time is never told.
func blockedNotice(root string) string {
	file, ok := verifierFile(root)
	if !ok {
		return ""
	}
	defer lockState(file)()
	st := loadVerifier(file)
	branch, _ := gitOutput(root, "rev-parse", "--abbrev-ref", "HEAD")
	run := blockedRun(st, branch)
	if len(run) < 2 {
		return ""
	}
	last := run[len(run)-1]
	if last.At.IsZero() || st.Told[branch].Equal(last.At) {
		return ""
	}
	if st.Told == nil {
		st.Told = map[string]time.Time{}
	}
	st.Told[branch] = last.At
	saveVerifier(file, st)
	next := fmt.Sprintf("at %d in a row the agent rethinks the cause instead of patching", verifierRethink)
	switch {
	case len(run) >= verifierRechecks:
		next = "the next recheck on it waits for your reply on how to go on"
	case len(run) >= verifierRethink:
		next = fmt.Sprintf("the agent rethinks the cause instead of patching, and at %d in a row the next recheck waits for your reply", verifierRechecks)
	}
	blockers := "- the report named none Bushi could read; ask for its blocking findings\n"
	if len(last.Blockers) > 0 {
		blockers = "- " + strings.Join(last.Blockers, "\n- ") + "\n"
	}
	return stamp("the bushi-verifier blocked %d times in a row on %s since its last pass; %s. Open blockers:\n%s", len(run), branch, next, strings.TrimSuffix(blockers, "\n"))
}

// planNotice tells the user, once per session and plan fingerprint, that the current branch's plan waits for
// their approval, since the gate's refusal reaches only the model and only at its next edit; Stop never blocks
// for it, so a plan the reply already asked about is not asked again.
func planNotice(root string, input agents.Event) (string, error) {
	dir, session := input.StateDir, input.SessionID
	file, found := planGateFile(root)
	if optedOut(dir, config.OptOutPlanGate) || !found {
		return "", nil
	}
	st, err := loadPlanGate(file)
	if err != nil {
		return "", err
	}
	doc, _, _ := resolvePlan(root, st)
	if doc == "" {
		return "", nil
	}
	src, err := os.ReadFile(doc)
	if err != nil {
		return "", err
	}
	prev, known, _ := planState(st, doc, src)
	if !known {
		return "", nil
	}
	a, keep := settle(prev, known, src)
	if !keep || !planWaiting(a, src) {
		return "", nil
	}
	if dir == "" {
		return "", errNoStateDir
	}
	told := doc + " " + a.Fingerprint
	if !inRepository(input.Cwd) {
		// Several plans may wait, so each keeps its own line.
		if !addSessionLines(dir, sessionReminded, session, "plan "+told) {
			return "", nil
		}
	} else if prev, _, err := sessionstate.Get(dir, "plan", session); err != nil || prev == told {
		return "", err
	} else if err := sessionstate.Put(dir, "plan", session, told, time.Now()); err != nil {
		return "", err
	}
	name, err := filepath.Rel(root, doc)
	if err != nil {
		name = doc
	}
	return stamp("the plan in %s waits for your approval: reply to approve it, or type \"bushi skip plan\" to go ahead without approving it.", name), nil
}

// riskLine returns the block reason for raised items nobody declares, or the notice when nothing declares the
// work, when the work changed since the last check, each item once per session. It reads only what the session itself
// committed or edited (see sessionwork.go). A commit's declaration declares committed work only, so
// uncommitted paths answer to the reply's Risk line alone.
func riskLine(root string, input agents.Event) (block, notice string, err error) {
	base := taskBase(root)
	changed, err := workChanged(root, base, input)
	if err != nil || !changed {
		return "", "", err
	}
	block, notice, told, err := undeclaredRisk(root, base, input)
	if block != "" {
		other, cure := askOrigin(root)
		if other {
			block, notice, told, err = undeclaredRisk(root, taskBase(root), input)
		} else {
			block += cure
		}
	}
	// Only the answer given counts as told: one judged under an outdated default branch was never shown.
	if len(told) > 0 && !addSessionLines(input.StateDir, sessionReminded, input.SessionID, told...) {
		return "", "", err
	}
	return block, notice, err
}

// ownPaths keeps of paths, uncommitted ones of root, those the session itself changed.
func ownPaths(root string, paths []string, input agents.Event) []string {
	mine := ownChange(input)
	return slices.DeleteFunc(paths, func(p string) bool { return !mine(filepath.Join(root, unquoted(p))) })
}

// workPending says whether the session's turn ended to wait for its own work, whose end starts another turn: a
// subagent or a workflow, or a command while changes of the session in root are uncommitted, as a test run before a
// commit. A command alone does not count, since a server left running never ends.
func workPending(root string, input agents.Event) bool {
	runs := func(types ...string) bool {
		return slices.ContainsFunc(input.BackgroundTasks, func(t agents.BackgroundTask) bool { return slices.Contains(types, t.Type) })
	}
	if runs(agents.TaskSubagent, agents.TaskWorkflow) {
		return true
	}
	if !runs(agents.TaskShell) {
		return false
	}
	paths, err := risk.ChangedPaths(root, headOrEmpty(root))
	return err == nil && len(ownPaths(root, paths, input)) > 0
}

// undeclaredRisk is riskLine's answer for the work since base, whether or not it changed, with the lines that record
// it as told.
func undeclaredRisk(root, base string, input agents.Event) (block, notice string, told []string, err error) {
	head := headOrEmpty(root)
	uncommitted, err := risk.ChangedPaths(root, head)
	if err != nil {
		return "", "", nil, err
	}
	uncommitted = ownPaths(root, uncommitted, input)
	replyItems, replyFound := risk.Declared(input.LastMessage)
	own := sessionLines(input.StateDir, sessionCommits, input.SessionID)
	var committed []string
	if head == "HEAD" {
		// A merge is read with --cc, which also lists a file both sides changed cleanly (mergePaths reads less).
		args := slices.DeleteFunc(ownCommits(root, base, "HEAD"), func(arg string) bool { return arg == "--no-merges" })
		out, err := gitOutput(root, append([]string{"log", "--name-only", "--format=%x00%ae %at", "--cc"}, args...)...)
		if err != nil {
			return "", "", nil, err
		}
		for _, commit := range strings.Split(out, "\x00")[1:] {
			key, files, _ := strings.Cut(commit, "\n")
			for _, p := range strings.Fields(files) {
				if slices.Contains(own, key) && !slices.Contains(committed, p) {
					committed = append(committed, p)
				}
			}
		}
	}
	if len(uncommitted) == 0 && len(committed) == 0 {
		return "", "", nil, nil
	}
	trailerItems, trailerFound := branchDeclarations(root, base, loadStored(root))
	reminded := sessionLines(input.StateDir, sessionReminded, input.SessionID)
	key := "risk "
	if !inRepository(input.Cwd) {
		key += root + " "
	}
	remind := func(items ...int) bool {
		fresh := false
		for _, item := range items {
			if line := fmt.Sprint(key, item); !slices.Contains(reminded, line) {
				told, fresh = append(told, line), true
			}
		}
		reminded = append(reminded, told...)
		return fresh
	}
	var reasons []string
	if raised := risk.Classify(uncommitted); len(risk.Missing(raised, replyItems)) > 0 && remind(risk.Missing(raised, replyItems)...) {
		reasons = append(reasons, missingReason("the uncommitted paths raise high-risk items the Risk line omits", raised, risk.Missing(raised, replyItems)))
	}
	declared := append(slices.Clone(replyItems), trailerItems...)
	if raised := risk.Classify(committed); len(risk.Missing(raised, declared)) > 0 && remind(risk.Missing(raised, declared)...) {
		reasons = append(reasons, missingReason("the branch's commits raise high-risk items neither the Risk line nor their declarations (echo or Risk trailer) name", raised, risk.Missing(raised, declared)))
	}
	switch {
	case len(reasons) > 0:
		return limit(stamp("%s", strings.Join(reasons, ""))), "", told, nil
	case replyFound || len(risk.Classify(append(uncommitted, committed...))) > 0:
		return "", "", nil, nil
	case len(uncommitted) > 0 && remind(0):
		return "", stamp("the branch has %d uncommitted paths; none raises a high-risk item, and the reply has no Risk line.", len(uncommitted)), told, nil
	case len(uncommitted) == 0 && !trailerFound && remind(0):
		return "", stamp("the branch changed %d paths since %s; the path check raised no high-risk item, and there is no Risk line in the reply nor a risk declaration on the branch's commits.", len(committed), base), told, nil
	}
	return "", "", nil, nil
}

// branchDeclarations returns the items the branch's own commits since base (see ownCommits) declare, by their
// Risk trailers or by the echo declarations stored for them, and whether any commit has one.
func branchDeclarations(root, base string, stored storedRisk) ([]int, bool) {
	out, err := gitOutput(root, append([]string{"log", "--format=%H%x1f%ae%x1f%at%x1f%B%x00"}, ownCommits(root, base, "HEAD")...)...)
	if err != nil {
		return nil, false
	}
	var items []int
	found := false
	for _, entry := range strings.Split(out, "\x00") {
		sha, rest, _ := strings.Cut(strings.TrimLeft(entry, "\n"), "\x1f")
		email, rest, _ := strings.Cut(rest, "\x1f")
		at, message, _ := strings.Cut(rest, "\x1f")
		if declared, ok := risk.Trailer(message); ok {
			items, found = append(items, declared...), true
		}
		when, _ := strconv.ParseInt(at, 10, 64)
		if declared, ok := stored.of(sha, email, when); ok {
			items, found = append(items, declared...), true
		}
	}
	return items, found
}

// ownCommits are the git log arguments for the commits in from..to that the default branch does not hold.
// It walks every parent, not the first only, because a chain tracker holds its slices' commits only through merges.
func ownCommits(root, from, to string) []string {
	args := []string{"--no-merges", from + ".." + to}
	def := taskdoc.DefaultBranch(root)
	for _, ref := range []string{"refs/heads/" + def, "refs/remotes/origin/" + def} {
		if _, err := gitOutput(root, "rev-parse", "--verify", "--quiet", ref); err == nil {
			args = append(args, "^"+ref)
		}
	}
	return args
}

// substackAsk returns the request to ask the user about the finished substack that waits for their answer,
// once per session and substack, however often other substacks are asked in between: the plan gate refuses the next action until the answer, and asking here
// brings the question into the turn that finished it, the last substack included, which the gate never refuses.
func substackAsk(root, dir, session string) (string, error) {
	doc, sub, waits, err := waitingSubstack(root, dir)
	if err != nil || !waits {
		return "", err
	}
	if told, err := substackTold(dir, session, doc, sub); err != nil || told {
		return "", err
	}
	return fmt.Sprintf("Substack %s is finished: run its evidence pass, then ask the user in one line whether to deliver it now or later, and stop.", sub), nil
}

// substackTold records in session that the user is asked about substack sub of doc and reports whether
// they already were; Stop and the plan gate share the record, so neither asks again what the other asked.
func substackTold(dir, session, doc string, sub taskdoc.Substack) (bool, error) {
	if dir == "" {
		return false, errNoStateDir
	}
	told := doc + " " + sub.String()
	prev, _, err := sessionstate.Get(dir, "substack", session)
	if err != nil {
		return false, err
	}
	if slices.Contains(strings.Split(prev, "\n"), told) {
		return true, nil
	}
	if prev != "" {
		told = prev + "\n" + told
	}
	return false, sessionstate.Put(dir, "substack", session, told, time.Now())
}

// workChanged stores the work's fingerprint and reports whether it differs from the stored one; a
// session with none stored (no SessionStart seed) records it and stays silent. A session in no repository keeps one
// for each it worked in, and its first one counts as a change, since no SessionStart could seed it.
func workChanged(root, base string, input agents.Event) (bool, error) {
	dir, session := input.StateDir, input.SessionID
	if dir == "" {
		return false, errNoStateDir
	}
	fp, err := risk.Fingerprint(root, base)
	if err != nil {
		return false, err
	}
	if !inRepository(input.Cwd) {
		lines := sessionLines(dir, sessionPrints, session)
		if slices.Contains(lines, root+"\t"+fp) {
			return false, nil
		}
		lines = slices.DeleteFunc(lines, func(l string) bool { return l == "" || strings.HasPrefix(l, root+"\t") })
		return true, sessionstate.Put(dir, sessionPrints, session, strings.Join(append(lines, root+"\t"+fp), "\n"), time.Now())
	}
	prev, ok, err := sessionstate.Get(dir, "stop", session)
	if err != nil || prev == fp {
		return false, err
	}
	return ok, sessionstate.Put(dir, "stop", session, fp, time.Now())
}

// taskBase is the base-commit of the task document root's branch resolves to, else the merge-base with the
// default branch.
func taskBase(root string) string {
	branch, _ := gitOutput(root, "rev-parse", "--abbrev-ref", "HEAD")
	base := risk.Base(root, branchDocuments(root, branch)...)
	if fork := heldFork(root, branch); fork != "" && isAncestor(root, base, fork) {
		return fork
	}
	return base
}

// heldFork returns the commit branch was created at when its reflog still records that creation from a
// local branch and another worktree's checked-out branch, created before that commit and not stacked on this
// one, holds it: the commit was made on that branch, so the commits up to it are its own and this branch does
// not answer for them. Without those records it returns "", so a branch never loses commits it cannot prove
// another one owns.
func heldFork(root, branch string) string {
	tip, err := gitOutput(root, "rev-parse", "--verify", "--quiet", "refs/heads/"+branch)
	if err != nil {
		return ""
	}
	fork, source := createdAt(root, branch)
	if fork == "" || strings.HasPrefix(source, "refs/remotes/") || remoteRef(root, source) || !isAncestor(root, fork, tip) {
		return ""
	}
	list, _ := gitOutput(root, "worktree", "list", "--porcelain")
	for _, entry := range strings.Split(list, "\n\n") {
		var head, other string
		for _, line := range strings.Split(entry, "\n") {
			if s, ok := strings.CutPrefix(line, "HEAD "); ok {
				head = s
			} else if s, ok := strings.CutPrefix(line, "branch refs/heads/"); ok {
				other = s
			} else if strings.HasPrefix(line, "prunable") {
				other = ""
				break
			}
		}
		if other == "" || other == branch || head == tip || isAncestor(root, tip, head) || !isAncestor(root, fork, head) {
			continue
		}
		if start, _ := createdAt(root, other); start != "" && start != fork && isAncestor(root, start, fork) {
			return fork
		}
	}
	return ""
}

// createdAt returns the commit branch was created at and what it was created from, as its oldest reflog entry
// records them, or "" once that entry expired.
func createdAt(root, branch string) (sha, source string) {
	out, _ := gitOutput(root, "reflog", "show", "--format=%H%x09%gs", "refs/heads/"+branch, "--")
	entries := strings.Split(strings.TrimSpace(out), "\n")
	sha, subject, _ := strings.Cut(entries[len(entries)-1], "\t")
	if source, ok := strings.CutPrefix(subject, "branch: Created from "); ok {
		return sha, source
	}
	return "", ""
}

// remoteRef reports whether name starts with one of root's remotes, as origin/feat does.
func remoteRef(root, name string) bool {
	remotes, _ := gitOutput(root, "remote")
	return slices.ContainsFunc(strings.Fields(remotes), func(r string) bool { return strings.HasPrefix(name, r+"/") })
}

func seedFingerprint(root, dir, session string, docs []string) {
	if dir == "" {
		return
	}
	if fp, err := risk.Fingerprint(root, risk.Base(root, docs...)); err == nil {
		_ = sessionstate.Put(dir, "stop", session, fp, time.Now())
	}
}

func missingReason(header string, raised []risk.Finding, missing []int) string {
	byItem := map[int][]string{}
	for _, f := range raised {
		if slices.Contains(missing, f.Item) {
			byItem[f.Item] = append(byItem[f.Item], f.Class+": "+f.Path)
		}
	}
	var b strings.Builder
	b.WriteString(header + "; add them to the Risk line before finishing, in the user's language, each item's short name translated beside its code:\n")
	for _, item := range slices.Sorted(maps.Keys(byItem)) {
		fmt.Fprintf(&b, "Risk: %s [R%d] (%s)\n", content.RiskName(item), item, strings.Join(byItem[item], ", "))
	}
	return b.String()
}
