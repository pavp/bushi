package claude

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/pavp/bushi/internal/check"
	"github.com/pavp/bushi/internal/config"
	"github.com/pavp/bushi/internal/content"
	"github.com/pavp/bushi/internal/engram"
	"github.com/pavp/bushi/internal/manifest"
	"github.com/pavp/bushi/internal/risk"
	"github.com/pavp/bushi/internal/size"
	"github.com/pavp/bushi/internal/taskdoc"
	"github.com/pavp/bushi/internal/zones"
)

// fieldLimit keeps each output field under Claude Code's 10,000-character cap on hook output fields.
const fieldLimit = 9500

type hookInput struct {
	Cwd            string `json:"cwd"`
	AgentType      string `json:"agent_type"`
	AgentID        string `json:"agent_id"`
	SessionID      string `json:"session_id"`
	TranscriptPath string `json:"transcript_path"`
	ToolUseID      string `json:"tool_use_id"`
	Source         string `json:"source"`
	Prompt         string `json:"prompt"`
	ToolInput      struct {
		FilePath     string `json:"file_path"`
		NotebookPath string `json:"notebook_path"`
		Command      string `json:"command"`
		// RunInBackground is Bash's run_in_background: the call returns before the command finishes.
		RunInBackground bool   `json:"run_in_background"`
		SubagentType    string `json:"subagent_type"`
		Prompt          string `json:"prompt"`
	} `json:"tool_input"`
}

type hookSpecific struct {
	HookEventName            string `json:"hookEventName"`
	AdditionalContext        string `json:"additionalContext,omitempty"`
	PermissionDecision       string `json:"permissionDecision,omitempty"`
	PermissionDecisionReason string `json:"permissionDecisionReason,omitempty"`
	// UpdatedInput replaces the whole tool input, so it carries every field of the call.
	UpdatedInput map[string]json.RawMessage `json:"updatedInput,omitempty"`
}

type hookOutput struct {
	Decision           string        `json:"decision,omitempty"`
	Reason             string        `json:"reason,omitempty"`
	SystemMessage      string        `json:"systemMessage,omitempty"`
	HookSpecificOutput *hookSpecific `json:"hookSpecificOutput,omitempty"`
}

// PostToolUse validates a task document after a Write or Edit; any other file produces no output.
func PostToolUse(in io.Reader, out io.Writer) error {
	defer memoGit()()
	var input hookInput
	if err := json.NewDecoder(in).Decode(&input); err != nil {
		return err
	}
	path := input.ToolInput.FilePath
	if path != "" && !filepath.IsAbs(path) {
		path = filepath.Join(input.Cwd, path)
	}
	path = filepath.Clean(path)
	dir := filepath.Dir(path)
	if filepath.Ext(path) != ".md" || filepath.Base(dir) != "tasks" || filepath.Base(filepath.Dir(dir)) != ".bushi" {
		return nil
	}
	if !sessionOwns(input.Cwd, filepath.Dir(dir)) {
		return nil
	}
	_ = taskdoc.EnsureExcluded(filepath.Dir(filepath.Dir(dir)))
	if err := recordPlan(input.Cwd, path, "post-tool-use"); err != nil {
		logGate("post-tool-use", err)
	}
	results, err := risk.CheckDir(dir, docLimits())
	if err != nil {
		return err
	}
	r, ok := results[path]
	if !ok {
		return nil
	}
	var o hookOutput
	name := strings.TrimSuffix(filepath.Base(path), ".md")
	if len(r.Errors) == 0 {
		if src, err := os.ReadFile(path); err == nil {
			_ = taskdoc.Backup(filepath.Dir(filepath.Dir(dir)), path, src)
		}
	}
	if len(r.Errors) > 0 {
		o.Decision = "block"
		o.Reason = limit(fmt.Sprintf("Task document %s is invalid; fix it now:\n%s", path, r.Report(name)))
	}
	if len(r.Warnings) > 0 {
		var b strings.Builder
		fmt.Fprintf(&b, "Task document %s warnings:\n", path)
		for _, w := range r.Warnings {
			fmt.Fprintln(&b, w)
		}
		o.HookSpecificOutput = &hookSpecific{HookEventName: "PostToolUse", AdditionalContext: limit(b.String())}
	}
	if o.Decision == "" && o.HookSpecificOutput == nil {
		return nil
	}
	if o.Decision == "block" {
		return deny(out, input, "post-tool-use", []rule{ruleTaskDocument}, o)
	}
	return json.NewEncoder(out).Encode(o)
}

// SessionStart announces the task document of the current branch, with its validation findings,
// so a fresh, resumed or compacted session knows it exists, and warns the user on startup and resume
// about settings that keep Bushi from loading. Sessions started as an agent get nothing.
func SessionStart(in io.Reader, out io.Writer) error {
	defer memoGit()()
	var input hookInput
	if err := json.NewDecoder(in).Decode(&input); err != nil {
		return err
	}
	if input.AgentType != "" {
		return nil
	}
	var o hookOutput
	if input.Source == "startup" || input.Source == "resume" {
		o.SystemMessage = sessionWarnings(input.Cwd)
		if s := configWarning(); s != "" {
			o.SystemMessage = strings.TrimPrefix(o.SystemMessage+"\n"+s, "\n")
		}
	}
	if input.Source == "startup" || input.Source == "resume" {
		if s := skewWarning(); s != "" {
			o.SystemMessage = strings.TrimPrefix(o.SystemMessage+"\n"+s, "\n")
		}
	}
	offer := ""
	if input.Source == "startup" {
		if s := evidenceWarning(input.Cwd, time.Now()); s != "" {
			o.SystemMessage = strings.TrimPrefix(o.SystemMessage+"\n"+s, "\n")
			offer = evidenceOffer(s)
		}
	}
	line := instanceLine()
	announcement, err := announce(input, len(line)+len(offer))
	if err != nil {
		return err
	}
	announcement += offer
	if input.Source == "compact" {
		if s := takeZone(input.SessionID, zones.TakeCurrent); s != "" {
			o.SystemMessage = s
			announcement += s + "\n"
		}
	}
	if input.Cwd != "" && !optedOut(config.OptOutEngram) {
		// Engram's own SessionStart hook does not run on compact, so nothing is starting the server to wait for.
		wait := 2 * time.Second
		if input.Source == "compact" {
			wait = 0
		}
		announcement += engramIndex(input.Cwd, fieldLimit-len(announcement)-len(line), wait)
	}
	if announcement != "" {
		announcement = line + announcement
		o.HookSpecificOutput = &hookSpecific{HookEventName: "SessionStart", AdditionalContext: announcement}
	}
	if o.SystemMessage == "" && o.HookSpecificOutput == nil {
		return nil
	}
	return json.NewEncoder(out).Encode(o)
}

// instanceLine names this instance's config directory, since instances sharing an Engram store see each other's prompts.
func instanceLine() string {
	dir, err := configDir()
	if err != nil {
		return ""
	}
	return fmt.Sprintf("This instance's Claude Code config directory is %s; recent prompts that memory tools show may belong to another instance.\n", dir)
}

// engramIndex lists the project's Engram decisions within max bytes, or nothing when Engram cannot answer.
var engramIndex = defaultEngramIndex

// optedOut reads a persisted opt-out; an unreadable config falls back to the defaults, as other hooks do.
func optedOut(name string) bool {
	dir, err := configDir()
	if err != nil {
		return false
	}
	cfg, err := config.Load(dir)
	return err == nil && cfg.OptedOut(name)
}

func defaultEngramIndex(cwd string, max int, wait time.Duration) string {
	index, _ := engram.ServerFromEnv(os.Getenv).Index(context.Background(), cwd, max, wait)
	return index
}

func sessionWarnings(cwd string) string {
	home, _ := os.UserHomeDir()
	root, err := ResolveRoot(os.Getenv, home)
	if err != nil || cwd == "" {
		return ""
	}
	a := Adapter{Root: root, Cwd: cwd, ManagedDir: ManagedDir(runtime.GOOS)}
	layers, _ := a.settingsLayers()
	var b strings.Builder
	for _, f := range check.For(append([]check.Finding{outputStyleFinding(layers)}, a.agentShadowingFindings()...), check.SessionStart) {
		if f.Level != check.OK {
			fmt.Fprintf(&b, "Bushi: %s\n", f.Text())
		}
	}
	return limit(strings.TrimSuffix(b.String(), "\n"))
}

// announce reports the branch's task documents within the field limit less reserve bytes.
func announce(input hookInput, reserve int) (string, error) {
	root, err := gitOutput(input.Cwd, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", nil
	}
	branch, err := gitOutput(root, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		seedFingerprint(root, input.SessionID, nil)
		return "", nil
	}
	docs, ignored := branchDocumentsIgnoring(root, branch)
	seedFingerprint(root, input.SessionID, docs)
	results, err := taskdoc.CheckDirWith(filepath.Join(root, taskdoc.Dir), docLimits())
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for _, m := range taskdoc.MissingWithCopy(root, branch) {
		if slices.ContainsFunc(docs, func(d string) bool { return filepath.Base(d) == filepath.Base(m.Doc) }) {
			continue
		}
		doc, cp := relTo(root, m.Doc), relTo(root, m.Copy)
		fmt.Fprintf(&b, "Task document %s for branch %s is missing (git worktree remove and git clean -fdx delete .bushi/); restore its last valid copy from the repository root: mkdir -p %s && cp %s %s\n", doc, branch, filepath.Dir(doc), cp, doc)
	}
	for _, path := range docs {
		r, ok := results[path]
		if !ok {
			// A document from another worktree is checked in its own directory, beside the documents it may clash with.
			more, err := taskdoc.CheckDirWith(filepath.Dir(path), docLimits())
			if err != nil {
				continue
			}
			r = more[path]
		}
		fmt.Fprintf(&b, "Active task document for branch %s: %s. Read it and reconcile it with the code and the evidence before continuing the next unfinished task.\n", branch, path)
		if src, err := os.ReadFile(path); err == nil {
			if id, text, open := taskdoc.OpenCheckpoint(src); open {
				fmt.Fprintf(&b, "Open checkpoint %s: %s. The user asked for this stop: until you stopped there, stop at it and wait for the user's next message; once you stopped there or the user explicitly continued, append a Log entry saying \"closes %s\" and carry on.\n", id, text, id)
			}
		}
		if len(r.Errors) > 0 {
			fmt.Fprintf(&b, "It is invalid; fix it first:\n%s", r.Report(strings.TrimSuffix(filepath.Base(path), ".md")))
		}
		for _, w := range r.Warnings {
			fmt.Fprintf(&b, "warning: %s\n", w)
		}
		if len(ignored) > 0 {
			fmt.Fprintf(&b, "warning: other worktrees also hold task documents for branch %s, ignored: %s; keep one task document per feature branch\n", branch, strings.Join(ignored, ", "))
		}
	}
	if b.Len() > 0 {
		_ = taskdoc.EnsureExcluded(root)
	}
	return limitTo(b.String(), fieldLimit-reserve), nil
}

// PostToolUseBash settles the current branch's task document, which the command may have written, reports a
// commit that skipped the commit checks, in every agent, and, in the main
// thread, the slice's measured lines after a commit landed (and, once per slice start and budget, an overrun
// after any git command moved HEAD), and
// a pending zone change and, for a commit naming item 1 or 2, the verifier it makes due, on the call where
// a commit landed.
func PostToolUseBash(in io.Reader, out io.Writer) error {
	defer memoGit()()
	var input hookInput
	if err := json.NewDecoder(in).Decode(&input); err != nil {
		return err
	}
	settleShellWrite(input.Cwd)
	if !strings.Contains(input.ToolInput.Command, "git") {
		return nil
	}
	var msgs []string
	if warn := closeCommand(input.ToolInput.Command, input.Cwd, input.ToolUseID); warn != "" {
		msgs = append(msgs, warn)
	}
	s, landed := postCheck(input.Cwd)
	if s != "" {
		msgs = append(msgs, s)
	}
	var zone string
	if input.AgentType == "" {
		s, err := sizeReport(input)
		if err != nil {
			return err
		}
		if s != "" {
			msgs = append(msgs, s)
		}
		if landed {
			if zone = takeZone(input.SessionID, zones.TakePending); zone != "" {
				msgs = append(msgs, zone)
			}
			if s := verifierDue(input.Cwd); s != "" {
				msgs = append(msgs, s)
			}
		}
	}
	if len(msgs) == 0 {
		return nil
	}
	return json.NewEncoder(out).Encode(hookOutput{SystemMessage: zone, HookSpecificOutput: &hookSpecific{HookEventName: "PostToolUse", AdditionalContext: limit(onceWarned(msgs))}})
}

func sizeReport(input hookInput) (string, error) {
	root, err := gitOutput(input.Cwd, "rev-parse", "--show-toplevel")
	if err != nil {
		return "", nil
	}
	branch, err := gitOutput(root, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return "", nil
	}
	for _, path := range branchDocuments(root, branch) {
		src, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		r, report, err := size.Observe(root, src, branch)
		if err != nil || !report {
			return "", err
		}
		return stamp("%s", sizeLine(path, r)), nil
	}
	return "", nil
}

// sizeLine words one measurement: the first overrun of a slice start and budget carries the split hint,
// every other landed commit the lines left.
func sizeLine(path string, r size.Report) string {
	var b strings.Builder
	if r.New {
		fmt.Fprintf(&b, "The current slice of task document %s measures %d changed lines (%d of them tests) since %s", path, r.Lines, r.Tests, r.Start)
	} else if r.Slice == 0 {
		fmt.Fprintf(&b, "The task of task document %s measures %d changed lines (%d of them tests) since %s", path, r.Lines, r.Tests, r.Start)
	} else {
		fmt.Fprintf(&b, "Slice %d (%s) of task document %s measures %d changed lines (%d of them tests) since %s", r.Slice, r.Name, path, r.Lines, r.Tests, r.Start)
	}
	if r.Forecast != "" {
		fmt.Fprintf(&b, ", forecast %s", r.Forecast)
	}
	switch {
	case r.New:
		fmt.Fprintf(&b, ", over its budget of %d (binaries, lockfiles, snapshots, generated files and .bushi/ skipped); bushi-slice-diff plans the split", r.Budget)
	case r.Exception:
		b.WriteString(", budget exception")
	case r.Lines > r.Budget:
		fmt.Fprintf(&b, ", budget %d, over it by %d", r.Budget, r.Lines-r.Budget)
	default:
		fmt.Fprintf(&b, ", budget %d, %d lines left", r.Budget, r.Budget-r.Lines)
	}
	b.WriteString(".")
	return b.String()
}

// Version is the running bushi's version, set by main; hook messages that report a measurement
// start with it, so a report from a stale binary shows where it came from.
var Version = "dev"

// zoneMessage words a zone reading for delivery; it is empty when there is none.
func zoneMessage(r zones.Reading, ok bool) string {
	if !ok {
		return ""
	}
	return stamp("context zone %s: usage reached about %dK tokens of a %dK-token auto-compact window.", r.Zone, r.Used/1000, r.Window/1000)
}

// takeZone delivers the session's zone through take, failing open when the config directory is unknown.
func takeZone(session string, take func(string, string) (zones.Reading, bool)) string {
	dir, err := configDir()
	if err != nil {
		return ""
	}
	return zoneMessage(take(dir, session))
}

func stamp(format string, args ...any) string {
	return "bushi " + Version + ": " + fmt.Sprintf(format, args...)
}

func relTo(root, path string) string {
	if rel, err := filepath.Rel(root, path); err == nil && !strings.HasPrefix(rel, "..") {
		return rel
	}
	return path
}

// branchDocuments lists the task documents for root's branch: the worktree's own that own it by name, then
// the one the plan gate resolves for it when that is another, such as the main checkout's seen from a linked
// worktree without .bushi/tasks, or the plan a bound or born branch belongs to; when neither finds one, the
// one document another worktree holds for it (otherWorktreeDocument).
func branchDocuments(root, branch string) []string {
	docs, _ := branchDocumentsIgnoring(root, branch)
	return docs
}

// branchDocumentsIgnoring is branchDocuments plus the other worktrees' documents it passed over.
func branchDocumentsIgnoring(root, branch string) (docs, ignored []string) {
	paths, _ := filepath.Glob(filepath.Join(root, taskdoc.Dir, "*.md"))
	for _, p := range paths {
		if _, ok := ownedBy(p, branch); ok {
			docs = append(docs, p)
		}
	}
	d := gateDocument(root)
	if d != "" && !slices.ContainsFunc(docs, func(p string) bool { return realPath(p) == d }) {
		docs = append(docs, d)
	}
	if d == "" && len(docs) == 0 {
		var other string
		if other, ignored = otherWorktreeDocument(root, branch); other != "" {
			docs = []string{other}
		}
	}
	return docs, ignored
}

// otherWorktreeDocument picks, among the documents in the repository's other worktrees that own branch by
// name, such as a main checkout's document without slices, which the plan gate never records, the one
// whose worktree has its own branch checked out, else the first in worktree order; ignored are the rest.
// The default branch and a document's base never take a document this way, as the plan gate never lets
// them inherit one.
func otherWorktreeDocument(root, branch string) (doc string, ignored []string) {
	if branch == taskdoc.DefaultBranch(root) {
		return "", nil
	}
	out, err := gitOutput(root, "worktree", "list", "--porcelain")
	if err != nil {
		return "", nil
	}
	var docs []string
	checkedOut := map[string]string{}
	for _, block := range strings.Split(out, "\n\n") {
		var wt, head string
		for _, line := range strings.Split(block, "\n") {
			if p, ok := strings.CutPrefix(line, "worktree "); ok {
				wt = p
			} else if b, ok := strings.CutPrefix(line, "branch refs/heads/"); ok {
				head = b
			}
		}
		if wt == "" || realPath(wt) == realPath(root) {
			continue
		}
		paths, _ := filepath.Glob(filepath.Join(wt, taskdoc.Dir, "*.md"))
		for _, p := range paths {
			if src, ok := ownedBy(p, branch); ok && taskdoc.FrontmatterValue(src, "base") != branch {
				docs = append(docs, realPath(p))
				checkedOut[realPath(p)] = head
			}
		}
	}
	if len(docs) == 0 {
		return "", nil
	}
	pick := 0
	for i, p := range docs {
		if src, err := os.ReadFile(p); err == nil && checkedOut[p] == taskdoc.FrontmatterValue(src, "branch") {
			pick = i
			break
		}
	}
	return docs[pick], slices.Delete(slices.Clone(docs), pick, pick+1)
}

// BranchDocuments lists the task documents for the branch checked out at root as the hooks find them: the
// worktree's own that own it by name, then the one the plan gate resolves, else one from another worktree.
func BranchDocuments(root, branch string) []string {
	return branchDocuments(root, branch)
}

func ownedBy(path, branch string) ([]byte, bool) {
	src, err := os.ReadFile(path)
	return src, err == nil && taskdoc.Owns(taskdoc.FrontmatterValue(src, "branch"), branch)
}

// sessionOwns reports whether the .bushi directory belongs to the session's repository, its worktrees included;
// a document in another repository, such as a test fixture, is not the session's to validate.
func sessionOwns(cwd, bushiDir string) bool {
	session, err := commonDir(cwd)
	if cwd == "" || err != nil {
		return true
	}
	doc, err := commonDir(filepath.Dir(bushiDir))
	return err == nil && doc == session
}

func commonDir(dir string) (string, error) {
	common, err := gitOutput(dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(common); err == nil {
		return resolved, nil
	}
	return common, nil
}

func gitOutput(dir string, args ...string) (string, error) {
	key := ""
	if memoizable(args) {
		key = dir + "\x00" + strings.Join(args, "\x00")
	}
	run := func() gitResult {
		out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).Output()
		return gitResult{strings.TrimSpace(string(out)), err}
	}
	if e := gitMemo.entry(key); e != nil {
		// Parallel scans ask the same query at once: the first runs git, the others wait for its answer.
		e.once.Do(func() { e.r = run() })
		return e.r.out, e.r.err
	}
	r := run()
	return r.out, r.err
}

type gitResult struct {
	out string
	err error
}

func init() {
	taskdoc.DefaultBranchGit = gitOutput
}

// gitMemo keeps the answers to repeated git queries for the hook call in progress, whose checks each
// look up the same repository paths, HEAD, branch, refs and worktrees; it is off outside a hook call,
// so nothing else sees a stale answer.
var gitMemo memo

type memo struct {
	mu  sync.Mutex
	out map[string]*memoEntry
}

type memoEntry struct {
	once sync.Once
	r    gitResult
}

// entry returns key's entry, created on first use, or nil when key is empty or the memo is off.
func (m *memo) entry(key string) *memoEntry {
	m.mu.Lock()
	defer m.mu.Unlock()
	if key == "" || m.out == nil {
		return nil
	}
	e := m.out[key]
	if e == nil {
		e = &memoEntry{}
		m.out[key] = e
	}
	return e
}

// memoGit turns the memo on for one hook call; the function it returns turns it off.
func memoGit() func() {
	gitMemo.mu.Lock()
	gitMemo.out = map[string]*memoEntry{}
	gitMemo.mu.Unlock()
	return func() {
		gitMemo.mu.Lock()
		gitMemo.out = nil
		gitMemo.mu.Unlock()
	}
}

// memoRevParseArgs are the rev-parse arguments that name where a repository lives, HEAD, the branch or a
// ref. No hook writes to git, so none of their answers changes within one hook call.
var memoRevParseArgs = map[string]bool{"--show-toplevel": true, "--git-common-dir": true, "--absolute-git-dir": true,
	"--git-dir": true, "--path-format=absolute": true, "--path-format=relative": true,
	"--verify": true, "--quiet": true, "--abbrev-ref": true, "--short": true, "HEAD": true}

// memoQueries are the read-only git subcommands whose answers depend only on the repository's refs, objects and
// config, which no hook changes: the push check runs them for every ref it scans.
var memoQueries = map[string]bool{"rev-list": true, "merge-base": true, "log": true, "symbolic-ref": true, "for-each-ref": true}

func memoizable(args []string) bool {
	switch {
	case slices.Equal(args, []string{"symbolic-ref", "--quiet", "--short", "HEAD"}),
		slices.Equal(args, []string{"worktree", "list", "--porcelain"}):
		return true
	case len(args) > 0 && memoQueries[args[0]],
		len(args) > 1 && args[0] == "config" && (args[1] == "--get" || args[1] == "--get-all" || args[1] == "--get-regexp"):
		return true
	case len(args) < 2 || args[0] != "rev-parse":
		return false
	}
	for _, a := range args[1:] {
		if !memoRevParseArgs[a] && !strings.HasPrefix(a, "refs/") {
			return false
		}
	}
	return true
}

func limit(s string) string {
	return limitTo(s, fieldLimit)
}

func limitTo(s string, n int) string {
	if len(s) <= n {
		return s
	}
	cut := n
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "\n... (truncated; run bushi task check for the full list)"
}

// skewWarning compares the digest this binary would install with the manifest's, reading only the
// manifest: hooks never converge and take no lock.
func skewWarning() string {
	home, _ := os.UserHomeDir()
	root, err := ResolveRoot(os.Getenv, home)
	if err != nil {
		return ""
	}
	m, err := manifest.Load(root.Dir)
	if errors.Is(err, manifest.ErrNewerSchema) {
		return "Bushi: this install was written by a newer bushi: upgrade bushi"
	}
	if err != nil || len(m.Artifacts) == 0 {
		return ""
	}
	if digest, err := content.Digest(Adapter{}.RenderVersion()); err == nil && digest != m.Digest {
		return "Bushi: this install was written by another bushi version: run bushi install"
	}
	return ""
}
