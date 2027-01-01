package claude

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/pavp/bushi/internal/agents"
	"github.com/pavp/bushi/internal/atomicfile"
	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/risk"
	"github.com/pavp/bushi/internal/taskdoc"
)

const (
	verifierBound = 3
	// verifierRethink is how many blocked verdicts in a row on a branch make the model, by its instructions, rethink the cause.
	verifierRethink = 3
	// verifierRechecks is how many of them send the next recheck, launched or resumed, to the user.
	verifierRechecks = 6
	// blockersKept bounds the blocking lines a verdict keeps, each cut to blockerWidth characters.
	blockersKept = 5
	blockerWidth = 160
	// startsKept bounds the verifiers recorded as running, across every worktree.
	startsKept = 100
	// A launch's snapshot of the other repositories its prompt names waits pendingFresh for its verifier to start;
	// promptReposKept bounds them, since each costs git calls in the launch hook.
	pendingFresh    = 2 * time.Minute
	promptReposKept = 5
	// Each branch keeps its latest verdictsPerBranch verdicts, and the file at most verdictsKept, dropping
	// first those of branches no worktree has checked out: a branch open in a worktree never loses its verdict to another branch's.
	verdictsPerBranch = 20
	verdictsKept      = 100
	// sessionVerifierKept is how long the file of a session outside a repository stays after its last write.
	sessionVerifierKept = 7 * 24 * time.Hour
)

type verifierState struct {
	// Verified holds the passing heads recorded before verdicts had ranges; each credits its whole history.
	// The key is not "verified": an older build wrote that one at every launch, whatever the verdict, so it must not carry over.
	Verified []string `json:"passed"`
	// Verdicts holds each passing or blocked verdict with the range its report named, newest last.
	Verdicts []verdict `json:"verdicts,omitempty"`
	// Started holds HEAD when each bushi-verifier started, by agent ID, until SubagentStop reads its verdict.
	Started []startedVerifier `json:"started,omitempty"`
	// Blocked maps a branch to the boundary Stop last blocked at, so it blocks once per stretch of
	// unverified commits and a block in one worktree leaves the others alone.
	Blocked map[string]string `json:"blocked,omitempty"`
	// Uncredited says why the last passing verdict credited no commit, so the guards say how to fix it.
	Uncredited uncreditedReason `json:"uncredited,omitempty"`
	// Told maps a branch to the time of the last blocked verdict Stop told the user about, so it tells each once.
	Told map[string]time.Time `json:"told,omitempty"`
	// Pending holds the other repositories a bushi-verifier launch prompt named, until SubagentStart claims them.
	Pending []pendingVerifier `json:"pending,omitempty"`
}

// verifierFile lives in the common git directory, so every worktree of the repository shares it.
func verifierFile(dir string) (string, bool) {
	common, err := gitOutput(dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	return filepath.Join(common, "bushi", "verifier.json"), err == nil
}

func loadVerifier(file string) verifierState {
	var st verifierState
	if data, err := os.ReadFile(file); err == nil {
		_ = json.Unmarshal(data, &st)
	}
	return st
}

func saveVerifier(file string, st verifierState) {
	data, err := json.Marshal(st)
	if err != nil || os.MkdirAll(filepath.Dir(file), 0o755) != nil {
		return
	}
	_, _ = atomicfile.Write(file, data, 0o644)
}

// verdict is one bushi-verifier result over Base..Head; an empty Base covers Head's whole history.
type verdict struct {
	Base string `json:"base,omitempty"`
	Head string `json:"head"`
	Pass bool   `json:"pass"`
	// Branch is the branch the verifier ran on; empty for verdicts recorded before it existed.
	Branch string `json:"branch,omitempty"`
	// Agent is the verifier's agent ID, so a message that resumes it is known as a recheck; empty for verdicts recorded before it existed.
	Agent string `json:"agent,omitempty"`
	// At is when the verdict was recorded; zero, so older than any prompt, for verdicts recorded before it existed.
	At time.Time `json:"at,omitzero"`
	// Blockers holds the report lines a blocked verdict named as blocking, so Stop can tell the user.
	Blockers []string `json:"blockers,omitempty"`
}

// verdicts returns every recorded verdict, oldest first, the range-less passes first.
func (st verifierState) verdicts() []verdict {
	var out []verdict
	for _, head := range st.Verified {
		out = append(out, verdict{Head: head, Pass: true})
	}
	return append(out, st.Verdicts...)
}

type startedVerifier struct {
	ID   string `json:"id"`
	Head string `json:"head"`
	// Heads holds the HEAD of every worktree of the repository when the verifier started.
	Heads []string `json:"heads,omitempty"`
	// Foreign holds the other repositories its launch prompt named, with their worktree HEADs at the launch.
	Foreign []foreignStart `json:"foreign,omitempty"`
	// At is when it started; a start recorded before At existed has none.
	At time.Time `json:"at,omitempty"`
}

type foreignStart struct {
	Root  string   `json:"root"`
	Heads []string `json:"heads"`
}

// pendingVerifier is another repository a bushi-verifier launch prompt named, snapshotted at the launch: SubagentStart
// never sees the prompt, and its cwd is the session's.
type pendingVerifier struct {
	Session string    `json:"session"`
	Root    string    `json:"root"`
	Heads   []string  `json:"heads"`
	At      time.Time `json:"at"`
}

// heads returns the start HEADs a verdict may credit; a start recorded before Heads existed has only Head.
func (s startedVerifier) heads() []string {
	if len(s.Heads) == 0 {
		return []string{s.Head}
	}
	return s.Heads
}

// sessionVerifierFile holds the running verifiers of a session whose cwd is in no repository, where the launch
// prompt alone names what is checked. Its files are pruned after a week.
func sessionVerifierFile(stateDir, session string) (string, bool) {
	return filepath.Join(stateDir, "bushi", "verifier", session+".json"), stateDir != "" && agentIDForm.MatchString(session)
}

// verifierHome is where a session keeps its running verifiers: its repository's file, else its own.
func verifierHome(input agents.Event) (file string, outside, ok bool) {
	if file, ok := verifierFile(input.Cwd); ok {
		return file, false, true
	}
	file, ok = sessionVerifierFile(input.StateDir, input.SessionID)
	return file, true, ok
}

// recordSessionStart is recordVerifierStart outside a repository: without a HEAD of its own the start credits only
// the repositories claimLaunch gives it.
func recordSessionStart(file, id string) {
	if id == "" {
		return
	}
	entries, _ := os.ReadDir(filepath.Dir(file))
	for _, e := range entries {
		if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > sessionVerifierKept {
			_ = os.Remove(filepath.Join(filepath.Dir(file), e.Name()))
		}
	}
	defer lockState(file)()
	st := loadVerifier(file)
	st.Started = lastN(append(st.Started, startedVerifier{ID: id, At: time.Now()}), startsKept)
	saveVerifier(file, st)
}

func recordVerifierStart(cwd, id string) {
	file, ok := verifierFile(cwd)
	head, err := gitOutput(cwd, "rev-parse", "HEAD")
	if !ok || err != nil || id == "" {
		return
	}
	defer lockState(file)()
	st := loadVerifier(file)
	st.Started = lastN(append(st.Started, startedVerifier{ID: id, Head: head, Heads: worktreeHeads(cwd, head), At: time.Now()}), startsKept)
	saveVerifier(file, st)
}

// recordVerifierLaunch snapshots the worktree HEADs of each other repository the launch prompt names, for the
// session's next verifier start to claim.
func recordVerifierLaunch(input agents.Event) {
	cwd, session, prompt := input.Cwd, input.SessionID, input.Tool.Prompt
	file, _, ok := verifierHome(input)
	if !ok || session == "" {
		return
	}
	now := time.Now()
	var pending []pendingVerifier
	for _, root := range promptRepos(cwd, prompt) {
		if head, err := gitOutput(root, "rev-parse", "HEAD"); err == nil {
			pending = append(pending, pendingVerifier{session, root, worktreeHeads(root, head), now})
		}
	}
	if len(pending) == 0 {
		return
	}
	defer lockState(file)()
	st := loadVerifier(file)
	st.Pending = append(freshPending(st.Pending, now), pending...)
	saveVerifier(file, st)
}

// claimLaunch moves the session's fresh pending repositories into the start of verifier id.
func claimLaunch(file, id, session string) {
	if id == "" || session == "" {
		return
	}
	defer lockState(file)()
	st := loadVerifier(file)
	if len(st.Pending) == 0 {
		return
	}
	i := slices.IndexFunc(st.Started, func(s startedVerifier) bool { return s.ID == id })
	st.Pending = slices.DeleteFunc(freshPending(st.Pending, time.Now()), func(p pendingVerifier) bool {
		if i < 0 || p.Session != session {
			return false
		}
		st.Started[i].Foreign = append(st.Started[i].Foreign, foreignStart{p.Root, p.Heads})
		return true
	})
	saveVerifier(file, st)
}

// freshPending drops the pending repositories older than pendingFresh: a denied or parallel launch leaves one unclaimed.
func freshPending(ps []pendingVerifier, now time.Time) []pendingVerifier {
	return slices.DeleteFunc(ps, func(p pendingVerifier) bool { return now.Sub(p.At) > pendingFresh })
}

// promptRepos returns the toplevel of each git repository other than cwd's that an existing absolute path in the
// prompt lies in, once per repository however it is reached, at most promptReposKept.
func promptRepos(cwd, prompt string) []string {
	own, _ := commonDir(cwd)
	seen := map[string]bool{own: true}
	var roots, known []string
	if root, err := gitOutput(cwd, "rev-parse", "--show-toplevel"); err == nil {
		known = append(known, realPath(root))
	}
	for _, m := range promptPath.FindAllStringSubmatch(prompt, -1) {
		if len(roots) == promptReposKept {
			break
		}
		p := strings.TrimRight(m[1], ".,;:")
		info, err := os.Stat(p)
		if err != nil {
			continue
		}
		if !info.IsDir() {
			p = filepath.Dir(p)
		}
		// A path under a repository already seen costs no git call.
		if real := realPath(p); slices.ContainsFunc(known, func(k string) bool { return real == k || strings.HasPrefix(real, k+string(filepath.Separator)) }) {
			continue
		}
		common, cerr := commonDir(p)
		root, err := gitOutput(p, "rev-parse", "--show-toplevel")
		if cerr != nil || err != nil {
			continue
		}
		known = append(known, realPath(root))
		if !seen[common] {
			seen[common] = true
			roots = append(roots, root)
		}
	}
	return roots
}

func worktreeHeads(cwd, head string) []string {
	heads := []string{head}
	out, err := gitOutput(cwd, "worktree", "list", "--porcelain")
	if err != nil {
		return heads
	}
	for _, line := range strings.Split(out, "\n") {
		if sha, ok := strings.CutPrefix(line, "HEAD "); ok && !slices.Contains(heads, sha) {
			heads = append(heads, sha)
		}
	}
	return heads
}

var (
	promptPath   = regexp.MustCompile("(?:^|[\\s\"'`(\\[=:<])(/[^\\s\"'`()<>\\[\\]]+)")
	verdictLine  = regexp.MustCompile("(?im)^[ \t*_`]*verdict:[ \t*_`]*(pass|blocked|incomplete)(?:\\b|_)(.*?)\r?$")
	verifiedLine = regexp.MustCompile("(?im)^[ \t*_`]*verified:[ \t*_`]*(?:([0-9a-f]{7,40})\\.\\.)?([0-9a-f]{7,40})[ \t*_`.]*\r?$")
	// blockingLine matches a report line that blocks: a spec item not met, or a finding of blocking severity.
	blockingLine = regexp.MustCompile("(?im)^[ \t*_`-]*(?:\\d+[.)][ \t*_`]*)?(?:S\\d+[*_`]*:[ \t*_`]*(?:unmet|not implemented)\\b|.*\\bblocking\\b).*$")
	// notBlocking matches a line the report marks as not blocking, so it is never named as a blocker.
	notBlocking = regexp.MustCompile(`(?i)\b(?:not?|non-?)[ \t]*blocking\b|\binfo\b|\bpre-existing\b`)
	listMarker  = regexp.MustCompile(`^(?:[-*+]|\d+[.)])[ \t]+`)
)

// reportBlockers returns the first blockersKept lines of report that block, without their list marker, each cut to blockerWidth.
func reportBlockers(report string) []string {
	var out []string
	for _, line := range blockingLine.FindAllString(report, -1) {
		if len(out) == blockersKept {
			break
		}
		if notBlocking.MatchString(line) {
			continue
		}
		line = listMarker.ReplaceAllString(strings.TrimSpace(line), "")
		if r := []rune(line); len(r) > blockerWidth {
			line = string(r[:blockerWidth-3]) + "..."
		}
		out = append(out, line)
	}
	return out
}

// blockedRun returns branch's blocked verdicts since its last passing one, oldest first.
func blockedRun(st verifierState, branch string) []verdict {
	var run []verdict
	for _, v := range st.Verdicts {
		switch {
		case v.Branch != branch:
		case v.Pass:
			run = nil
		default:
			run = append(run, v)
		}
	}
	return run
}

// finalVerdict returns the last verdict line of a bushi-verifier report: pass, blocked, or empty when there is none
// or it says incomplete, which must still win over a verdict line quoted earlier in the report. Words after
// the verdict keep a refusal and void a pass.
func finalVerdict(report string) string {
	m := verdictLine.FindAllStringSubmatch(report, -1)
	if len(m) == 0 {
		return ""
	}
	last := m[len(m)-1]
	v := strings.ToLower(last[1])
	if v == "incomplete" || v == "pass" && strings.Trim(last[2], " \t*_`.") != "" {
		return ""
	}
	return v
}

// recordVerdict closes the verifier's start and records a passing or blocked verdict over the range its last
// `Verified: [<base>..]<head>` line names: head must be a worktree HEAD at the start, base a strict ancestor of
// it, clamped to head's merge-base with the default branch. Without that line, head is the start HEAD when every
// worktree sat on it and the range is its whole history. Without a start (it began before this hook was
// installed) nothing counts, since commits made while it ran would otherwise pass as verified.
// When the head is not in cwd's repository, the other repositories the launch prompt named are tried with
// the same rules, each against its HEADs at the launch, and a verdict is recorded in the one holding the head,
// on the branch of its worktree holding it.
func recordVerdict(cwd, id, report string) {
	if file, ok := verifierFile(cwd); ok {
		recordVerdictIn(file, cwd, id, report)
	}
}

// recordVerdictIn is recordVerdict for the start kept in file.
func recordVerdictIn(file, cwd, id, report string) {
	if id == "" {
		return
	}
	// Each repository's file is written under its own lock alone, so two sessions crediting each other's
	// repositories cannot wait on each other.
	for _, f := range recordOwnVerdict(cwd, file, id, report) {
		recordForeignVerdict(f)
	}
}

type foreignVerdict struct {
	root string
	v    verdict
	why  uncreditedReason
}

func recordOwnVerdict(cwd, file, id, report string) []foreignVerdict {
	defer lockState(file)()
	st := loadVerifier(file)
	var start *startedVerifier
	st.Started = slices.DeleteFunc(st.Started, func(s startedVerifier) bool {
		if s.ID == id {
			start = &s
			return true
		}
		return false
	})
	result := finalVerdict(report)
	var foreign []foreignVerdict
	if start != nil && result != "" {
		v, why := verdictRange(cwd, *start, report)
		if why == uncreditedOtherRepo {
			for _, f := range start.Foreign {
				if fv, fwhy := verdictRange(f.Root, startedVerifier{Head: f.Heads[0], Heads: f.Heads}, report); fwhy != uncreditedOtherRepo {
					foreign = append(foreign, foreignVerdict{f.Root, fv, fwhy})
				}
			}
			if len(foreign) > 0 {
				why = ""
			}
		}
		at, pass := time.Now(), result == "pass"
		var blockers []string
		if !pass {
			blockers = reportBlockers(report)
		}
		for i := range foreign {
			foreign[i].v.Pass, foreign[i].v.At, foreign[i].v.Blockers, foreign[i].v.Agent = pass, at, blockers, id
		}
		v.Pass, v.At, v.Blockers, v.Agent = pass, at, blockers, id
		branch, _ := gitOutput(cwd, "rev-parse", "--abbrev-ref", "HEAD")
		addVerdict(&st, cwd, v, why, branch)
		pruneBranchState(&st, cwd)
	}
	saveVerifier(file, st)
	return foreign
}

func recordForeignVerdict(f foreignVerdict) {
	file, ok := verifierFile(f.root)
	if !ok {
		return
	}
	defer lockState(file)()
	st := loadVerifier(file)
	addVerdict(&st, f.root, f.v, f.why, worktreeBranch(f.root, f.v.Head))
	saveVerifier(file, st)
}

// addVerdict keeps why a pass credited no commit, and v on branch when its range credits one.
func addVerdict(st *verifierState, dir string, v verdict, why uncreditedReason, branch string) {
	if v.Pass {
		st.Uncredited = why
	}
	if v.Head != "" {
		v.Branch = branch
		st.Verdicts = keepVerdicts(append(st.Verdicts, v), checkedOutBranches(dir))
	}
}

// pruneBranchState drops the blocked and told entries of branches that no longer exist. A key stays while it is
// HEAD (a detached or unborn worktree's), a local branch, or a branch a worktree has checked out (an orphan
// branch has no ref before its first commit): dropping a live key would make Stop block again at the same
// boundary. When git cannot list the branches or worktrees, nothing is dropped.
func pruneBranchState(st *verifierState, dir string) {
	if len(st.Blocked) == 0 && len(st.Told) == 0 {
		return
	}
	refs, err := gitOutput(dir, "for-each-ref", "--format=%(refname)", "refs/heads/")
	if err != nil {
		return
	}
	trees, err := gitOutput(dir, "worktree", "list", "--porcelain")
	if err != nil {
		return
	}
	live := map[string]bool{"HEAD": true}
	// rev-parse --abbrev-ref, which names the keys, prints heads/<name> for a branch whose name a tag or remote shares.
	for _, ref := range strings.Split(refs, "\n") {
		live[strings.TrimPrefix(ref, "refs/heads/")] = true
		live[strings.TrimPrefix(ref, "refs/")] = true
	}
	for _, line := range strings.Split(trees, "\n") {
		if ref, ok := strings.CutPrefix(line, "branch refs/heads/"); ok {
			live[ref], live["heads/"+ref] = true, true
		}
	}
	maps.DeleteFunc(st.Blocked, func(k, _ string) bool { return !live[k] })
	maps.DeleteFunc(st.Told, func(k string, _ time.Time) bool { return !live[k] })
}

// branchStart is the full sha of the commit ref's own commits start from: from, or its merge-base with the
// default branch when from lies below it (a task base-commit older than the last landing). On the default
// branch, or when git cannot say, it is "".
func branchStart(root, ref, from, def string) string {
	if branch, _ := gitOutput(root, "rev-parse", "--abbrev-ref", ref); branch == def || branch == "heads/"+def {
		return ""
	}
	// A detached HEAD or a branch with no own commits at the default branch's tip has nothing of its own either.
	if refSha, err := gitOutput(root, "rev-parse", "--verify", "--quiet", ref+"^{commit}"); err == nil && defaultHistory(root, def).holds(refSha) {
		return ""
	}
	start := from
	if mb, err := gitOutput(root, "merge-base", ref, taskdoc.BranchRef(root, def)); err == nil && mb != "" && isAncestor(root, from, mb) {
		start = mb
	}
	full, err := gitOutput(root, "rev-parse", "--verify", "--quiet", start+"^{commit}")
	if err != nil {
		return ""
	}
	return full
}

// worktreeBranch names the branch of root's worktree whose HEAD is head, else of the first one holding it,
// else of root; a detached worktree is "HEAD", as rev-parse --abbrev-ref names it.
func worktreeBranch(root, head string) string {
	out, _ := gitOutput(root, "worktree", "list", "--porcelain")
	holder := ""
	for _, block := range strings.Split(out, "\n\n") {
		sha, branch := "", "HEAD"
		for _, line := range strings.Split(block, "\n") {
			if s, ok := strings.CutPrefix(line, "HEAD "); ok {
				sha = s
			}
			if b, ok := strings.CutPrefix(line, "branch refs/heads/"); ok {
				branch = b
			}
		}
		if sha == head {
			return branch
		}
		if holder == "" && sha != "" && isAncestor(root, head, sha) {
			holder = branch
		}
	}
	if holder != "" {
		return holder
	}
	branch, _ := gitOutput(root, "rev-parse", "--abbrev-ref", "HEAD")
	return branch
}

// verdictRange resolves the range a report names, or says why it credits no commit.
func verdictRange(cwd string, start startedVerifier, report string) (verdict, uncreditedReason) {
	m := verifiedLine.FindAllStringSubmatch(report, -1)
	if len(m) == 0 {
		if len(start.heads()) == 1 {
			return verdict{Head: start.Head}, ""
		}
		return verdict{}, uncreditedUnnamed
	}
	head, err := gitOutput(cwd, "rev-parse", "--verify", "--quiet", m[len(m)-1][2]+"^{commit}")
	if err != nil {
		return verdict{}, uncreditedOtherRepo
	}
	if !slices.ContainsFunc(start.heads(), func(h string) bool { return isAncestor(cwd, head, h) }) {
		return verdict{}, uncreditedNotAtStart
	}
	if m[len(m)-1][1] == "" {
		return verdict{Head: head}, ""
	}
	base, err := gitOutput(cwd, "rev-parse", "--verify", "--quiet", m[len(m)-1][1]+"^{commit}")
	if err != nil || base == head || !isAncestor(cwd, base, head) {
		return verdict{}, uncreditedBadBase
	}
	if mb, err := gitOutput(cwd, "merge-base", head, taskdoc.BranchRef(cwd, taskdoc.DefaultBranch(cwd))); err == nil && isAncestor(cwd, base, mb) {
		base = mb
	}
	return verdict{Base: base, Head: head}, ""
}

func isAncestor(dir, a, b string) bool {
	_, err := gitOutput(dir, "merge-base", "--is-ancestor", a, b)
	return err == nil
}

// history answers whether commits are in the history of refs from one rev-list, since a merge-base per stored
// verdict pushed the publish check past its hook timeout. Anything but lowercase hex as long as the listed
// shas (a short or uppercase sha, a name), or a failed listing, asks git instead.
type history struct {
	root string
	refs []string
	set  map[string]bool
	n    int
}

func historyOf(root string, refs ...string) *history {
	h := &history{root: root, refs: refs}
	if len(refs) == 0 {
		return h
	}
	out, err := gitOutput(root, append([]string{"rev-list"}, refs...)...)
	if shas := strings.Fields(out); err == nil && len(shas) > 0 {
		h.set, h.n = map[string]bool{}, len(shas[0])
		for _, sha := range shas {
			h.set[sha] = true
		}
	}
	return h
}

func (h *history) holds(sha string) bool {
	if h.set != nil && len(sha) == h.n && strings.Trim(sha, "0123456789abcdef") == "" {
		return h.set[sha]
	}
	return slices.ContainsFunc(h.refs, func(r string) bool { return isAncestor(h.root, sha, r) })
}

// aheadDefault returns every remote's ref of the default branch def when the local default branch holds commits
// none of them does, else nil: those commits are not published yet, so publishing counts them.
func aheadDefault(root, def string) []string {
	if def == "" {
		return nil
	}
	out, err := gitOutput(root, "for-each-ref", "--format=%(refname)", "refs/remotes/*/"+def)
	remotes := strings.Fields(out)
	if err != nil || len(remotes) == 0 {
		return nil
	}
	n, err := gitOutput(root, slices.Concat([]string{"rev-list", "--count", "refs/heads/" + def, "--not"}, remotes)...)
	if err != nil || n == "0" {
		return nil
	}
	return remotes
}

// landedBase is the newest commit of sha's history that any of refs, copies of the default branch, holds. One copy
// alone would not do: a local one left behind takes landed commits for the branch's own.
func landedBase(root, sha string, refs []string) string {
	if len(refs) == 0 {
		return ""
	}
	// merge-base of sha and several refs is the best common ancestor of sha and what any of them holds.
	base, _ := gitOutput(root, append([]string{"merge-base", sha}, refs...)...)
	return base
}

// defaultHistory is the history of the default branch def, local and on origin, as onDefault reads it.
func defaultHistory(root, def string) *history { return historyOf(root, defaultRefs(root, def)...) }

// defaultRefs are the copies of the default branch def that exist, local and on origin.
func defaultRefs(root, def string) []string {
	var refs []string
	for _, r := range []string{"refs/heads/" + def, "refs/remotes/origin/" + def} {
		if _, err := gitOutput(root, "rev-parse", "--verify", "--quiet", r); err == nil {
			refs = append(refs, r)
		}
	}
	return refs
}

// defaultCopies are the copies of the default branch def that exist, local and on every remote: in a fork, work can
// land on upstream while the local and origin ones stay behind.
func defaultCopies(root, def string) []string {
	if def == "" {
		return nil
	}
	out, _ := gitOutput(root, "for-each-ref", "--format=%(refname)", "refs/heads/"+def, "refs/remotes/*/"+def)
	return strings.Fields(out)
}

// keepVerdicts applies the per-branch and overall verdict caps to vs, oldest first; open names the branches
// checked out in some worktree.
func keepVerdicts(vs []verdict, open map[string]bool) []verdict {
	seen := map[string]int{}
	kept := make([]verdict, 0, len(vs))
	for i := len(vs) - 1; i >= 0; i-- {
		if seen[vs[i].Branch]++; seen[vs[i].Branch] <= verdictsPerBranch {
			kept = append(kept, vs[i])
		}
	}
	slices.Reverse(kept)
	for i := 0; len(kept) > verdictsKept && i < len(kept); {
		if open[kept[i].Branch] {
			i++
			continue
		}
		kept = slices.Delete(kept, i, i+1)
	}
	return kept
}

// checkedOutBranches names the branches some worktree of dir's repository has checked out.
func checkedOutBranches(dir string) map[string]bool {
	open := map[string]bool{}
	out, _ := gitOutput(dir, "worktree", "list", "--porcelain")
	for _, line := range strings.Split(out, "\n") {
		if ref, ok := strings.CutPrefix(line, "branch refs/heads/"); ok {
			open[ref] = true
		}
	}
	return open
}

func lastN[T any](s []T, n int) []T {
	if len(s) > n {
		return s[len(s)-n:]
	}
	return s
}

type riskCommit struct {
	sha, short, subject string
	// key is the author and time that tell whose session made the commit (see sessionCommits).
	key   string
	items []int
	// was is the short sha of the passed commit this one rewrites with other lines, empty for a new one.
	was string
	// unread is the store that could not be read, set when the commit names neither item 1 nor 2 by what could be
	// read: the store may declare one for it, whatever its trailer says.
	unread *storedRisk
}

// due reports whether the commit names item 1 or 2, or may in the store that could not be read.
func (c riskCommit) due() bool {
	return c.unread != nil || slices.Contains(c.items, content.RiskData) || slices.Contains(c.items, content.RiskSecurity)
}

// unverified returns the newest passing head in ref's history or commit carried from a passing verdict (see carry
// and carriedBoundary), else the risk base, and the branch's own
// commits up to ref that no copy of the default branch holds (see defaultCopies), merges included by the paths their own change touches (see mergePaths), authored by the user (see foreignAuthor), whose paths risk.Classify raises
// or whose Risk trailer or stored declaration names an item and that no passing verdict's range holds, oldest
// first; with an unreadable store, every such commit counts as possibly declaring item 1 or 2 there.
// blocker names a blocked verdict in ref's history with no passing verdict at or above it within ref.
func unverified(root string, st verifierState, ref string) (boundary string, commits []riskCommit, blocker string) {
	return unverifiedFor(root, st, ref, false)
}

// unverifiedFor is unverified; publishing, it also counts the own commits that only the local default branch
// holds, measured against the remotes' copies of it (see aheadDefault), since a push or merge publishes them.
func unverifiedFor(root string, st verifierState, ref string, publishing bool) (boundary string, commits []riskCommit, blocker string) {
	return unverifiedAt(root, st, ref, publishing, 0)
}

// unverifiedAt is unverifiedFor for the depth-th commit whose content is compared with ref's (see sameContent).
func unverifiedAt(root string, st verifierState, ref string, publishing bool, depth int) (boundary string, commits []riskCommit, blocker string) {
	stored := loadStored(root)
	all := st.verdicts()
	inRef := historyOf(root, ref)
	for i := len(all) - 1; i >= 0 && boundary == ""; i-- {
		if all[i].Pass && inRef.holds(all[i].Head) {
			boundary = all[i].Head
		}
	}
	def := taskdoc.DefaultBranch(root)
	from := ""
	if ref != "HEAD" {
		from, _ = gitOutput(root, "merge-base", ref, taskdoc.BranchRef(root, def))
	}
	if from == "" {
		from = taskBase(root)
	}
	var landed []string
	if publishing {
		landed = aheadDefault(root, def)
	}
	if len(landed) > 0 && !slices.ContainsFunc(landed, func(r string) bool { return isAncestor(root, from, r) }) {
		// merge-base of ref and several refs is the best common ancestor of ref and what any of them holds.
		if mb, err := gitOutput(root, slices.Concat([]string{"merge-base", ref}, landed)...); err == nil && mb != "" {
			from = mb
		}
	}
	if boundary == "" {
		boundary = from
	} else if start := branchStart(root, ref, from, def); start != "" && isAncestor(root, boundary, start) {
		// A pass at or below where the branch's own commits start covers nothing of them, so the start is the
		// boundary: after a verified branch lands by a merge commit, the range a verifier is told to check starts there.
		boundary = start
	}
	inFrom := historyOf(root, from)
	covered := map[string]bool{}
	var moved []string
	var passed []passedCommit
	for _, v := range all {
		// A head in both histories has every commit of its range at or below from, outside ref's own commits,
		// and is not moved; from need not be in ref's history (taskBase), hence both.
		if inRef.holds(v.Head) && inFrom.holds(v.Head) {
			continue
		}
		if !v.Pass {
			if head, err := gitOutput(root, "rev-parse", "--verify", "--quiet", v.Head+"^{commit}"); err == nil {
				passed = append(passed, passedCommit{head, head, true})
			}
			continue
		}
		span := []string{"rev-list", v.Head, "^" + from}
		if v.Base != "" {
			span = []string{"rev-list", v.Base + ".." + v.Head}
		}
		if out, err := gitOutput(root, span...); err == nil {
			for _, sha := range strings.Fields(out) {
				covered[sha] = true
				passed = append(passed, passedCommit{sha: sha, head: v.Head})
			}
			if !inRef.holds(v.Head) {
				moved = append(moved, strings.Fields(out)...)
			}
		}
	}
	copies := landed
	if len(copies) == 0 {
		copies = defaultCopies(root, def)
	}
	withMerges := []string{from + ".." + ref}
	for _, r := range copies {
		withMerges = append(withMerges, "^"+r)
	}
	carried := carry(root, withMerges, moved, covered)
	blocker = openBlocker(root, all, ref, from, def, inRef)
	own := ownEmail(root)
	counted := map[string]bool{}
	out, err := gitOutput(root, append([]string{"log", "--reverse", "--format=%x00%H%x09%h%x09%ae%x09%at%x09%P%x09%s%x1f%B%x1e", "--name-only"}, withMerges...)...)
	if err != nil {
		return boundary, nil, blocker
	}
	var merged map[string]string
	for _, entry := range strings.Split(out, "\x00")[1:] {
		head, files, _ := strings.Cut(entry, "\x1e")
		head, message, _ := strings.Cut(head, "\x1f")
		full, head, _ := strings.Cut(head, "\t")
		short, head, _ := strings.Cut(head, "\t")
		author, head, _ := strings.Cut(head, "\t")
		at, head, _ := strings.Cut(head, "\t")
		parents, subject, _ := strings.Cut(head, "\t")
		if covered[full] || depth == 0 && foreignAuthor(own, author) {
			continue
		}
		if strings.Contains(parents, " ") {
			if merged == nil {
				if merged, err = mergePaths(root, withMerges); err != nil {
					return boundary, nil, blocker
				}
			}
			files = merged[full]
		}
		items := map[int]bool{}
		for _, f := range risk.Classify(strings.Fields(files)) {
			items[f.Item] = true
		}
		declared, _ := risk.Trailer(message)
		when, _ := strconv.ParseInt(at, 10, 64)
		storedItems, _ := stored.of(full, author, when)
		for _, item := range slices.Concat(declared, storedItems) {
			items[item] = true
		}
		c := riskCommit{full, short, subject, commitKey(author, when), slices.Sorted(maps.Keys(items)), "", nil}
		if stored.err != nil && !c.due() {
			c.unread = &stored
		}
		if len(items) > 0 || c.unread != nil {
			commits = append(commits, c)
			counted[full] = true
		}
	}
	if len(commits) > 0 && blocker == "" && depth < maxContentDepth {
		start := landedBase(root, ref, copies)
		if same := sameContent(root, st, ref, start, commits[0].sha, lastN(passed, contentsKept), depth); same != "" {
			held := historyOf(root, same)
			commits = slices.DeleteFunc(commits, func(c riskCommit) bool { return held.holds(c.sha) })
			maps.DeleteFunc(counted, func(sha string, _ bool) bool { return held.holds(sha) })
			maps.Copy(covered, held.set)
			above := slices.IndexFunc(carried, held.holds)
			if above < 0 {
				above = len(carried)
			}
			carried = slices.Insert(carried, above, same)
		}
	}
	if depth == 0 {
		namePassed(root, commits, lastN(passed, contentsKept), inRef, &rewrites{root: root, ref: ref, from: from})
	}
	return pendingStart(root, carriedBoundary(root, boundary, carried, counted), commits, covered), commits, blocker
}

// pendingStart returns the parent of the oldest of commits, the pending ones, when every commit from boundary up to
// it is covered, or when boundary has a pending commit in its history, which a range from there would leave out;
// else boundary.
func pendingStart(root, boundary string, commits []riskCommit, covered map[string]bool) string {
	if len(commits) == 0 {
		return boundary
	}
	start, err := gitOutput(root, "rev-parse", "--verify", "--quiet", commits[0].sha+"^")
	if err != nil {
		return boundary
	}
	pendingIn := func(sha string) bool {
		h := historyOf(root, sha)
		return slices.ContainsFunc(commits, func(c riskCommit) bool { return h.holds(c.sha) })
	}
	if pendingIn(start) {
		return boundary
	}
	between, err := gitOutput(root, "rev-list", boundary+".."+start)
	uncovered := func(sha string) bool { return !covered[sha] }
	if pendingIn(boundary) || err == nil && isAncestor(root, boundary, start) && !slices.ContainsFunc(strings.Fields(between), uncovered) {
		return start
	}
	return boundary
}

// mergePaths maps each merge among the commits of args (git log arguments) to the paths its own change touches:
// what it changed beyond replaying its parents' merge, a conflict resolution or an edit made in the merge commit.
// --remerge-diff (git 2.36) leaves out a file both sides changed cleanly, which --cc lists; --cc stays the
// fallback, since an unknown option must not lose the merges.
func mergePaths(root string, args []string) (map[string]string, error) {
	paths := map[string]string{}
	read := func(opts ...string) error {
		out, err := gitOutput(root, slices.Concat([]string{"log", "--name-only", "--format=%x00%H"}, opts, args)...)
		if err != nil {
			return err
		}
		for _, entry := range strings.Split(out, "\x00")[1:] {
			sha, files, _ := strings.Cut(entry, "\n")
			paths[strings.TrimSpace(sha)] = files
		}
		return nil
	}
	if err := read("--merges", "--remerge-diff"); err != nil {
		return paths, read("--merges", "--cc")
	}
	// --remerge-diff skips a merge of three or more parents with only a warning, leaving it no paths.
	return paths, read("--min-parents=3", "--cc")
}

// carriedBoundary returns the newest of carried (newest first) above boundary with no counted commit between
// them, so the next verifier's range still holds every counted commit; else boundary.
func carriedBoundary(root, boundary string, carried []string, counted map[string]bool) string {
	for _, sha := range carried {
		if !isAncestor(root, boundary, sha) {
			continue
		}
		out, err := gitOutput(root, "rev-list", boundary+".."+sha)
		if err != nil {
			continue
		}
		if !slices.ContainsFunc(strings.Fields(out), func(c string) bool { return counted[c] }) {
			return sha
		}
	}
	return boundary
}

// unreadLine says that the stored or pending risk declarations could not be read when a commit's risk depends on them.
func unreadLine(commits []riskCommit) string {
	for _, c := range commits {
		if c.unread != nil {
			return fmt.Sprintf("the risk declarations in %s could not be read (%v); the commits marked above may declare item 1 or 2 there, whatever their Risk trailer says: repair or remove that file, or launch a bushi-verifier on them\n", c.unread.path, c.unread.err)
		}
	}
	return ""
}

// ownEmail is the repository's user.email, the author of the user's own work.
func ownEmail(root string) string {
	email, _ := gitOutput(root, "config", "user.email")
	return strings.TrimSpace(email)
}

// foreignAuthor reports whether a commit authored by email is someone else's work (a bot's or a teammate's),
// which never waits for a bushi-verifier. The author, unlike the committer, survives a rebase or squash on
// GitHub; without a user.email nothing is foreign.
func foreignAuthor(own, email string) bool {
	return own != "" && !strings.EqualFold(own, strings.TrimSpace(email))
}

// openBlocker names the first blocked verdict on the branch's own commits in ref that no passing verdict at or
// above it, and within ref, follows, with the passing verdict above it that holds the fix, if any. A verdict is in
// ref when its head is in ref's history or, after a rebase or amend, when ref's own commits since from hold one of
// its commits by patch-id; it is named by ref's commit. A blocked commit the default branch already holds is that
// branch's history, not this one's work. A verdict whose commits ref holds neither way stays open on its own
// branch, while that branch's reflog holds it, until a later pass there.
func openBlocker(root string, all []verdict, ref, from, def string, inRef *history) string {
	w := rewrites{root: root, ref: ref, from: from}
	var inDefault *history
	short := func(sha string) string {
		s, _ := gitOutput(root, "rev-parse", "--short", sha)
		return s
	}
	branch, _ := gitOutput(root, "rev-parse", "--abbrev-ref", ref)
	for i, b := range all {
		if b.Pass {
			continue
		}
		at := b.Head
		if !inRef.holds(b.Head) {
			if at = w.find(verdictCommits(root, b)...); at == "" {
				// A rewrite that changed the blocked patch, an amend fixing it, leaves no commit to follow: the
				// blocker stays with the branch it was found on until a later pass there.
				if b.Branch == "" || b.Branch != branch || !inBranchLog(root, branch, b.Head) ||
					slices.ContainsFunc(all[i+1:], func(p verdict) bool { return p.Pass && p.Branch == b.Branch }) {
					continue
				}
				return fmt.Sprintf("bushi-verifier blocker found at %s, rewritten since on %s, and no passing verdict on %s covers the new version: launch a bushi-verifier on it, then publish again", short(b.Head), branch, branch)
			}
		} else {
			if inDefault == nil {
				inDefault = defaultHistory(root, def)
			}
			if inDefault.holds(b.Head) {
				continue
			}
		}
		fix := ""
		resolved := slices.ContainsFunc(all[i+1:], func(p verdict) bool {
			// The pass descends from the blocked commit, or from ref's commit holding it when the pass came after a rewrite.
			start := b.Head
			if !p.Pass {
				return false
			}
			if !isAncestor(root, start, p.Head) && (at == b.Head || !isAncestor(root, at, p.Head)) {
				// A second rewrite left the pass behind too: it still holds when it checked the blocked head and ref has all from there on.
				start = sameChange(root, verdictCommits(root, p), b.Head)
				return start != "" && w.holdsAll(commitsAbove(root, start, p.Head))
			}
			if !isAncestor(root, start, p.Head) {
				start = at
			}
			if fix == "" {
				fix = p.Head
			}
			// Every commit from the blocked one up to the pass, the fix among them, must still be in ref.
			return inRef.holds(p.Head) || w.holdsAll(commitsAbove(root, start, p.Head))
		})
		if resolved {
			continue
		}
		if fix != "" && !isAncestor(root, fix, "HEAD") {
			// A rebase left the fix behind: name the checked-out branch's commit that holds it.
			fix = cmp.Or((&rewrites{root: root, ref: "HEAD", from: from}).find(fix), fix)
		}
		if fix == "" && slices.ContainsFunc(all[i+1:], func(p verdict) bool {
			return p.Pass && p.Branch != "" && p.Branch == b.Branch && !inRef.holds(p.Head)
		}) {
			// A later rewrite moved the fix's pass off ref, so it no longer descends from the blocked commit.
			base := cmp.Or(short(at+"^"), short(from))
			return fmt.Sprintf("bushi-verifier blocker found at %s, and the passing verdict on its fix no longer applies after a rewrite: launch a bushi-verifier with baseline %s, HEAD %s, then publish again", short(at), base, short(ref))
		}
		if fix == "" {
			return fmt.Sprintf("bushi-verifier blocker found at %s and no passing verdict covers a fix yet: fix what it blocked, launch a bushi-verifier on the fix, then publish again", short(at))
		}
		return fmt.Sprintf("bushi-verifier blocker found at %s, fixed by %s: merge through the slice containing %s, whose verdict passed, instead of a slice below it", short(at), short(fix), short(fix))
	}
	return ""
}

// inBranchLog reports whether branch's reflog holds head or a descendant of it. A branch deleted and created
// again under the same name starts a new reflog, so it does not inherit the old branch's blockers.
func inBranchLog(root, branch, head string) bool {
	out, err := gitOutput(root, "log", "-g", "--format=%H", "refs/heads/"+branch)
	full, ferr := gitOutput(root, "rev-parse", "--verify", "--quiet", head+"^{commit}")
	if err != nil || ferr != nil {
		return false
	}
	entries := slices.Compact(slices.Sorted(slices.Values(strings.Fields(out))))
	if len(entries) == 0 || slices.Contains(entries, full) {
		return len(entries) > 0
	}
	// One walk, not one ancestry check per entry, keeps a long reflog inside the hook's timeout: a walk from the
	// entries that stops at head's parents reaches head only when an entry descends from it.
	reached, err := gitOutput(root, slices.Concat([]string{"rev-list"}, entries, []string{"--not", head + "^@"})...)
	return err == nil && slices.Contains(strings.Fields(reached), full)
}

// verifierReason asks for a bushi-verifier once the high-risk commits of session since the last passing verdict
// reach the bound, or at once when one names item 1 or 2, once per session and branch until its next verdict. With
// background tasks pending it waits for a verifier started on HEAD, and with pending for the session's other work, without
// spending that reminder, and waits says so. Commits a blocked
// verdict on HEAD covers wait for the next commit, since checking them again would find the same.
func verifierReason(root string, input agents.Event, pending bool) (reason string, waits bool) {
	dir, session := input.StateDir, input.SessionID
	file, ok := verifierFile(root)
	if !ok {
		return "", false
	}
	defer lockState(file)()
	st := loadVerifier(file)
	branch, _ := gitOutput(root, "rev-parse", "--abbrev-ref", "HEAD")
	// One reminder covers the stretch up to the branch's next verdict, whatever a rebase does to its commits.
	stretch := "verifier " + branch
	if !inRepository(input.Cwd) {
		stretch = "verifier " + root + " " + branch
	}
	for _, v := range slices.Backward(st.Verdicts) {
		if v.Branch == branch {
			stretch += " " + v.Head
			break
		}
	}
	own, reminded := sessionLines(dir, sessionCommits, session), sessionLines(dir, sessionReminded, session)
	rejected := rejectedAtHead(root, st)
	var boundary string
	var commits []riskCommit
	var keys []string
	due := func() bool {
		boundary, commits, _ = unverified(root, st, "HEAD")
		commits = slices.DeleteFunc(commits, func(c riskCommit) bool { return !slices.Contains(own, c.key) || rejected(c.sha) })
		keys = nil
		for _, c := range commits {
			keys = append(keys, stretch+" "+c.key)
		}
		return (len(commits) >= verifierBound || slices.ContainsFunc(commits, riskCommit.due)) &&
			!slices.ContainsFunc(keys, func(k string) bool { return slices.Contains(reminded, k) })
	}
	if !due() {
		return "", false
	}
	timingLine := "Before launching, " + verifierTiming
	if !inRepository(input.Cwd) {
		timingLine = "Name " + root + " in its prompt, or its verdict is not recorded. " + timingLine
	}
	if pending || verifierRunning(root, st, input) {
		return "", true
	}
	changed, cure := askOrigin(root)
	if changed && !due() || !addSessionLines(dir, sessionReminded, session, keys...) {
		return "", false
	}
	timingLine = rangeLine(root, boundary, "HEAD") + timingLine + cure + "\n"
	if len(commits) < verifierBound {
		plural := map[bool]string{true: "s", false: ""}[len(commits) > 1]
		return stamp("%d high-risk work-unit commit%s since the last passing bushi-verifier verdict, and one naming item 1 or 2 is due at its slice's close; launch a bushi-verifier on them before finishing:\n%s%s%s", len(commits), plural, listCommits(commits, "- "), timingLine, uncreditedHint(st)+unreadLine(commits)), false
	}
	return stamp("%d high-risk work-unit commits since the last passing bushi-verifier verdict; launch a bushi-verifier on them before finishing:\n%s%s%s", len(commits), listCommits(commits, "- "), timingLine, uncreditedHint(st)+unreadLine(commits)), false
}

// rejectedAtHead tells the commits that the last verdict on root's HEAD, a blocked one, covers.
func rejectedAtHead(root string, st verifierState) func(sha string) bool {
	head, err := gitOutput(root, "rev-parse", "HEAD")
	for _, v := range slices.Backward(st.Verdicts) {
		if err == nil && v.Head == head {
			return func(sha string) bool { return !v.Pass && (v.Base == "" || !isAncestor(root, sha, v.Base)) }
		}
	}
	return func(string) bool { return false }
}

// verifierRunning says whether a background verifier started on root's HEAD.
func verifierRunning(root string, st verifierState, input agents.Event) bool {
	if len(input.BackgroundTasks) == 0 {
		return false
	}
	started := st.Started
	if !inRepository(input.Cwd) {
		started = append(started, launchedFor(root, input)...)
	}
	head, err := gitOutput(root, "rev-parse", "HEAD")
	return err == nil && slices.ContainsFunc(started, func(s startedVerifier) bool { return slices.Contains(s.heads(), head) })
}

// launchedFor are the running verifiers a session in no repository launched on root's.
func launchedFor(root string, input agents.Event) []startedVerifier {
	file, ok := sessionVerifierFile(input.StateDir, input.SessionID)
	common, err := commonDir(root)
	if !ok || err != nil {
		return nil
	}
	var started []startedVerifier
	for _, s := range loadVerifier(file).Started {
		for _, f := range s.Foreign {
			if at, err := commonDir(f.Root); err == nil && at == common {
				started = append(started, startedVerifier{ID: s.ID, Heads: f.Heads})
			}
		}
	}
	return started
}

// verifierDue says, when HEAD is an unverified commit naming item 1 or 2, that a bushi-verifier is due at
// the slice's close and from which baseline; it only reads the state, so Stop keeps its one block. It settles
// the worktree's pending risk declarations first, and a settle that failed adds its warning.
func verifierDue(cwd string) string {
	return joinLines(settleWarning(cwd), lateCommit(cwd), verifierDueNow(cwd))
}

// verifierTiming is when to commit, resume and start a bushi-verifier: a pass credits only commits at or below a
// worktree's HEAD when it started or resumed, and a base off the branch's history credits nothing.
const verifierTiming = "commit before starting or resuming a bushi-verifier and name that commit in its prompt; resume the same verifier to recheck its own blockers after a fix, to give it the output of a command it reported unverified, or after its pass to check only what changed since, and launch a fresh one for a different base branch or a new scope. After a pass, name in its prompt the passed range, and the baseline and commits `bushi risk --unverified` prints, each with its passed version when it has one, and ask it to check only those; the baseline is never a commit a rewrite left behind."

func firstLine(s string) string {
	first, _, _ := strings.Cut(s, "\n")
	return first
}

// lateWindow bounds how far below HEAD lateCommit looks for a running verifier's start HEAD, and lateStartTTL
// how long after its start a verifier still counts as running for it; verifiers take minutes.
const (
	lateWindow   = 50
	lateStartTTL = time.Hour
)

// lateCommit says, when a bushi-verifier still recorded as running started on a commit below HEAD, or on a commit
// HEAD replaced by an amend (the same parent), that HEAD landed after it started, so its pass will not credit HEAD.
func lateCommit(cwd string) string {
	file, ok := verifierFile(cwd)
	if !ok {
		return ""
	}
	st := loadVerifier(file)
	var heads []string
	for _, s := range st.Started {
		// A start older than lateStartTTL is taken for a verifier that died without stopping.
		if s.At.IsZero() || time.Since(s.At) <= lateStartTTL {
			heads = append(heads, s.heads()...)
		}
	}
	full, err := gitOutput(cwd, "rev-parse", "HEAD")
	if len(heads) == 0 || err != nil {
		return ""
	}
	below, err1 := gitOutput(cwd, "rev-list", "--max-count="+fmt.Sprint(lateWindow), "HEAD^@")
	parents, err2 := gitOutput(cwd, slices.Concat([]string{"rev-list", "--no-walk", "--parents", "--ignore-missing"}, heads)...)
	if err1 != nil || err2 != nil {
		return ""
	}
	start := ""
	for _, line := range strings.Split(parents, "\n") {
		f := strings.Fields(line)
		if len(f) == 0 || f[0] == full {
			continue
		}
		if slices.Contains(strings.Fields(below), f[0]) || len(f) > 1 && f[1] == firstLine(below) {
			start = f[0]
			break
		}
	}
	if start == "" {
		return ""
	}
	head, err1 := gitOutput(cwd, "rev-parse", "--short", full)
	short, err2 := gitOutput(cwd, "rev-parse", "--short", start)
	if err1 != nil || err2 != nil {
		return ""
	}
	return stamp("Commit %s landed after a bushi-verifier started on %s, so its pass will not credit %s: %s stays unverified until a later bushi-verifier checks it. Next time, commit before starting or resuming a bushi-verifier.", head, short, head, head)
}

func verifierDueNow(cwd string) string {
	root, err := gitOutput(cwd, "rev-parse", "--show-toplevel")
	file, ok := verifierFile(cwd)
	if err != nil || !ok {
		return ""
	}
	boundary, commits, _ := unverified(root, loadVerifier(file), "HEAD")
	head, err := gitOutput(root, "rev-parse", "--short", "HEAD")
	if err != nil || len(commits) == 0 || commits[len(commits)-1].short != head {
		return ""
	}
	if u := commits[len(commits)-1].unread; u != nil {
		base, _ := gitOutput(root, "rev-parse", "--short", boundary)
		return stamp("Commit %s may declare item 1 or 2, so a bushi-verifier may be due at this slice's close: the risk declarations in %s could not be read (%v); repair or remove that file, or launch a bushi-verifier with baseline %s, HEAD %s; its launch prompt names no git command and no cleanup; %s", head, u.path, u.err, base, head, verifierTiming)
	}
	for _, item := range []int{content.RiskData, content.RiskSecurity} {
		if slices.Contains(commits[len(commits)-1].items, item) {
			base, _ := gitOutput(root, "rev-parse", "--short", boundary)
			return stamp("Commit %s names item %d, so a bushi-verifier is due at this slice's close: baseline %s, HEAD %s; its launch prompt names no git command and no cleanup; %s", head, item, base, head, verifierTiming)
		}
	}
	return ""
}

// unverifiedProblem names the fix for publishing ref while high-risk commits since the last passing verdict
// wait for one.
func unverifiedProblem(dir, ref string) string {
	root, err := gitOutput(dir, "rev-parse", "--show-toplevel")
	file, ok := verifierFile(dir)
	if err != nil || !ok {
		return ""
	}
	st := loadVerifier(file)
	boundary, commits, blocker := unverifiedFor(root, st, ref, true)
	if len(commits) == 0 {
		return blocker
	}
	return fmt.Sprintf("%d high-risk work-unit commit%s since the last passing bushi-verifier verdict, unverified: launch a bushi-verifier on them and fix what it blocks, then publish again (a rebase, amend or squash that leaves the lines a commit adds and removes keeps its pass: a rewrite that changes a commit's patch makes it count again):\n%s%s%s", len(commits), pluralS(len(commits)), listCommits(commits, "  - "), rangeLine(root, boundary, ref), strings.TrimSuffix("Before launching, "+verifierTiming+"\n"+uncreditedHint(st)+blockerLine(blocker)+unreadLine(commits), "\n"))
}

// UnverifiedReport describes, for HEAD of dir's repository and without writing any state, the baseline a
// bushi-verifier takes, the unverified high-risk commits since it and the open blocker, as bushi risk
// --unverified prints them.
func UnverifiedReport(dir string) (string, error) {
	root, err := gitOutput(dir, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", fmt.Errorf("not in a git repository: %w", err)
	}
	file, ok := verifierFile(root)
	if !ok {
		return "", fmt.Errorf("cannot find the git directory of %s", root)
	}
	boundary, commits, blocker := unverified(root, loadVerifier(file), "HEAD")
	short, err := gitOutput(root, "rev-parse", "--short", boundary)
	if err != nil {
		short = boundary
	}
	if len(commits) == 0 && blocker == "" {
		return "no unverified high-risk commits since " + short + "\n", nil
	}
	return "baseline " + short + "\n" + listCommits(commits, "") + blockerLine(blocker), nil
}

// rangeLine names the range that holds every pending commit of ref.
func rangeLine(root, boundary, ref string) string {
	base, err1 := gitOutput(root, "rev-parse", "--short", boundary)
	head, err2 := gitOutput(root, "rev-parse", "--short", ref)
	if err1 != nil || err2 != nil {
		return ""
	}
	return fmt.Sprintf("Its range: baseline %s, HEAD %s.\n", base, head)
}

func pluralS(n int) string {
	if n > 1 {
		return "s"
	}
	return ""
}

func blockerLine(blocker string) string {
	if blocker == "" {
		return ""
	}
	return blocker + "\n"
}

type uncreditedReason string

const (
	uncreditedUnnamed    uncreditedReason = "unnamed"
	uncreditedNotAtStart uncreditedReason = "not-at-start"
	uncreditedBadBase    uncreditedReason = "bad-base"
	uncreditedOtherRepo  uncreditedReason = "other-repo"
)

func uncreditedHint(st verifierState) string {
	switch st.Uncredited {
	case uncreditedUnnamed:
		return "The last passing bushi-verifier credited no commit: its report must end with `Verified: <sha>` naming the HEAD it checked, as that HEAD stood when it started (worktrees sat at different commits, so Bushi cannot infer it). Launch it again naming the worktree path; never switch the user's checkout.\n"
	case uncreditedBadBase:
		return "The last passing bushi-verifier credited no commit: the base of its `Verified: <base>..<head>` line is not a strict ancestor of its head. Launch it again with the baseline commit it checks from as the base.\n"
	case uncreditedOtherRepo:
		return "The last passing bushi-verifier credited no commit: its `Verified: <sha>` line named a commit this repository does not hold, such as one in another repository. A verifier credits another repository only when its launch prompt names that repository's absolute path, or when it runs from a session there; launch it again so.\n"
	case uncreditedNotAtStart:
		return "The last passing bushi-verifier credited no commit: its `Verified: <sha>` line named a commit at or below no worktree's HEAD when it started, such as one made while it ran. Commit first, then launch it again on the current HEAD; never switch the user's checkout.\n"
	}
	return ""
}

func listCommits(commits []riskCommit, prefix string) string {
	var b strings.Builder
	for _, c := range commits {
		words := make([]string, len(c.items))
		for i, item := range c.items {
			words[i] = fmt.Sprint(item)
		}
		what := "item " + strings.Join(words, ", ")
		switch {
		case c.unread != nil && len(words) > 0:
			what += ", and possibly item 1 or 2 in the risk declarations that could not be read"
		case c.unread != nil:
			what = "possibly item 1 or 2 in the risk declarations that could not be read"
		}
		fmt.Fprintf(&b, "%s%s %s (%s)", prefix, c.short, c.subject, what)
		if c.was != "" {
			fmt.Fprintf(&b, ", changed since %s, which passed", c.was)
		}
		b.WriteString("\n")
	}
	return b.String()
}

// OnSubagentStart records HEAD as a bushi-verifier starts, foreground or background, with the other repositories
// its session's launch named, and a bushi-writer's edit surfaces when the runtime gives its prompt; other agents
// pass. It never writes output.
func OnSubagentStart(input agents.Event) (agents.Decision, error) {
	defer begin(input)()
	if input.AgentType == "bushi-writer" {
		return agents.Decision{}, recordSurfaces(input)
	}
	if file, outside, ok := verifierHome(input); ok && input.AgentType == "bushi-verifier" {
		if outside {
			recordSessionStart(file, input.AgentID)
		} else {
			recordVerifierStart(input.Cwd, input.AgentID)
		}
		claimLaunch(file, input.AgentID, input.SessionID)
	}
	return agents.Decision{}, nil
}

// OnSubagentStop records a bushi-verifier's verdict once it finishes; PostToolUse cannot, because it fires
// at launch for a background agent. Other agents pass. It never writes output.
func OnSubagentStop(input agents.Event) (agents.Decision, error) {
	defer begin(input)()
	if file, _, ok := verifierHome(input); ok && input.AgentType == "bushi-verifier" {
		recordVerdictIn(file, input.Cwd, input.AgentID, input.LastMessage)
	}
	return agents.Decision{}, nil
}
