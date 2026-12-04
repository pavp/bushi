package claude

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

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
}

const (
	keptPrompts    = 20
	keptPromptSize = 2000
	minQuotedPart  = 15
	// skipWords, typed by the user alone, let the current plan through without approval until it changes.
	skipWords = "bushi skip plan"
)

// planGateFile lives in the common git directory, keyed by task document path, so every worktree shares it.
func planGateFile(dir string) (string, bool) {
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

func savePlanGate(file string, st map[string]planApproval) error {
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

// planFingerprint covers the slice rows without their start sha, the task IDs, and after:, threads: and
// ## Slices when present, so starting a slice or writing the Log keeps it, and adding a task, a slice, a
// dependency, a thread set or a slice's files changes it; empty when the document has no slices.
func planFingerprint(src []byte) string {
	rows := taskdoc.SliceRows(src)
	if len(rows) == 0 {
		return ""
	}
	h := sha256.New()
	for i, ids := range taskdoc.SliceTasks(src) {
		fmt.Fprintf(h, "slice %d %s %s\n", rows[i].Number, rows[i].Name, strings.Join(ids, ","))
	}
	for _, t := range taskdoc.Tasks(src) {
		fmt.Fprintf(h, "task %s\n", t.ID)
	}
	// Hashed only when present, so a plan written before these existed keeps the approval it has.
	for _, key := range []string{"after", "threads"} {
		if v := taskdoc.FrontmatterValue(src, key); v != "" {
			fmt.Fprintf(h, "%s %s\n", key, v)
		}
	}
	surfaces := taskdoc.SliceSurfaces(src)
	for _, n := range slices.Sorted(maps.Keys(surfaces)) {
		fmt.Fprintf(h, "surface %d %s\n", n, surfaceText(surfaces[n]))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// recordPlan settles the plan's state after a write of its task document.
func recordPlan(cwd, doc string) error {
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
	st := loadForWrite(file, "post-tool-use")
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
	return savePlanGate(file, st)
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
	switch {
	case !known:
		a = planApproval{Fingerprint: fp, Mark: last}
	case a.Fingerprint != fp:
		a = planApproval{Fingerprint: fp, Delivery: a.Delivery, Mark: a.Seen, Branches: a.Branches, Released: a.Released}
	}
	a.Seen = last
	// A thread's plan is approved only from the coordinator's (ApproveThread), never from a reply typed in the thread.
	thread := taskdoc.FrontmatterValue(src, "thread") != ""
	if !thread && (!a.Approved || delivery != a.Delivery) && (delivery == "stacked" || delivery == "chain") && quotesAPrompt(src, a) {
		a.Approved, a.Delivery, a.Prompts, a.Mark = true, delivery, nil, last
	}
	return a, true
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
		slices.Equal(x.Branches, y.Branches) && slices.Equal(x.Released, y.Released) && x.Skip == y.Skip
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
		if atoiOr0(string(m[1])) <= a.Mark {
			continue
		}
		rest := string(m[2])
		for i := strings.Index(rest, `"`); i >= 0; {
			if quoted(collapse(rest[:i]), a.Prompts) {
				return true
			}
			j := strings.Index(rest[i+1:], `"`)
			if j < 0 {
				break
			}
			i += j + 1
		}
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
			return savePlanGate(file, st)
		}
		return nil
	case strings.EqualFold(words, skipWords):
		if skipPlan(cwd, st) {
			return savePlanGate(file, st)
		}
		return nil
	}
	doc, _, inherited := resolvePlan(cwd, st)
	a, known := st[doc]
	if !known {
		if inherited {
			return savePlanGate(file, st)
		}
		return nil
	}
	if r := []rune(prompt); len(r) > keptPromptSize {
		prompt = string(r[:keptPromptSize])
	}
	a.Prompts = append(a.Prompts, prompt)
	if len(a.Prompts) > keptPrompts {
		a.Prompts = a.Prompts[len(a.Prompts)-keptPrompts:]
	}
	st[doc] = a
	return savePlanGate(file, st)
}

// skipPlan marks the current plan of cwd's branch as let through, as it reads now.
func skipPlan(cwd string, st map[string]planApproval) bool {
	doc, _, _ := resolvePlan(cwd, st)
	if doc == "" {
		return false
	}
	src, err := os.ReadFile(doc)
	// Only the coordinator approves a thread's plan, so the user's skip is refused there too.
	if err != nil || taskdoc.FrontmatterValue(src, "thread") != "" {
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

// planRefusal is planWaits for an edit of path, and inside a thread, threadFilesRefusal; the task documents
// under .bushi/ and paths outside the repository stay editable.
func planRefusal(cwd, path string) (string, error) {
	root, err := gitOutput(cwd, "rev-parse", "--show-toplevel")
	if err != nil || path == "" {
		return "", nil
	}
	if !filepath.IsAbs(path) {
		path = filepath.Join(cwd, path)
	}
	root = trueCase(realPath(root))
	rel, err := filepath.Rel(root, resolveMissing(path))
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) || rel == ".bushi" || strings.HasPrefix(rel, ".bushi"+string(filepath.Separator)) {
		return "", nil
	}
	if reason, err := planWaits(cwd, "edit", "pre-tool-use-edit"); reason != "" || err != nil {
		return reason, err
	}
	return threadFilesRefusal(cwd, filepath.ToSlash(rel))
}

// planWaits names the next step, ending with "then <again> again", while the current branch's plan waits
// for the user, or the delivery value differs from the strategy the user picked; empty lets the action
// run, as does the plan gate opt-out and a plan the user let through with skipWords.
func planWaits(cwd, again, event string) (string, error) {
	if optedOut(config.OptOutPlanGate) {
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
		if err := savePlanGate(file, st); err != nil {
			logGate(event, err)
		}
	}
	delivery := taskdoc.FrontmatterValue(src, "delivery")
	name := relTo(root, doc)
	release := ""
	if bound {
		release = fmt.Sprintf(" If this branch is not part of that plan, the user can type %q to release it.", releaseWords)
	}
	release += fmt.Sprintf(" To go ahead without approving this plan, the user can type %q.", skipWords)
	const entry = `add the Log entry - L<n> <date> approval: "<their reply, word for word>"`
	switch {
	case !keep || a.Skip == a.Fingerprint || a.Approved && delivery == a.Delivery:
		return "", nil
	case finished(src) && (a.Approved || a.Delivery == ""):
		// A plan that changed since its approval still waits, done or not: its new tasks may be marked done.
		return "", nil
	case taskdoc.FrontmatterValue(src, "thread") != "":
		return fmt.Sprintf("the plan in %s belongs to a thread, and only the coordinator approves a thread's plan; a thread never approves a change to it: log the user's request word for word, stop, and tell the user it goes to the coordinator, which shows the change and asks them.", name), nil
	case a.Approved && delivery == "":
		return fmt.Sprintf("the user approved delivery: %s, but %s has no delivery line: add delivery: %s to its frontmatter, then %s again.%s", a.Delivery, name, a.Delivery, again, release), nil
	case a.Approved:
		return fmt.Sprintf("the user approved delivery: %s, but %s says delivery: %s: write delivery: %s back, or ask the user to change it and %s, then %s again.%s", a.Delivery, name, delivery, a.Delivery, entry, again, release), nil
	case a.Delivery != "":
		return fmt.Sprintf("the plan in %s changed since the user approved it: show them what changed and ask them to approve it; after their answer, %s, then %s again.%s", name, entry, again, release), nil
	}
	return fmt.Sprintf("the plan in %s waits for the user's approval: show them the plan and ask them to approve it and pick Stacked or Chain; after their answer, write delivery: stacked or delivery: chain in its frontmatter and %s, then %s again.%s", name, entry, again, release), nil
}

// PreToolUseEdit refuses an Edit, Write or NotebookEdit inside the repository while the current branch's
// slice plan waits for the user's approval and strategy; the task documents under .bushi/ stay editable.
// An internal error lets the edit run and is logged.
func PreToolUseEdit(in io.Reader, out io.Writer) error {
	var input hookInput
	if err := json.NewDecoder(in).Decode(&input); err != nil {
		return err
	}
	path := input.ToolInput.FilePath
	if path == "" {
		path = input.ToolInput.NotebookPath
	}
	reason, err := planRefusal(input.Cwd, path)
	if err != nil {
		logGate("pre-tool-use-edit", err)
		return nil
	}
	if reason == "" {
		return nil
	}
	return json.NewEncoder(out).Encode(hookOutput{HookSpecificOutput: &hookSpecific{
		HookEventName: "PreToolUse", PermissionDecision: "deny", PermissionDecisionReason: limit(stamp("%s", reason)),
	}})
}

// resolveMissing resolves symlinks through the nearest existing ancestor of path, for a file a Write is
// about to create in directories that do not exist yet, following a link whose target is missing to where
// a write through it would land, and spells the existing part as its directories list it.
func resolveMissing(path string) string {
	for hops := 0; ; hops++ {
		r, tail := existingAncestor(filepath.Clean(path))
		if len(tail) == 0 {
			return trueCase(r)
		}
		target, err := os.Readlink(filepath.Join(r, tail[0]))
		if err != nil || hops == 40 {
			return filepath.Join(append([]string{trueCase(r)}, tail...)...)
		}
		if !filepath.IsAbs(target) {
			target = filepath.Join(r, target)
		}
		path = filepath.Join(append([]string{target}, tail[1:]...)...)
	}
}

// existingAncestor returns the nearest existing ancestor of path, symlinks resolved, and the names below it.
func existingAncestor(path string) (string, []string) {
	var tail []string
	for dir := path; ; dir = filepath.Dir(dir) {
		if r, err := filepath.EvalSymlinks(dir); err == nil {
			return r, tail
		}
		if filepath.Dir(dir) == dir {
			return path, nil
		}
		tail = append([]string{filepath.Base(dir)}, tail...)
	}
}

// trueCase spells an existing absolute path as its directories list it, so on a case-insensitive file
// system another spelling of the same file compares as the file it names.
func trueCase(p string) string {
	sep := string(filepath.Separator)
	if !filepath.IsAbs(p) {
		return p
	}
	out := sep
	for _, name := range strings.Split(strings.TrimPrefix(p, sep), sep) {
		if name != "" {
			out = filepath.Join(out, listedName(out, name))
		}
	}
	return out
}

// listedName is the entry of dir that is the same file as dir/name: name itself when listed, else an
// entry differing only in case.
func listedName(dir, name string) string {
	want, err := os.Lstat(filepath.Join(dir, name))
	if err != nil {
		return name
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return name
	}
	for _, e := range entries {
		if e.Name() == name {
			return name
		}
	}
	for _, e := range entries {
		if strings.EqualFold(e.Name(), name) {
			if info, err := os.Lstat(filepath.Join(dir, e.Name())); err == nil && os.SameFile(info, want) {
				return e.Name()
			}
		}
	}
	return name
}

func logGate(event string, err error) {
	if dir, derr := configDir(); derr == nil {
		_ = hooklog.Append(dir, time.Now(), event, "plan gate: "+err.Error())
	}
}
