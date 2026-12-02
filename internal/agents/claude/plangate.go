package claude

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/pavp/bushi/internal/atomicfile"
	"github.com/pavp/bushi/internal/hooklog"
	"github.com/pavp/bushi/internal/taskdoc"
)

// planApproval is what the gate knows about one task document's slice plan.
type planApproval struct {
	Fingerprint string `json:"fingerprint"`
	Approved    bool   `json:"approved"`
	// Delivery is the strategy the user's own words picked, kept across later plan changes.
	Delivery string `json:"delivery,omitempty"`
}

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

// planFingerprint covers the slice rows without their start sha and the task IDs, so starting a slice or
// writing the Log keeps it, and adding a task or slice changes it; empty when the document has no slices.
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
	return hex.EncodeToString(h.Sum(nil))
}

// recordPlan stores a changed plan as waiting for the user, keeping the strategy the user already picked.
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
	st := loadForWrite(file, "post-tool-use")
	fp := planFingerprint(src)
	prev, known := st[doc]
	switch {
	case fp == "":
		if !known {
			return nil
		}
		delete(st, doc)
	case known && prev.Fingerprint == fp:
		return nil
	default:
		st[doc] = planApproval{Fingerprint: fp, Delivery: prev.Delivery}
	}
	return savePlanGate(file, st)
}

var (
	strategyWord = regexp.MustCompile(`\b(stacked|chain)\b`)
	harmless     = regexp.MustCompile(`\b(no problem|no worries|no hay problema|sin problema|why not)\b`)
	vetoWord     = regexp.MustCompile(`\b(no|not|nope|dont|don't|never|nunca|tampoco|todavia|aun|espera|wait|stop|para|cambia|change|quita|remove)\b`)
	affirmative  = regexp.MustCompile(`\b(yes|yep|ok|okay|vale|dale|listo|perfecto|adelante|apruebo|aprobado|approved?|agreed?|lgtm|proceed|continua|go ahead|de acuerdo|me parecen? bien|sounds good|looks good|vamos|no problem|no worries|no hay problema|sin problema)\b|^si\b|\bsi\s*([,.!]|$)`)
	unaccent     = strings.NewReplacer("á", "a", "é", "e", "í", "i", "ó", "o", "ú", "u", "ü", "u")
)

// clearReply reports whether a normalized prompt asks nothing and vetoes nothing, so it may carry a strategy.
func clearReply(p string) bool {
	return !strings.ContainsAny(p, "?¿") && !vetoWord.MatchString(harmless.ReplaceAllString(p, ""))
}

// pickedStrategy returns stacked or chain when the prompt names exactly one of them.
func pickedStrategy(prompt string) string {
	picked := ""
	for _, m := range strategyWord.FindAllString(prompt, -1) {
		w := strings.ToLower(m)
		if picked != "" && picked != w {
			return ""
		}
		picked = w
	}
	return picked
}

// answerPlan approves the current branch's waiting plan on a clear yes from the user: no question, no veto
// word and an affirmative. The first approval also needs a strategy; a later one keeps the strategy already
// picked unless the reply picks again. A turn Claude Code starts itself opens with a tag and never counts.
func answerPlan(cwd, prompt string) error {
	if strings.HasPrefix(strings.TrimSpace(prompt), "<") {
		return nil
	}
	p := unaccent.Replace(strings.ToLower(strings.TrimSpace(prompt)))
	if !clearReply(p) {
		return nil
	}
	doc := realPath(branchDocument(cwd))
	file, ok := planGateFile(cwd)
	if doc == "" || !ok {
		return nil
	}
	st := loadForWrite(file, "user-prompt-submit")
	a, known := st[doc]
	if !known {
		return nil
	}
	if w := pickedStrategy(p); w != "" {
		a.Delivery = w
	}
	if a.Approved || a.Delivery == "" || !affirmative.MatchString(p) {
		st[doc] = a
		return savePlanGate(file, st)
	}
	a.Approved = true
	st[doc] = a
	return savePlanGate(file, st)
}

// planRefusal names the next step while the current branch's plan waits for the user, or the delivery
// value differs from the strategy the user picked; empty lets the edit run.
func planRefusal(cwd, path string) (string, error) {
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
	doc := branchDocument(cwd)
	file, ok := planGateFile(cwd)
	if doc == "" || !ok {
		return "", nil
	}
	doc = realPath(doc)
	st, err := loadPlanGate(file)
	if err != nil {
		return "", err
	}
	a, known := st[doc]
	if !known {
		return "", nil
	}
	src, err := os.ReadFile(doc)
	if err != nil {
		return "", err
	}
	name, _ := filepath.Rel(root, doc)
	fp := planFingerprint(src)
	switch {
	case fp == "":
		return "", nil
	case (a.Fingerprint != fp || !a.Approved) && a.Delivery != "":
		return fmt.Sprintf("the plan in %s waits for the user's approval: show them what changed in it and ask them to approve it (a reply such as \"si\"); edits resume after their answer.", name), nil
	case a.Fingerprint != fp || !a.Approved:
		return fmt.Sprintf("the plan in %s waits for the user's approval: show them the plan and ask them to approve it and pick Stacked or Chain (a reply such as \"si, stacked\"); edits resume after their answer.", name), nil
	}
	if d := taskdoc.FrontmatterValue(src, "delivery"); d == "" {
		return fmt.Sprintf("the user chose %s, but %s has no delivery line: add delivery: %s to its frontmatter, then edit again.", a.Delivery, name, a.Delivery), nil
	} else if d != a.Delivery {
		return fmt.Sprintf("the user chose %s, but %s says delivery: %s: write delivery: %s in it, then edit again.", a.Delivery, name, d, a.Delivery), nil
	}
	return "", nil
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
	if dir, derr := configDir(); derr == nil {
		_ = hooklog.Append(dir, time.Now(), event, "plan gate: "+err.Error())
	}
}
