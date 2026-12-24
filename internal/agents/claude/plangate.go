package claude

import (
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
	Approved    bool   `json:"approved"`
	// Delivery is the value approved last, kept across later plan changes.
	Delivery string `json:"delivery,omitempty"`
	// Mark is the last Log entry number when the plan started waiting; only a later approval entry counts.
	Mark int `json:"mark,omitempty"`
	// Seen is the last Log entry number the gate read, so a change starts waiting from the entries before it.
	Seen int `json:"seen,omitempty"`
	// Prompts are the user's own prompts since the plan last changed, the only words an approval may quote.
	Prompts []string `json:"prompts,omitempty"`
	// Branches are the branches bound to this plan besides the ones its document owns by name.
	Branches []string `json:"branches,omitempty"`
	// Released are branches the user released from this plan; they are never bound again.
	Released []string `json:"released,omitempty"`
	// Skip is the fingerprint the user let through without approval by typing skipWords.
	Skip string `json:"skip,omitempty"`
	// Core is the fingerprint of the tasks and slices alone; a state saved before it existed has none.
	Core string `json:"core,omitempty"`
	// Accepted is the fingerprint the user approved last; the plan is approved again when it returns to it.
	Accepted string `json:"accepted,omitempty"`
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
	// skipWords, typed by the user alone, let the current plan through without approval until it changes.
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
		logRevoked(old, st)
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

// logRevoked writes one hook log line for each plan the saved state had approved and st no longer does, so a
// refusal the user did not expect can be traced to the write that revoked the approval.
func logRevoked(old, st map[string]planApproval) {
	for doc, was := range old {
		if now, ok := st[doc]; was.Approved && ok && !now.Approved {
			logGate("approval", fmt.Errorf("approval reset for %s: fingerprint %s -> %s (bushi %s)", doc, was.Fingerprint, now.Fingerprint, Version))
		}
	}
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
	if !was.Approved && now.Approved && was.Accepted == now.Fingerprint {
		c = append(c, "restored: back to the plan the user approved last")
	}
	if was.Mark != now.Mark {
		c = append(c, fmt.Sprintf("mark %d -> %d", was.Mark, now.Mark))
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
	if _, keep := settle(a, known, src); !keep {
		return ""
	}
	fp := planFingerprint(src)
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
	return fingerprint(src, true, false)
}

// coreFingerprint is planFingerprint without the publishing lines, the whole fingerprint before they existed.
func coreFingerprint(src []byte) string {
	return fingerprint(src, false, false)
}

// fingerprint hashes the plan; named adds the slice names, as fingerprints did before a rename kept approval.
func fingerprint(src []byte, publishing, named bool) string {
	rows := taskdoc.SliceRows(src)
	if len(rows) == 0 {
		return ""
	}
	h := sha256.New()
	for i, ids := range taskdoc.SliceTasks(src) {
		if named {
			fmt.Fprintf(h, "slice %d %s %s\n", rows[i].Number, rows[i].Name, strings.Join(ids, ","))
		} else {
			fmt.Fprintf(h, "slice %d %s\n", rows[i].Number, strings.Join(ids, ","))
		}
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

// recordPlan settles the plan's state after a write of its task document.
func recordPlan(cwd, doc, event string) error {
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
func settleShellWrite(cwd string) {
	file, ok := planGateFile(cwd)
	if cwd == "" || !ok {
		return
	}
	st, err := loadPlanGate(file)
	if err != nil {
		logGate("post-tool-use-bash", err)
		return
	}
	if doc, _, _ := resolvePlan(cwd, st); doc != "" {
		if err := recordPlan(cwd, doc, "post-tool-use-bash"); err != nil {
			logGate("post-tool-use-bash", err)
		}
	}
}

// planState is the gate state of doc's plan. A document the state does not know, such as a linked
// worktree's copy, starts from the state of another document of the same task (seeded), so its plan is
// approved where the copy's plan matches and changed since approval where it does not.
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

// settle brings a plan's state up to the document: a changed plan waits again; a waiting plan is approved,
// and an approved plan takes a new delivery value, by an approval entry newer than the wait or the last
// approval that quotes one of the user's prompts, with delivery set. keep is false when the document has no
// slices.
func settle(a planApproval, known bool, src []byte) (planApproval, bool) {
	fp := planFingerprint(src)
	if fp == "" {
		return planApproval{}, false
	}
	last := lastLogEntry(src)
	delivery := taskdoc.FrontmatterValue(src, "delivery")
	seen := a.Seen
	core := coreFingerprint(src)
	if known && a.Core != core {
		a = adoptFingerprint(a, src, core, fp)
	}
	switch {
	case !known:
		a = planApproval{Fingerprint: fp, Core: core, Mark: last}
		seen = last
	case a.Fingerprint != fp && !a.Approved && a.Core == core:
		// Only how the plan publishes changed while it waits: the reply the user gives next approves it as written.
		a.Fingerprint = fp
	case a.Fingerprint != fp:
		accepted := a.Accepted
		if a.Approved {
			accepted = a.Fingerprint
		}
		a = planApproval{Fingerprint: fp, Core: core, Delivery: a.Delivery, Mark: a.Seen, Accepted: accepted, Branches: a.Branches, Released: a.Released, substackWait: a.substackWait}
	}
	// A plan written back to the one the user approved last, such as after a task line that briefly failed to
	// parse or a reverted publish change, needs no new approval.
	if !a.Approved && a.Accepted == fp && a.Delivery != "" {
		a.Approved, a.Prompts, a.Mark = true, nil, last
	}
	a.Seen = last
	a.substackWait = settleSubstack(a.substackWait, seen, src)
	if (!a.Approved || delivery != a.Delivery) && (delivery == "stacked" || delivery == "chain") && quotesAPrompt(src, a) {
		a.Approved, a.Delivery, a.Prompts, a.Mark, a.Accepted = true, delivery, nil, last, a.Fingerprint
	}
	return a, true
}

// adoptFingerprint carries a state saved by an earlier fingerprint (before it covered publishing, or while it
// hashed slice names) over to the current one when the document still matches the plan it recorded, so an
// upgrade alone never reads as a changed plan.
func adoptFingerprint(a planApproval, src []byte, core, fp string) planApproval {
	old := a.Fingerprint
	switch {
	case a.Core == "" && (old == core || old == fingerprint(src, false, true)):
	case a.Core != "" && a.Core == fingerprint(src, false, true) && old == fingerprint(src, true, true):
	default:
		return a
	}
	if a.Skip == old {
		a.Skip = fp
	}
	if a.Accepted == old {
		a.Accepted = fp
	}
	a.Fingerprint, a.Core = fp, core
	return a
}

// finished reports a plan whose tasks are all done: its work is over, so unless it changed since the user
// approved it, it holds nothing back.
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
		x.Mark == y.Mark && x.Seen == y.Seen && slices.Equal(x.Prompts, y.Prompts) &&
		slices.Equal(x.Branches, y.Branches) && slices.Equal(x.Released, y.Released) && x.Skip == y.Skip && x.Core == y.Core && x.Accepted == y.Accepted &&
		equalWait(x.substackWait, y.substackWait)
}

var (
	logEntryNumber = regexp.MustCompile(`(?m)^- L([1-9]\d*) `)
	approvalEntry  = regexp.MustCompile(`(?m)^- L([1-9]\d*) \d{4}-\d{2}-\d{2} approval(?: \[[^\]]*\])?: "(.*)$`)
)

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

// quotesAPrompt reports whether an approval entry after the wait's mark quotes a stored prompt: the whole
// prompt, or a word-bounded part of at least minQuotedPart characters, whitespace collapsed on both sides.
// The quote ends at any closing double quote on the line, so text the agent adds after it is allowed.
func quotesAPrompt(src []byte, a planApproval) bool {
	for _, m := range approvalEntry.FindAllSubmatch(src, -1) {
		if atoiOr0(string(m[1])) > a.Mark && quotesIn(string(m[2]), a.Prompts) {
			return true
		}
	}
	return false
}

// quotesIn reports whether rest, the text after an entry's opening double quote, quotes one of prompts up
// to one of its closing double quotes.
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

// answerPlan keeps the user's prompt for the plan of cwd's branch, the words an approval entry may quote,
// and apart from those for the substack that waits for its answer,
// releases the branch from its plan when the user types releaseWords alone, and lets the plan through
// when the user types skipWords alone. A turn Claude Code starts itself opens with a tag and is never kept.
func answerPlan(cwd, prompt string) error {
	if strings.HasPrefix(strings.TrimSpace(prompt), "<") || strings.TrimSpace(prompt) == "" {
		return nil
	}
	file, ok := planGateFile(cwd)
	if !ok {
		return nil
	}
	defer lockState(file)()
	st := loadForWrite(file, "user-prompt-submit")
	switch words := collapse(prompt); {
	case strings.EqualFold(words, releaseWords):
		if releaseBranch(cwd, st) {
			return savePlanGate(file, "user-prompt-submit", st)
		}
		return nil
	case strings.EqualFold(words, skipWords):
		if skipPlan(cwd, st) {
			return savePlanGate(file, "user-prompt-submit", st)
		}
		return nil
	}
	doc, _, inherited := resolvePlan(cwd, st)
	a, known := st[doc]
	if !known {
		if inherited {
			return savePlanGate(file, "user-prompt-submit", st)
		}
		return nil
	}
	// A task document written by other means than an Edit or Write is settled first, so that a substack it
	// finished keeps this reply.
	if src, err := os.ReadFile(doc); err == nil {
		var keep bool
		if a, keep = settle(a, true, src); !keep {
			delete(st, doc)
			return savePlanGate(file, "user-prompt-submit", st)
		}
	}
	if r := []rune(prompt); len(r) > keptPromptSize {
		prompt = string(r[:keptPromptSize])
	}
	a.Prompts = keepPrompt(a.Prompts, prompt)
	if _, waits := substackWaits(a); waits {
		a.SubstackPrompts = keepPrompt(a.SubstackPrompts, prompt)
	}
	st[doc] = a
	return savePlanGate(file, "user-prompt-submit", st)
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
	if doc == "" {
		return false
	}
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

// planRefusal is planWaits for an edit of path; the task documents under .bushi/, the evidence folder under
// the git common directory and paths outside the repository stay editable.
func planRefusal(cwd, dir, session, path string) (string, error) {
	root, err := gitOutput(cwd, "rev-parse", "--show-toplevel")
	if err != nil || path == "" {
		return "", nil
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(cwd, path)
	}
	root = realPath(root)
	rel, err := filepath.Rel(root, resolveMissing(path))
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || rel == ".bushi" || strings.HasPrefix(rel, ".bushi"+string(filepath.Separator)) {
		return "", nil
	}
	if common, err := commonDir(cwd); err == nil {
		ev, err := filepath.Rel(filepath.Join(realPath(common), "bushi", "evidence"), resolveMissing(path))
		if err == nil && ev != ".." && !strings.HasPrefix(ev, ".."+string(filepath.Separator)) {
			return "", nil
		}
	}
	return planWaits(cwd, dir, session, "edit", "pre-tool-use-edit")
}

// oneSliceUnapproved reports a never-approved plan of one slice row: it has no Stacked or Chain to pick, so it
// never waits, while a plan approved with more slices and trimmed to one still does.
func oneSliceUnapproved(a planApproval, src []byte) bool {
	return len(taskdoc.SliceRows(src)) < 2 && !a.Approved && a.Delivery == ""
}

// planWaits names the next step, ending with "then <again> again", while the current branch's plan waits
// for the user, the delivery value differs from the strategy the user picked, or a finished substack waits
// for the user's answer, deliver now or later; empty lets the action run, as does the plan gate opt-out. A
// plan the user let through with skipWords passes the plan's own refusals only.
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
	delivery := taskdoc.FrontmatterValue(src, "delivery")
	unbind := ""
	if bound {
		unbind = fmt.Sprintf(" If this branch is not part of that plan, the user can type %q to release it.", releaseWords)
	}
	release := unbind + fmt.Sprintf(" To go ahead without approving this plan, the user can type %q.", skipWords)
	const entry = `add the Log entry - L<n> <date> approval: "<their reply, word for word>"`
	switch {
	case !keep:
		return "", nil
	case oneSliceUnapproved(a, src):
		return "", nil
	case finished(src) && (a.Approved || a.Delivery == "" || a.Skip == a.Fingerprint):
		// A plan that changed since its approval still waits, done or not: its new tasks may be marked done.
		// Its last substack has nothing left to refuse.
		return "", nil
	case a.Skip == a.Fingerprint || a.Approved && delivery == a.Delivery:
	case a.Approved && delivery == "":
		return fmt.Sprintf("the user approved delivery: %s, but %s has no delivery line: add delivery: %s to its frontmatter, then %s again.%s", a.Delivery, name, a.Delivery, again, release), nil
	case a.Approved:
		return fmt.Sprintf("the user approved delivery: %s, but %s says delivery: %s: write delivery: %s back, or ask the user to change it and %s, then %s again.%s", a.Delivery, name, delivery, a.Delivery, entry, again, release), nil
	case a.Delivery != "" && a.Accepted != "" && len(taskdoc.UnreadTasks(src)) > 0:
		// An unreadable task line drops its task from the plan; fixed, the plan may match the approved one again.
		return fmt.Sprintf("%s has a task line bushi cannot read, so its plan no longer matches the one the user approved: %q. Fix it first (bushi task check %s names the form); once the plan matches the approved one again, the gate lets it through by itself, without asking the user. If the plan still differs after that, show the user what changed and ask them to approve it; after their answer, %s, then %s again.%s", name, taskdoc.UnreadTasks(src)[0], name, entry, again, release), nil
	case a.Delivery != "":
		return fmt.Sprintf("the plan in %s changed since the user approved it: show them what changed and ask them to approve it; after their answer, %s, then %s again.%s", name, entry, again, release), nil
	default:
		return fmt.Sprintf("the plan in %s waits for the user's approval: show them the plan and ask them in plain text, not the question tool, to approve it and pick Stacked or Chain: only a reply the user types counts; after their answer, write delivery: stacked or delivery: chain in its frontmatter and %s, then %s again.%s", name, entry, again, release), nil
	}
	if sub, waits := substackWaits(a); waits {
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
	defer begin(input)()
	path := input.Tool.FilePath
	if path == "" {
		path = input.Tool.NotebookPath
	}
	var notices []problem
	for _, check := range []func() problem{
		func() problem { return problem{ruleBushiState, editStateRefusal(input.Cwd, input.StateDir, path)} },
		func() problem { return problem{ruleWriterSurfaces, surfaceRefusal(input, path)} },
		func() problem {
			reason, err := planRefusal(input.Cwd, input.StateDir, input.SessionID, path)
			if err != nil {
				logGate("pre-tool-use-edit", err)
				return problem{}
			}
			return problem{rulePlanGate, reason}
		},
	} {
		p := check()
		if p.text == "" {
			continue
		}
		problems, noted := byLevel(input.StateDir, []problem{p})
		if len(problems) > 0 {
			return deny(input, "pre-tool-use-edit", rulesOf(problems), refusal(stamp("%s", p.text)))
		}
		notices = append(notices, noted...)
	}
	return agents.Decision{Context: notify(input, "pre-tool-use-edit", notices)}, nil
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
