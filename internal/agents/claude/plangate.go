package claude

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/pavp/bushi/internal/agents"
	"github.com/pavp/bushi/internal/atomicfile"
	"github.com/pavp/bushi/internal/config"
	"github.com/pavp/bushi/internal/hooklog"
	"github.com/pavp/bushi/internal/taskdoc"
)

// planApproval is what the gate knows about one task document's slice plan.
type planApproval struct {
	Fingerprint string `json:"fingerprint"`
	// Approved is set once the user released the plan, and stays set when the plan changes.
	Approved bool `json:"approved"`
	// Delivery is the document's value while released; an older bushi compares it with the document.
	Delivery string `json:"delivery,omitempty"`
	// Session is the session that last wrote the plan; a state saved before it existed has none.
	Session string `json:"session,omitempty"`
	// Seen is the last Log entry number the gate read, so a substack starts waiting from the entries before it.
	Seen int `json:"seen,omitempty"`
	// Branches are the branches bound to this plan besides the ones its document owns by name.
	Branches []string `json:"branches,omitempty"`
	// Released are branches the user released from this plan; they are never bound again.
	Released []string `json:"released,omitempty"`
	// Branch is the document's branch value; one that changes together with the tasks and slices names another plan.
	Branch string `json:"branch,omitempty"`
	// Skip is the current fingerprint of a plan the user let through by typing skipWords, carried across changes.
	Skip string `json:"skip,omitempty"`
	// Core is the fingerprint of the tasks and slices alone; a state saved before it existed has none.
	Core string `json:"core,omitempty"`
	// Accepted is the current fingerprint of a released plan; an older bushi approves the plan again by it.
	Accepted string `json:"accepted,omitempty"`
	// Agreed is the outline of the plan the user released or was last told about; a state saved before it existed has
	// none, and starts from the plan as it reads then.
	Agreed []string `json:"agreed,omitempty"`
	// Generation is the gateGeneration of the bushi that saved the entry last.
	Generation int `json:"generation,omitempty"`
	substackWait
}

// gateGeneration numbers the state's meaning: raise it whenever an older bushi would read a state this one
// writes differently, such as a change of the fingerprint formula. A bushi never writes a state holding a later
// generation, so an older binary cannot revoke what a newer one recorded.
const gateGeneration = 1

const (
	keptPrompts    = 20
	keptPromptSize = 2000
	minQuotedPart  = 15
	// skipWords, typed by the user alone, let the current plan through without approval.
	skipWords = "bushi skip plan"
)

// planGateFile lives in the common git directory, keyed by task document path, so every worktree shares it.
func planGateFile(dir string) (string, bool) {
	// Without a directory git would answer for the process's own, which is not the session's repository.
	if dir == "" {
		return "", false
	}
	common, err := commonDir(dir)
	return filepath.Join(common, "bushi", "plan-gate.json"), err == nil
}

// loadPlanGate reads the gate state; a missing file is empty, an unreadable or corrupt one is an error.
func loadPlanGate(file string) (map[string]planApproval, error) {
	st := map[string]planApproval{}
	data, err := os.ReadFile(file)
	if errors.Is(err, fs.ErrNotExist) {
		return st, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(data, &st); err != nil {
		return nil, fmt.Errorf("%s: %v", file, err)
	}
	if st == nil {
		st = map[string]planApproval{}
	}
	return st, nil
}

// loadForWrite reads the gate state for a change; a corrupt file is logged and set aside, so every plan
// starts waiting again instead of passing.
func loadForWrite(file, event string) map[string]planApproval {
	st, err := loadPlanGate(file)
	if err == nil {
		return st
	}
	logGate(event, err)
	journalLine(file, event, fmt.Sprintf("state unreadable, set aside as %s.corrupt: %v", filepath.Base(file), err))
	_ = os.Rename(file, file+".corrupt")
	return map[string]planApproval{}
}

// lockState holds the lock on a state file shared by every worktree for the rest of a read, change and
// write; without it, hooks running at once in two worktrees drop each other's entries. A lock that cannot be
// taken leaves the write as it was before locks existed.
func lockState(file string) func() {
	unlock, err := atomicfile.Lock(file)
	if err != nil {
		return func() {}
	}
	return unlock
}

// savePlanGate writes the gate state for the hook event that changed it, stamping every entry with this
// bushi's generation; a state holding a later generation is left as it is.
func savePlanGate(file, event string, st map[string]planApproval) error {
	old, err := loadPlanGate(file)
	if err == nil {
		if g := laterGeneration(old); g > 0 {
			journalLine(file, event, fmt.Sprintf("state left as it is: written by a newer bushi (generation %d)", g))
			return fmt.Errorf("%s was written by a newer bushi (generation %d): upgrade bushi", file, g)
		}
	}
	for doc, a := range st {
		a.Generation = gateGeneration
		st[doc] = a
	}
	if err == nil {
		journalGate(file, event, old, st)
	}
	data, err := json.Marshal(st)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	_, err = atomicfile.Write(file, data, 0o644)
	return err
}

// journalGate appends one line per document whose gate entry changed to plan-gate.log beside the state. The
// hook log is kept per config directory, so a change written by another session's bushi would go unseen there;
// the journal is shared by every worktree and session of the repository. Prompts are never written.
func journalGate(file, event string, old, st map[string]planApproval) {
	docs := make([]string, 0, len(old)+len(st))
	for doc := range old {
		docs = append(docs, doc)
	}
	for doc := range st {
		if _, ok := old[doc]; !ok {
			docs = append(docs, doc)
		}
	}
	slices.Sort(docs)
	for _, doc := range docs {
		was, wasKnown := old[doc]
		now, known := st[doc]
		var change string
		switch {
		case !wasKnown:
			change = fmt.Sprintf("created, approved %t, fingerprint %s", now.Approved, shortPrint(now.Fingerprint))
		case !known:
			change = "removed"
		default:
			change = strings.Join(gateChanges(was, now), ", ")
		}
		if change != "" {
			journalLine(file, event, doc+": "+change)
		}
	}
}

func gateChanges(was, now planApproval) []string {
	var c []string
	if was.Approved != now.Approved {
		c = append(c, fmt.Sprintf("approved %t -> %t", was.Approved, now.Approved))
	}
	if was.Fingerprint != now.Fingerprint {
		c = append(c, fmt.Sprintf("fingerprint %s -> %s", shortPrint(was.Fingerprint), shortPrint(now.Fingerprint)))
	}
	if was.Core != now.Core {
		c = append(c, fmt.Sprintf("core %s -> %s", shortPrint(was.Core), shortPrint(now.Core)))
	}
	if was.Delivery != now.Delivery {
		c = append(c, fmt.Sprintf("delivery %q -> %q", was.Delivery, now.Delivery))
	}
	if was.Generation != now.Generation {
		c = append(c, fmt.Sprintf("generation %d -> %d", was.Generation, now.Generation))
	}
	if was.Skip != now.Skip {
		c = append(c, fmt.Sprintf("skip %s -> %s", shortPrint(was.Skip), shortPrint(now.Skip)))
	}
	return c
}

// newerStateRefusal decides a plan under a state a newer bushi wrote, which this one reads but never settles
// or saves: a document without a slice plan passes, and so does a plan that state already lets through as it
// stands (skipped, or approved with the same delivery and no substack waiting); anything this bushi would have
// to record first, a plan the state does not hold included, waits for an upgrade.
func newerStateRefusal(a planApproval, known bool, src []byte, name string, g int, again string) string {
	fp := planFingerprint(src)
	if fp == "" {
		return ""
	}
	if known && a.Fingerprint == fp && (a.Skip == fp || a.Approved && taskdoc.FrontmatterValue(src, "delivery") == a.Delivery) {
		if _, waits := substackWaits(a); !waits || finished(src) {
			return ""
		}
	}
	return fmt.Sprintf("the plan gate state for %s was written by a newer bushi (generation %d), so this one cannot record what changed in the plan: upgrade bushi, then %s again.", name, g, again)
}

// laterGeneration returns the highest generation in st above this bushi's, or 0 when there is none.
func laterGeneration(st map[string]planApproval) int {
	g := 0
	for _, a := range st {
		if a.Generation > gateGeneration && a.Generation > g {
			g = a.Generation
		}
	}
	return g
}

func shortPrint(fp string) string {
	if fp == "" {
		return "none"
	}
	return fp[:min(12, len(fp))]
}

func journalLine(file, event, msg string) {
	dir, _ := logDir()
	path := filepath.Join(filepath.Dir(file), "plan-gate.log")
	_ = hooklog.AppendTo(path, time.Now(), event, fmt.Sprintf("plan gate (bushi %s, config %s): %s", Version, dir, msg))
}

// planFingerprint covers the slice numbers with their task IDs, the task IDs and how the plan publishes
// (the effective publish value and the substack ranges), so starting or renaming a slice or writing the Log
// keeps it, and adding a task or slice, moving a task between slices or changing where the plan lands changes
// it; empty when the document has no slices.
// A plan without cuts that publishes at the end hashes as its core.
func planFingerprint(src []byte) string {
	return fingerprint(src, true)
}

// coreFingerprint is planFingerprint without the publishing lines, the whole fingerprint before they existed.
func coreFingerprint(src []byte) string {
	return fingerprint(src, false)
}

func fingerprint(src []byte, publishing bool) string {
	rows := taskdoc.SliceRows(src)
	if len(rows) == 0 {
		return ""
	}
	h := sha256.New()
	for i, ids := range taskdoc.SliceTasks(src) {
		fmt.Fprintf(h, "slice %d %s\n", rows[i].Number, strings.Join(ids, ","))
	}
	for _, t := range taskdoc.Tasks(src) {
		fmt.Fprintf(h, "task %s\n", t.ID)
	}
	if publishing {
		if p := taskdoc.Publish(src); p != "end" {
			fmt.Fprintf(h, "publish %s\n", p)
		}
		if subs, ok := taskdoc.Substacks(src); ok {
			for _, s := range subs {
				fmt.Fprintf(h, "substack %s\n", s)
			}
		}
	}
	return hex.EncodeToString(h.Sum(nil))
}

// recordPlan settles the plan's state after session wrote its task document.
func recordPlan(cwd, doc, session, event string) error {
	doc = realPath(doc)
	src, err := os.ReadFile(doc)
	if err != nil {
		return err
	}
	file, ok := planGateFile(cwd)
	if !ok {
		return nil
	}
	defer lockState(file)()
	st := loadForWrite(file, event)
	prev, known, seeded := planState(st, doc, src)
	a, keep := settle(prev, known, src)
	if keep {
		a = bindBranch(cwd, doc, st, a)
		// A shell command settles the document without having written it, so only a new plan counts as its write.
		if event != "post-tool-use-bash" || !known || prev.Fingerprint != a.Fingerprint {
			a.Session = session
		}
	}
	switch {
	case !keep && !known:
		return nil
	case !keep:
		delete(st, doc)
	case known && !seeded && equalApproval(prev, a):
		return nil
	default:
		st[doc] = a
	}
	return savePlanGate(file, event, st)
}

// settleShellWrite records the current branch's task document after a Bash call, which may have written it
// (a heredoc, sed -i, a script) without the Write or Edit event that records it otherwise; documents of other
// branches are left alone, since a write cannot be told apart from an untouched file.
func settleShellWrite(cwd, session string) bool {
	file, ok := planGateFile(cwd)
	if cwd == "" || !ok {
		return false
	}
	st, err := loadPlanGate(file)
	if err != nil {
		logGate("post-tool-use-bash", err)
		return false
	}
	doc, _, _ := resolvePlan(cwd, st)
	if doc == "" {
		return false
	}
	if err := recordPlan(cwd, doc, session, "post-tool-use-bash"); err != nil {
		logGate("post-tool-use-bash", err)
	}
	return true
}

// planState is the gate state of doc's plan. A document the state does not know, such as a linked
// worktree's copy, starts from the state of another document of the same task (seeded), so a plan the user
// released is released in every copy.
func planState(st map[string]planApproval, doc string, src []byte) (a planApproval, known, seeded bool) {
	if a, ok := st[doc]; ok {
		return a, true, false
	}
	k := sameTask(st, taskdoc.FrontmatterValue(src, "task"))
	if k == "" {
		return planApproval{}, false, false
	}
	a = st[k]
	a.Branches, a.Released = nil, nil
	return a, true, true
}

// sameTask is the first document the gate state knows whose task value is task; empty when none.
func sameTask(st map[string]planApproval, task string) string {
	if task == "" {
		return ""
	}
	keys := make([]string, 0, len(st))
	for k := range st {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	for _, k := range keys {
		if other, err := os.ReadFile(k); err == nil && taskdoc.FrontmatterValue(other, "task") == task {
			return k
		}
	}
	return ""
}

// settle brings a plan's state up to the document: a released plan stays released however it changes, and any
// other waits as the document reads now. Another plan written in its place starts anew. keep is false when the document has no slices and its plan was never
// released.
func settle(a planApproval, known bool, src []byte) (planApproval, bool) {
	fp := planFingerprint(src)
	seen := a.Seen
	if fp == "" {
		a.substackWait = settleSubstack(a.substackWait, seen, src)
		return a, wasReleased(a) || a.Skip != ""
	}
	core, branch := coreFingerprint(src), taskdoc.FrontmatterValue(src, "branch")
	if a.Core != "" && a.Core != core && a.Branch != "" && a.Branch != branch {
		a, known = planApproval{}, false
	}
	a.Seen = lastLogEntry(src)
	if !known {
		seen = a.Seen
	}
	a.Fingerprint, a.Core, a.Branch = fp, core, branch
	switch {
	case wasReleased(a):
		a = release(a, src)
	case a.Skip != "":
		a.Skip = fp
	}
	a.substackWait = settleSubstack(a.substackWait, seen, src)
	return a, true
}

// release marks the plan of a settled state as let through for good.
func release(a planApproval, src []byte) planApproval {
	a.Approved, a.Accepted, a.Delivery = true, a.Fingerprint, taskdoc.FrontmatterValue(src, "delivery")
	if a.Agreed == nil {
		a.Agreed = planOutline(src)
	}
	// The delivery is written after the reply that picks it, so its first value is no change.
	if a.Delivery != "" && !slices.ContainsFunc(a.Agreed, isDelivery) {
		a.Agreed = append(slices.Clone(a.Agreed), deliveryLine+a.Delivery)
	}
	return a
}

// wasReleased reports a plan the user approved once, also one an older bushi revoked when the plan changed.
func wasReleased(a planApproval) bool {
	return a.Approved || a.Delivery != "" || a.Accepted != ""
}

// finished reports a plan whose tasks are all done: its work is over, so it holds nothing back.
func finished(src []byte) bool {
	tasks := taskdoc.Tasks(src)
	for _, t := range tasks {
		if !t.Done {
			return false
		}
	}
	return len(tasks) > 0
}

func equalApproval(x, y planApproval) bool {
	return x.Fingerprint == y.Fingerprint && x.Approved == y.Approved && x.Delivery == y.Delivery &&
		x.Session == y.Session && x.Branch == y.Branch && x.Seen == y.Seen &&
		slices.Equal(x.Branches, y.Branches) && slices.Equal(x.Released, y.Released) && x.Skip == y.Skip && x.Core == y.Core && x.Accepted == y.Accepted && slices.Equal(x.Agreed, y.Agreed) &&
		equalWait(x.substackWait, y.substackWait)
}

var logEntryNumber = regexp.MustCompile(`(?m)^- L([1-9]\d*) `)

func lastLogEntry(src []byte) int {
	last := 0
	for _, m := range logEntryNumber.FindAllSubmatch(src, -1) {
		last = max(last, atoiOr0(string(m[1])))
	}
	return last
}

func atoiOr0(s string) int {
	n, _ := strconv.Atoi(s)
	return n
}

// quotesIn reports whether rest, the text after an entry's opening double quote, quotes one of prompts: the
// whole prompt, or a word-bounded part of at least minQuotedPart characters, whitespace collapsed on both
// sides. The quote ends at any closing double quote on the line, so text the agent adds after it is allowed.
func quotesIn(rest string, prompts []string) bool {
	for i := strings.Index(rest, `"`); i >= 0; {
		if quoted(collapse(rest[:i]), prompts) {
			return true
		}
		j := strings.Index(rest[i+1:], `"`)
		if j < 0 {
			break
		}
		i += j + 1
	}
	return false
}

func quoted(q string, prompts []string) bool {
	if q == "" {
		return false
	}
	for _, p := range prompts {
		p = collapse(p)
		if p == q {
			return true
		}
		if utf8.RuneCountInString(q) < minQuotedPart {
			continue
		}
		for i := strings.Index(p, q); i >= 0; {
			end := i + len(q)
			if !wordRuneBefore(p, i) && !wordRuneAt(p, end) {
				return true
			}
			k := strings.Index(p[i+1:], q)
			if k < 0 {
				break
			}
			i += k + 1
		}
	}
	return false
}

func collapse(s string) string { return strings.Join(strings.Fields(s), " ") }

func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }

func wordRuneBefore(s string, i int) bool {
	r, n := utf8.DecodeLastRuneInString(s[:i])
	return n > 0 && isWordRune(r)
}

func wordRuneAt(s string, i int) bool {
	r, n := utf8.DecodeRuneInString(s[i:])
	return n > 0 && isWordRune(r)
}

// answerPlan releases, whatever the user's prompt says, every waiting plan that session wrote and the plan of
// cwd's branch, and keeps the prompt for the substack that waits for its answer; it releases the branch from its
// plan when the user types releaseWords alone, and lets the plan through when the user types skipWords alone.
// A turn Claude Code starts itself opens with a tag and is never an answer.
func answerPlan(cwd, session, prompt string) error {
	if strings.HasPrefix(strings.TrimSpace(prompt), "<") || strings.TrimSpace(prompt) == "" {
		return nil
	}
	file, ok := planGateFile(cwd)
	if !ok {
		return nil
	}
	defer lockState(file)()
	st := loadForWrite(file, "user-prompt-submit")
	words := collapse(prompt)
	skip, unbind := strings.EqualFold(words, skipWords), strings.EqualFold(words, releaseWords)
	// The skip comes first, so its plan is recorded as skipped rather than approved.
	changed := skip && skipPlan(cwd, st) || unbind && releaseBranch(cwd, st)
	for doc, a := range st {
		if session != "" && a.Session == session && releasePlan(st, doc) {
			changed = true
		}
	}
	if skip || unbind {
		if changed {
			return savePlanGate(file, "user-prompt-submit", st)
		}
		return nil
	}
	doc, _, inherited := resolvePlan(cwd, st)
	src, err := os.ReadFile(doc)
	a, known, _ := planState(st, doc, src)
	if err != nil || !known {
		if inherited || changed {
			return savePlanGate(file, "user-prompt-submit", st)
		}
		return nil
	}
	keepReply(st, doc, a, src, prompt)
	return savePlanGate(file, "user-prompt-submit", st)
}

// keepReply releases the plan of doc, whose state is a, when it waits, and keeps prompt for a substack that waits for
// its answer. A task document written by other means than an Edit or Write is settled first, so that a substack it
// finished keeps this reply.
func keepReply(st map[string]planApproval, doc string, a planApproval, src []byte, prompt string) {
	a, keep := settle(a, true, src)
	if !keep {
		delete(st, doc)
		return
	}
	if r := []rune(prompt); len(r) > keptPromptSize {
		prompt = string(r[:keptPromptSize])
	}
	if _, waits := substackWaits(a); waits {
		a.SubstackPrompts = keepPrompt(a.SubstackPrompts, prompt)
	}
	st[doc] = a
	releasePlan(st, doc)
}

// releasePlan lets the plan of doc, a key of st, through for good when it waits for the user, and reports
// whether it did.
func releasePlan(st map[string]planApproval, doc string) bool {
	src, err := os.ReadFile(doc)
	if err != nil {
		return false
	}
	a, keep := settle(st[doc], true, src)
	if !keep || !planWaiting(a, src) {
		return false
	}
	st[doc] = release(a, src)
	return true
}

// keepPrompt appends prompt to kept, dropping the oldest beyond keptPrompts.
func keepPrompt(kept []string, prompt string) []string {
	kept = append(kept, prompt)
	if len(kept) > keptPrompts {
		kept = kept[len(kept)-keptPrompts:]
	}
	return kept
}

// skipPlan marks the current plan of cwd's branch as let through, as it reads now.
func skipPlan(cwd string, st map[string]planApproval) bool {
	doc, _, _ := resolvePlan(cwd, st)
	return doc != "" && skipDocument(st, doc)
}

// skipDocument marks doc's plan as let through, as it reads now.
func skipDocument(st map[string]planApproval, doc string) bool {
	src, err := os.ReadFile(doc)
	if err != nil {
		return false
	}
	prev, known, _ := planState(st, doc, src)
	a, keep := settle(prev, known, src)
	if !known || !keep {
		return false
	}
	a.Skip = a.Fingerprint
	st[doc] = a
	return true
}

// planRefusal is planCheck for an edit of path; the task documents under .bushi/, the evidence folder under
// the git common directory and paths outside the repository stay editable.
func planRefusal(cwd, dir, session, path string) (problem, error) {
	root, err := gitOutput(cwd, "rev-parse", "--show-toplevel")
	if err != nil || path == "" {
		return problem{}, nil
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(cwd, path)
	}
	root = realPath(root)
	rel, err := filepath.Rel(root, resolveMissing(path))
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || rel == ".bushi" || strings.HasPrefix(rel, ".bushi"+string(filepath.Separator)) {
		return problem{}, nil
	}
	if common, err := commonDir(cwd); err == nil {
		ev, err := filepath.Rel(filepath.Join(realPath(common), "bushi", "evidence"), resolveMissing(path))
		if err == nil && ev != ".." && !strings.HasPrefix(ev, ".."+string(filepath.Separator)) {
			return problem{}, nil
		}
	}
	return planCheck(cwd, dir, session, "edit", "pre-tool-use-edit")
}

// planWaiting reports whether a settled plan waits for the user's reply. A plan of one slice row has no Stacked
// or Chain to pick, so it never waits.
func planWaiting(a planApproval, src []byte) bool {
	return !a.Approved && a.Skip == "" && len(taskdoc.SliceRows(src)) > 1 && !finished(src)
}

// planWaits names the next step, ending with "then <again> again", while the current branch's plan waits
// for the user or a finished substack waits for the user's answer, deliver now or later; empty lets the action
// run, as does the plan gate opt-out. A released plan passes the plan's own refusal only.
func planWaits(cwd, dir, session, again, event string) (string, error) {
	if optedOut(dir, config.OptOutPlanGate) {
		return "", nil
	}
	root, err := gitOutput(cwd, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", nil
	}
	root = realPath(root)
	file, ok := planGateFile(cwd)
	if !ok {
		return "", nil
	}
	defer lockState(file)()
	st, err := loadPlanGate(file)
	if err != nil {
		return "", err
	}
	doc, bound, inherited := resolvePlan(cwd, st)
	if doc == "" {
		return "", nil
	}
	src, err := os.ReadFile(doc)
	if err != nil {
		return "", err
	}
	prev, known, seeded := planState(st, doc, src)
	name := relTo(root, doc)
	if g := laterGeneration(st); g > 0 {
		return newerStateRefusal(prev, known, src, name, g, again), nil
	}
	if !known {
		return "", nil
	}
	// A document written by other means than an Edit or Write is settled here.
	a, keep := settle(prev, known, src)
	if inherited || seeded || !equalApproval(prev, a) {
		if keep {
			st[doc] = a
		} else {
			delete(st, doc)
		}
		// A failed save never opens the gate: the refusal below still holds.
		if err := savePlanGate(file, event, st); err != nil {
			logGate(event, err)
		}
	}
	unbind := ""
	if bound {
		unbind = fmt.Sprintf(" If this branch is not part of that plan, the user can type %q to release it.", releaseWords)
	}
	release := unbind + fmt.Sprintf(" To go ahead without approving this plan, the user can type %q.", skipWords)
	switch {
	case !keep, finished(src), len(taskdoc.SliceRows(src)) < 2 && !a.Approved:
		// The last substack of a finished plan has nothing left to refuse.
		return "", nil
	case planWaiting(a, src):
		rememberPlan(dir, session, root, doc, a.Fingerprint)
		return fmt.Sprintf("the plan in %s waits for the user's approval: show them the plan and ask them in plain text, not the question tool, to approve it and pick Stacked or Chain: only a reply the user types counts, and any reply they type releases it; after it, write delivery: stacked or delivery: chain in its frontmatter, the one you recommended when the reply approves without naming one, then %s again.%s", name, again, release), nil
	}
	if sub, waits := substackWaits(a); waits {
		rememberPlan(dir, session, root, doc, a.Fingerprint)
		if told, err := substackTold(dir, session, doc, sub); err != nil {
			logGate(event, err)
		} else if told {
			return fmt.Sprintf("substack %s in %s is finished and you already asked the user in this session whether to deliver it now or later: do not ask again; stop and wait for their answer, then add the Log entry - L<n> <date> approval: substack %s: \"<their reply, word for word>\", then %s again.%s", sub, name, sub, again, unbind), nil
		}
		return fmt.Sprintf("substack %s in %s is finished and the user has not said whether to deliver it now or later: run its evidence pass if it has not run, then ask them in one line; after their answer, add the Log entry - L<n> <date> approval: substack %s: \"<their reply, word for word>\", then %s again.%s", sub, name, sub, again, unbind), nil
	}
	return "", nil
}

// GuardEdit refuses an Edit, Write or NotebookEdit of Bushi's state (stateAreas), one inside a
// bushi-writer outside its edit surfaces (surfaceRefusal), and one inside the repository while the current branch's slice plan waits for the user's approval and strategy; the task
// documents under .bushi/ stay editable.
// An internal error lets the edit run and is logged.
func GuardEdit(input agents.Event) (agents.Decision, error) {
	return GuardEdits([]agents.Event{input})
}

// GuardEdits is GuardEdit for one call that touches several files, an event for each: the first refusal refuses it
// all. Bushi's state comes first for every file, and the files share their git queries: a host stops waiting for an
// answer after a while, so a large call must not run out that time.
func GuardEdits(inputs []agents.Event) (agents.Decision, error) {
	if len(inputs) == 0 {
		return agents.Decision{}, nil
	}
	defer begin(inputs[0])()
	// A refusal below must still leave the plan on record.
	settled := map[string]bool{}
	for _, input := range inputs {
		if home := editHome(input.Cwd, cmp.Or(input.Tool.FilePath, input.Tool.NotebookPath)); !settled[home] {
			settled[home] = true
			settleOutside(input.Cwd, home)
		}
	}
	secret := secretFiles(inputs[0].Cwd)
	var notices []problem
	for _, check := range []func(input agents.Event, path, home string) problem{
		// The session's own state needs no git call per file, which finding another repository's may.
		func(input agents.Event, path, _ string) problem {
			if !isState(stateAreas(input.Cwd, input.StateDir), resolveMissing(joinDir(input.Cwd, path))) {
				return problem{}
			}
			return problem{ruleBushiState, editStateRefusal(input.Cwd, input.StateDir, path)}
		},
		func(input agents.Event, path, _ string) problem {
			return problem{ruleBushiState, editStateRefusal(input.Cwd, input.StateDir, path)}
		},
		func(input agents.Event, path, _ string) problem {
			if hostOf(input).OwnFileRules {
				return problem{}
			}
			return secretProblem(secret, input.Cwd, path)
		},
		func(input agents.Event, path, _ string) problem {
			return problem{ruleWriterSurfaces, surfaceRefusal(input, path)}
		},
		func(input agents.Event, path, home string) problem {
			p, err := planRefusal(home, input.StateDir, input.SessionID, joinDir(input.Cwd, path))
			if err != nil {
				logGate("pre-tool-use-edit", err)
				return problem{}
			}
			return mainThread(input, []problem{p})[0]
		},
	} {
		for _, input := range inputs {
			path := cmp.Or(input.Tool.FilePath, input.Tool.NotebookPath)
			home := editHome(input.Cwd, path)
			p := check(input, path, home)
			if p.text == "" {
				continue
			}
			problems, noted := byLevel(input.StateDir, []problem{p})
			// The plan is the last check, so a notice of it means the edit runs.
			notePlanChange("pre-tool-use-edit", problems, noted, home)
			if len(problems) > 0 {
				return deny(input, "pre-tool-use-edit", rulesOf(problems), refusal(stamp("%s", p.text)))
			}
			for _, n := range noted {
				if !slices.Contains(notices, n) {
					notices = append(notices, n)
				}
			}
		}
	}
	return agents.Decision{Context: notify(inputs[0], "pre-tool-use-edit", notices)}, nil
}

// resolveMissing resolves symlinks through the nearest existing ancestor of path, for a file a Write is
// about to create in directories that do not exist yet.
func resolveMissing(path string) string {
	path = filepath.Clean(path)
	var tail []string
	for dir := path; ; dir = filepath.Dir(dir) {
		if r, err := filepath.EvalSymlinks(dir); err == nil {
			return filepath.Join(append([]string{r}, tail...)...)
		}
		if filepath.Dir(dir) == dir {
			return path
		}
		tail = append([]string{filepath.Base(dir)}, tail...)
	}
}

func logGate(event string, err error) {
	if dir, derr := logDir(); derr == nil {
		_ = hooklog.Append(dir, time.Now(), event, "plan gate: "+err.Error())
	}
}
