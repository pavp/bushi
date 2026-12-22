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
)

// OnStop settles the pending risk declarations of the worktree, warning when that fails, then checks the final message's Risk line, with the declarations (echo or Risk trailer) of the branch's commits for committed
// work, when the work changed since the last check. It blocks when the changed paths raise an item nobody declares, and once
// when the high-risk work-unit commits since the last passing bushi-verifier verdict reach the bound, unless
// a bushi-verifier started on HEAD still runs in the background. It also blocks once per session when a
// finished substack waits for the user's answer, deliver now or later; a missing declaration only tells the user,
// because Stop additionalContext would make Claude reply once more. Pending background tasks skip nothing,
// since most delegated turns end with one. A runtime that cannot launch a bushi-verifier is not asked for one:
// the user is told of the unverified commits once per session.
func OnStop(input agents.Event) (agents.Decision, error) {
	defer begin(input)()
	if input.StopActive || input.AgentType != "" {
		return agents.Decision{}, nil
	}
	root, err := gitOutput(input.Cwd, "rev-parse", "--show-toplevel")
	if err != nil {
		return agents.Decision{}, nil
	}
	warning := settleWarning(root)
	block, notice, checked, err := riskLine(root, input)
	if err != nil {
		return agents.Decision{}, err
	}
	var rules []rule
	if block != "" {
		rules = append(rules, ruleStopRisk)
	}
	// A broken gate state must not cost the block already built above.
	ask, asked, err := substackAsk(root, input.StateDir, input.SessionID)
	if err != nil {
		logGate("stop", err)
	}
	waiting, toldPlan, err := planNotice(root, input.StateDir, input.SessionID)
	if err != nil {
		logGate("stop", err)
	}
	verifies := hostOf(input).NoVerifier == ""
	var unchecked, told string
	var toldUnchecked onceRecord
	if !verifies {
		if unchecked, toldUnchecked, err = uncheckedNotice(root, input); err != nil {
			logGate("stop", err)
		}
	}
	if err := checked.save(input); err != nil {
		return agents.Decision{}, err
	}
	ask, waiting, unchecked = asked.keep(input, ask), toldPlan.keep(input, waiting), toldUnchecked.keep(input, unchecked)
	if verifies {
		if v := verifierReason(root, len(input.BackgroundTasks) > 0); v != "" {
			block = strings.TrimPrefix(block+"\n"+v, "\n")
			rules = append(rules, ruleStopVerifier)
		}
		told = blockedNotice(root)
	}
	if ask != "" {
		block = strings.TrimPrefix(block+"\n"+stamp("%s", ask), "\n")
		rules = append(rules, ruleStopSubstack)
	}
	if block != "" {
		return deny(input, "stop", rules, agents.Decision{Block: true, BlockReason: limit(block), UserMessage: joinNotices(warning, waiting, unchecked, told)})
	}
	if msg := joinNotices(warning, notice, waiting, unchecked, told); msg != "" {
		return agents.Decision{UserMessage: msg}, nil
	}
	return agents.Decision{}, nil
}

// onceRecord is what a session remembers so that a check or a notice comes once; the zero value records nothing.
// OnStop saves the records after its slow reads: a hook killed at its timeout has answered nothing, so it must
// not use them up.
type onceRecord struct{ kind, value string }

func (r onceRecord) save(input agents.Event) error {
	if r.kind == "" {
		return nil
	}
	return sessionstate.Put(input.StateDir, r.kind, input.SessionID, r.value, time.Now())
}

// keep returns text once r is saved, or nothing when it cannot be, since text would then come at every stop.
func (r onceRecord) keep(input agents.Event, text string) string {
	if err := r.save(input); err != nil {
		logGate("stop", err)
		return ""
	}
	return text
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
	next := "one more blocked recheck hands the next bushi-verifier launch to you"
	if len(run) >= verifierRechecks {
		next = "the next bushi-verifier launch on it waits for your reply on how to go on"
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
func planNotice(root, dir, session string) (notice string, record onceRecord, err error) {
	file, found := planGateFile(root)
	if optedOut(dir, config.OptOutPlanGate) || !found {
		return "", onceRecord{}, nil
	}
	st, err := loadPlanGate(file)
	if err != nil {
		return "", onceRecord{}, err
	}
	doc, _, _ := resolvePlan(root, st)
	if doc == "" {
		return "", onceRecord{}, nil
	}
	src, err := os.ReadFile(doc)
	if err != nil {
		return "", onceRecord{}, err
	}
	prev, known, _ := planState(st, doc, src)
	if !known {
		return "", onceRecord{}, nil
	}
	a, keep := settle(prev, known, src)
	if !keep || a.Approved || a.Skip == a.Fingerprint || finished(src) && a.Delivery == "" || oneSliceUnapproved(a, src) {
		return "", onceRecord{}, nil
	}
	if dir == "" {
		return "", onceRecord{}, errNoStateDir
	}
	told := doc + " " + a.Fingerprint
	if prev, _, err := sessionstate.Get(dir, "plan", session); err != nil || prev == told {
		return "", onceRecord{}, err
	}
	name, err := filepath.Rel(root, doc)
	if err != nil {
		name = doc
	}
	return stamp("the plan in %s waits for your approval: reply to approve it, or type \"bushi skip plan\" to go ahead without approving it.", name), onceRecord{"plan", told}, nil
}

// riskLine returns the block reason for raised items nobody declares, or the notice when nothing declares the
// work, when the work changed since the last check. A commit's declaration declares committed work only, so
// uncommitted paths answer to the reply's Risk line alone.
func riskLine(root string, input agents.Event) (block, notice string, checked onceRecord, err error) {
	base := taskBase(root)
	changed, checked, err := workChanged(root, base, input.StateDir, input.SessionID)
	if err != nil || !changed {
		return "", "", checked, err
	}
	head := headOrEmpty(root)
	uncommitted, err := risk.ChangedPaths(root, head)
	if err != nil {
		return "", "", checked, err
	}
	var committed []string
	if head == "HEAD" {
		// The same commits branchDeclarations reads, what the default branch already holds answering to no reply,
		// plus merges, read with --cc, which also lists a file both sides changed cleanly (mergePaths reads less).
		own := slices.DeleteFunc(ownCommits(root, base, "HEAD"), func(arg string) bool { return arg == "--no-merges" })
		out, err := gitOutput(root, append([]string{"log", "--name-only", "--format=", "--cc"}, own...)...)
		if err != nil {
			return "", "", checked, err
		}
		for _, p := range strings.Fields(out) {
			if !slices.Contains(committed, p) {
				committed = append(committed, p)
			}
		}
	}
	if len(uncommitted) == 0 && len(committed) == 0 {
		return "", "", checked, nil
	}
	replyItems, replyFound := risk.Declared(input.LastMessage)
	trailerItems, trailerFound := branchDeclarations(root, base, loadStored(root))
	var reasons []string
	if raised := risk.Classify(uncommitted); len(risk.Missing(raised, replyItems)) > 0 {
		reasons = append(reasons, missingReason("the uncommitted paths raise high-risk items the Risk line omits", raised, risk.Missing(raised, replyItems)))
	}
	declared := append(slices.Clone(replyItems), trailerItems...)
	if raised := risk.Classify(committed); len(risk.Missing(raised, declared)) > 0 {
		reasons = append(reasons, missingReason("the branch's commits raise high-risk items neither the Risk line nor their declarations (echo or Risk trailer) name", raised, risk.Missing(raised, declared)))
	}
	switch {
	case len(reasons) > 0:
		return limit(stamp("%s", strings.Join(reasons, ""))), "", checked, nil
	case replyFound:
		return "", "", checked, nil
	case len(uncommitted) > 0:
		return "", stamp("the branch has %d uncommitted paths; none raises a high-risk item, and the reply has no Risk line.", len(uncommitted)), checked, nil
	case !trailerFound:
		return "", stamp("the branch changed %d paths since %s; the path check raised no high-risk item, and there is no Risk line in the reply nor a risk declaration on the branch's commits.", len(committed), base), checked, nil
	}
	return "", "", checked, nil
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
func substackAsk(root, dir, session string) (ask string, asked onceRecord, err error) {
	doc, sub, waits, err := waitingSubstack(root, dir)
	if err != nil || !waits {
		return "", onceRecord{}, err
	}
	asked, told, err := substackRecord(dir, session, doc, sub)
	if err != nil || told {
		return "", onceRecord{}, err
	}
	return fmt.Sprintf("Substack %s is finished: run its evidence pass, then ask the user in one line whether to deliver it now or later, and stop.", sub), asked, nil
}

// substackTold records in session that the user is asked about substack sub of doc and reports whether
// they already were; Stop and the plan gate share the record, so neither asks again what the other asked.
func substackTold(dir, session, doc string, sub taskdoc.Substack) (bool, error) {
	record, told, err := substackRecord(dir, session, doc, sub)
	if err != nil || told {
		return told, err
	}
	return false, record.save(agents.Event{StateDir: dir, SessionID: session})
}

// substackRecord returns the record that the user is asked about sub, and whether session already holds it.
func substackRecord(dir, session, doc string, sub taskdoc.Substack) (record onceRecord, asked bool, err error) {
	if dir == "" {
		return onceRecord{}, false, errNoStateDir
	}
	told := doc + " " + sub.String()
	prev, _, err := sessionstate.Get(dir, "substack", session)
	if err != nil {
		return onceRecord{}, false, err
	}
	if slices.Contains(strings.Split(prev, "\n"), told) {
		return onceRecord{}, true, nil
	}
	if prev != "" {
		told = prev + "\n" + told
	}
	return onceRecord{"substack", told}, false, nil
}

// workChanged reports whether the work's fingerprint differs from the stored one, with the record that stores
// it; a session with none stored (no SessionStart seed) gets the record and stays silent.
func workChanged(root, base, dir, session string) (changed bool, checked onceRecord, err error) {
	if dir == "" {
		return false, onceRecord{}, errNoStateDir
	}
	fp, err := risk.Fingerprint(root, base)
	if err != nil {
		return false, onceRecord{}, err
	}
	prev, ok, err := sessionstate.Get(dir, "stop", session)
	if err != nil || prev == fp {
		return false, onceRecord{}, err
	}
	return ok, onceRecord{"stop", fp}, nil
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
