package claude

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/pavp/bushi/internal/agents"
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

// AfterEdit keeps the edited file as the session's work and validates a task document after an Edit, Write or NotebookEdit; any
// other file produces no output.
func AfterEdit(input agents.Event) (agents.Decision, error) {
	defer begin(input)()
	path := cmp.Or(input.Tool.FilePath, input.Tool.NotebookPath)
	if path != "" && !filepath.IsAbs(path) {
		path = filepath.Join(input.Cwd, path)
	}
	path = filepath.Clean(path)
	addSessionEdit(input.StateDir, input.SessionID, path)
	dir := filepath.Dir(path)
	if filepath.Ext(path) != ".md" || filepath.Base(dir) != "tasks" || filepath.Base(filepath.Dir(dir)) != ".bushi" {
		return agents.Decision{}, nil
	}
	if !sessionOwns(input.Cwd, filepath.Dir(dir)) {
		return agents.Decision{}, nil
	}
	_ = taskdoc.EnsureExcluded(filepath.Dir(filepath.Dir(dir)))
	if err := recordPlan(planDir(input.Cwd, path), path, input.SessionID, "post-tool-use"); err != nil {
		logGate("post-tool-use", err)
	}
	rememberPlan(input.StateDir, input.SessionID, dir, path, "")
	results, err := risk.CheckDir(dir, docLimits(input.StateDir))
	if err != nil {
		return agents.Decision{}, err
	}
	r, ok := results[path]
	if !ok {
		return agents.Decision{}, nil
	}
	var d agents.Decision
	name := strings.TrimSuffix(filepath.Base(path), ".md")
	if len(r.Errors) == 0 {
		if src, err := os.ReadFile(path); err == nil {
			_ = taskdoc.Backup(filepath.Dir(filepath.Dir(dir)), path, src)
		}
	}
	var invalid, notices []problem
	if len(r.Errors) > 0 {
		invalid, notices = byLevel(input.StateDir, []problem{{ruleTaskDocument, fmt.Sprintf("Task document %s is invalid; fix it now:\n%s", path, r.Report(name))}})
	}
	if len(invalid) > 0 {
		d.Block, d.BlockReason = true, limit(invalid[0].text)
	}
	if len(r.Warnings) > 0 {
		var b strings.Builder
		fmt.Fprintf(&b, "Task document %s warnings:\n", path)
		for _, w := range r.Warnings {
			fmt.Fprintln(&b, w)
		}
		d.Context = limit(b.String())
	}
	if note := notify(input, "post-tool-use", notices); note != "" {
		d.Context = limit(joinNotices(note, d.Context))
	}
	if rules := firstTaskRules(input); rules != "" {
		d.Context = limit(rules + d.Context)
	}
	if d.Block {
		return deny(input, "post-tool-use", []rule{ruleTaskDocument}, d)
	}
	return d, nil
}

// OnSessionStart announces the task document of the current branch, with its validation findings,
// so a fresh, resumed or compacted session knows it exists, and warns the user on startup and resume
// about settings that keep Bushi from loading. Sessions started as an agent get nothing.
func OnSessionStart(input agents.Event) (agents.Decision, error) {
	defer begin(input)()
	if input.AgentType != "" {
		return agents.Decision{}, nil
	}
	host := hostOf(input)
	var d agents.Decision
	if input.Source == "startup" || input.Source == "resume" {
		if host.SessionWarnings != nil {
			d.UserMessage = host.SessionWarnings(input.Cwd)
		}
		if s := configWarning(input.StateDir); s != "" {
			d.UserMessage = strings.TrimPrefix(d.UserMessage+"\n"+s, "\n")
		}
	}
	if input.Source == "startup" || input.Source == "resume" {
		if s := skewWarning(host, input.StateDir); s != "" {
			d.UserMessage = strings.TrimPrefix(d.UserMessage+"\n"+s, "\n")
		}
	}
	offer := ""
	if input.Source == "startup" {
		if s := evidenceWarning(input.Cwd, time.Now()); s != "" {
			d.UserMessage = strings.TrimPrefix(d.UserMessage+"\n"+s, "\n")
			offer = evidenceOffer(s)
		}
	}
	if input.Source == "startup" || input.Source == "resume" {
		if s := copyLocalFiles(input, input.Cwd); s != "" {
			d.UserMessage = strings.TrimPrefix(d.UserMessage+"\n"+s, "\n")
			offer += toldFiles(s)
		}
	}
	line := instanceLine(host, input.StateDir)
	announcement, err := announce(input, len(line)+len(offer))
	if err != nil {
		return agents.Decision{}, err
	}
	announcement += offer
	if input.Source == "compact" {
		resetZone(input)
	}
	if input.Cwd != "" && !optedOut(input.StateDir, config.OptOutEngram) {
		// Engram's own SessionStart hook does not run on compact, so nothing is starting the server to wait for.
		wait := 2 * time.Second
		if input.Source == "compact" {
			wait = 0
		}
		announcement += engramIndex(input.Cwd, fieldLimit-len(announcement)-len(line), wait)
	}
	if announcement != "" {
		announcement = line + announcement
		d.Context = announcement
	}
	return d, nil
}

// instanceLine names this instance's config directory, since instances sharing an Engram store see each other's prompts.
func instanceLine(h agents.Host, dir string) string {
	if dir == "" {
		return ""
	}
	return fmt.Sprintf("This instance's %s config directory is %s; recent prompts that memory tools show may belong to another instance.\n", h.Product, dir)
}

// engramIndex lists the project's Engram decisions within max bytes, or nothing when Engram cannot answer.
var engramIndex = defaultEngramIndex

// optedOut reads a persisted opt-out; an unreadable config falls back to the defaults, as other hooks do.
func optedOut(dir, name string) bool {
	if dir == "" {
		return false
	}
	cfg, err := loadConfig(dir)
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

// announce reports the task documents of the session's branch within the field limit less reserve bytes; for a session
// in no repository, those of the repositories it worked in, or, when it starts anew or worked in none, a list of
// those in its directory.
func announce(input agents.Event, reserve int) (string, error) {
	if input.Cwd == "" {
		return "", nil
	}
	if inRepository(input.Cwd) {
		text := ""
		for _, root := range sessionRoots(input) {
			var err error
			if text, err = announceRoot(input, root); err != nil {
				return "", err
			}
		}
		return withTaskRules(input, text, fieldLimit-reserve), nil
	}
	var b strings.Builder
	if input.Source == "resume" || input.Source == "compact" {
		for _, root := range sessionRoots(input) {
			text, err := announceRoot(input, root)
			if err != nil {
				logGate("session-start", err)
			} else if text != "" {
				fmt.Fprintf(&b, "Repository %s:\n%s", root, text)
			}
		}
	}
	if b.Len() == 0 {
		b.WriteString(folderTasks(input.Cwd))
	}
	return withTaskRules(input, b.String(), fieldLimit-reserve), nil
}

// announceRoot reports the task documents of the branch checked out in root.
func announceRoot(input agents.Event, root string) (string, error) {
	branch, err := gitOutput(root, "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		seedFingerprint(root, input.StateDir, input.SessionID, nil)
		return "", nil
	}
	docs, ignored := branchDocumentsIgnoring(root, branch)
	seedFingerprint(root, input.StateDir, input.SessionID, docs)
	results, err := taskdoc.CheckDirWith(filepath.Join(root, taskdoc.Dir), docLimits(input.StateDir))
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
			more, err := taskdoc.CheckDirWith(filepath.Dir(path), docLimits(input.StateDir))
			if err != nil {
				continue
			}
			r = more[path]
		}
		fmt.Fprintf(&b, activeDocument+"%s: %s. Read it and reconcile it with the code and the evidence before continuing the next unfinished task.\n", branch, path)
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
	return b.String(), nil
}

// AfterBash settles the current branch's task document, which the command may have written, and sends its rules the
// first time it finds one, reports a
// commit that skipped the commit checks, in every agent, and, in the main
// thread, the slice's measured lines after a commit landed (and, once per slice start and budget, an overrun
// after any git command moved HEAD), and
// a pending zone change and, for a commit naming item 1 or 2, the verifier it makes due, on the call where
// a commit landed.
func AfterBash(input agents.Event) (agents.Decision, error) {
	defer begin(input)()
	endCommandWindows(input, []string{input.ToolUseID})
	found := settleShellWrite(input.Cwd, input.SessionID)
	if !strings.Contains(input.Tool.Command, "git") {
		if found {
			return agents.Decision{Context: firstTaskRules(input)}, nil
		}
		return agents.Decision{}, nil
	}
	addSessionCommits(input)
	var msgs []string
	if warn := closeCommand(input.Tool.Command, input.Cwd, input.ToolUseID); warn != "" {
		msgs = append(msgs, warn)
	}
	msgs = append(msgs, copyIntoAdded(input, []string{input.ToolUseID})...)
	s, landed := postCheck(input.Cwd)
	if s != "" {
		msgs = append(msgs, s)
	}
	var zone agents.Decision
	if input.AgentType == "" {
		s, err := sizeReport(input.Cwd)
		if err != nil {
			return agents.Decision{}, err
		}
		if s != "" {
			msgs = append(msgs, s)
		}
		if landed {
			if zone = takeZone(input.StateDir, input.SessionID); zone.Context != "" {
				msgs = append(msgs, zone.Context)
			}
			if s := verifierDue(input.Cwd); s != "" {
				msgs = append(msgs, s)
			}
		}
	}
	if found {
		if rules := firstTaskRules(input); rules != "" {
			msgs = append([]string{rules}, msgs...)
		}
	}
	if len(msgs) == 0 {
		return agents.Decision{}, nil
	}
	return agents.Decision{UserMessage: zone.UserMessage, Context: limit(onceWarned(msgs))}, nil
}

func sizeReport(cwd string) (string, error) {
	root, err := gitOutput(cwd, "rev-parse", "--show-toplevel")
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
	if r.Outside {
		return fmt.Sprintf("The current slice of task document %s is not measured: its start %s is not in this branch's history. If this branch belongs to that task, write the slice's new start sha in slices.", path, r.Start)
	}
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

// takeZone delivers the session's pending zone change to the model, and to the user unless Stop told them
// already; it fails open when the config directory is unknown.
func takeZone(dir, session string) agents.Decision {
	if dir == "" {
		return agents.Decision{}
	}
	r, ok := zones.TakePending(dir, session)
	d := agents.Decision{Context: zoneMessage(r, ok)}
	if !r.Told {
		d.UserMessage = d.Context
	}
	return d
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
		e.once.Do(func() {
			if i := slices.IndexFunc(placeQueries, func(q string) bool { return q == strings.Join(args, " ") }); i >= 0 {
				if answers := placeAnswers(dir); answers != nil && answers[placeLines[i]] != "" {
					e.r.out = answers[placeLines[i]]
					return
				}
			}
			e.r = run()
		})
		return e.r.out, e.r.err
	}
	r := run()
	return r.out, r.err
}

type gitResult struct {
	out string
	err error
}

// placeQueries are the questions about a repository's paths and HEAD that nearly every hook call asks, and
// placeLines the line of placeArgs' output that answers each.
var (
	placeQueries = []string{"rev-parse --show-toplevel", "rev-parse --absolute-git-dir", "rev-parse --git-dir",
		"rev-parse --path-format=absolute --git-common-dir", "rev-parse HEAD", "rev-parse --verify --quiet HEAD", "rev-parse --abbrev-ref HEAD"}
	placeLines = []int{0, 1, 2, 3, 4, 4, 5}
	placeArgs  = []string{"rev-parse", "--show-toplevel", "--absolute-git-dir", "--git-dir",
		"--path-format=absolute", "--git-common-dir", "HEAD", "--abbrev-ref", "HEAD"}
)

// placeAnswers asks git all of placeQueries for dir in one process, once per hook call, and returns placeArgs'
// output lines. It returns nil when they may not be what the separate commands answer, and an empty line for an
// answer it does not know; the caller then runs the separate command.
func placeAnswers(dir string) []string {
	e := gitMemo.entry(dir + "\x00" + strings.Join(placeArgs, "\x00"))
	if e == nil {
		return nil
	}
	e.once.Do(func() {
		if !combinable(dir) {
			return
		}
		var stdout, stderr strings.Builder
		cmd := exec.Command("git", append([]string{"-C", dir}, placeArgs...)...)
		cmd.Stdout, cmd.Stderr = &stdout, &stderr
		// Git leaves out the name of an ambiguous HEAD with only a message on stderr, and a newline in a path
		// adds a line: without the first check the two could cancel out in the count.
		if cmd.Run() != nil || stderr.Len() > 0 {
			return
		}
		lines := strings.Split(strings.TrimSuffix(stdout.String(), "\n"), "\n")
		if len(lines) != placeLines[len(placeLines)-1]+1 {
			return
		}
		for i, l := range lines {
			lines[i] = strings.TrimSpace(l)
		}
		e.r.out = strings.Join(lines, "\n")
		if top := lines[0]; top != dir && opensGitDir(top, lines[1]) {
			// Git may name the git directory relative to where it is asked, so that answer is not shared.
			lines[2] = ""
			if t := gitMemo.entry(top + "\x00" + strings.Join(placeArgs, "\x00")); t != nil {
				t.once.Do(func() { t.r.out = strings.Join(lines, "\n") })
			}
		}
	})
	if e.r.out == "" {
		return nil
	}
	return strings.Split(e.r.out, "\n")
}

// combinable guesses whether git can answer all of placeQueries in dir, so that a directory outside any work
// tree, or in a repository without a commit (which has no HEAD log yet), does not pay for a combined call that
// fails; a wrong guess costs one process, never an answer. Git's own variables can move the repository
// relative to the directory asked in, so nothing is combined under them.
func combinable(dir string) bool {
	if os.Getenv("GIT_DIR") != "" || os.Getenv("GIT_WORK_TREE") != "" || os.Getenv("GIT_COMMON_DIR") != "" {
		return false
	}
	dir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return false
	}
	for {
		dot := filepath.Join(dir, ".git")
		if info, err := os.Stat(dot); err == nil {
			_, err := os.Stat(filepath.Join(dot, "logs", "HEAD"))
			return !info.IsDir() || err == nil
		}
		parent := filepath.Dir(dir)
		if parent == dir || filepath.Base(dir) == ".git" {
			return false
		}
		dir = parent
	}
}

// opensGitDir reports whether git asked in top opens gitDir: core.worktree can name a top level that holds
// another repository, or none.
func opensGitDir(top, gitDir string) bool {
	dot := filepath.Join(top, ".git")
	if gitDir == dot {
		return true
	}
	link, err := os.ReadFile(dot)
	return err == nil && strings.TrimRight(string(link), "\r\n") == "gitdir: "+gitDir
}

func init() {
	risk.RepoGit = gitOutput
	taskdoc.DefaultBranchGit = func(dir string, args ...string) (string, error) {
		if args[0] == "symbolic-ref" {
			if b := gitMemo.originHead(dir); b != "" {
				return "origin/" + b, nil
			}
		}
		return gitOutput(dir, args...)
	}
}

// hookBudget is what one hook call may take, under the 5 seconds its registration gives it; tests raise it.
var hookBudget = 4500 * time.Millisecond

// askTimeout bounds the question to origin, and recheckTime is left to judge again after it.
const askTimeout, recheckTime = 2 * time.Second, time.Second

// askOrigin asks origin, once per hook call, which branch is its default now. It reports whether that is another
// branch known here, which DefaultBranch then answers for the rest of the call; otherwise cure is the line that
// tells what to run, empty when origin agrees.
func askOrigin(root string) (changed bool, cure string) {
	if _, err := gitOutput(root, "remote", "get-url", "origin"); err != nil || !gitMemo.ask() {
		return false, ""
	}
	def := taskdoc.DefaultBranch(root)
	name, err := "", context.DeadlineExceeded
	if left := gitMemo.left() - recheckTime; left > 0 {
		name, err = taskdoc.RemoteDefaultBranch(root, min(askTimeout, left))
	}
	switch {
	case err == nil && name == def, err != nil && def == "":
		return false, ""
	case err != nil:
		return false, fmt.Sprintf("\nOrigin did not say whether %s is still its default branch; if it is not, run git remote set-head origin -a", def)
	case taskdoc.BranchRef(root, name) == "":
		gitMemo.setUnfetched(name)
		return false, fmt.Sprintf("\nOrigin's default branch is now %s, which is not known here: run git fetch origin && git remote set-head origin -a", name)
	}
	repo, err := commonDir(root)
	if err != nil {
		return false, ""
	}
	gitMemo.setOriginHead(repo, name)
	return true, ""
}

// gitMemo keeps the answers to repeated git queries for the hook call in progress, whose checks each
// look up the same repository paths, HEAD, branch, refs and worktrees; it is off outside a hook call,
// so nothing else sees a stale answer.
var gitMemo memo

type memo struct {
	mu      sync.Mutex
	out     map[string]*memoEntry
	started time.Time
	// read keeps what each push's commits hold, so judging again after origin answers does not read them twice.
	read map[string][]problem
	// reading is the time spent reading commits for secrets.
	reading time.Duration
	// asked is set once origin was asked for its default branch, and head is its answer for the repository repo.
	asked      bool
	repo, head string
	// unfetched is the default branch origin named when no ref here holds it.
	unfetched string
}

// readingLeft is what is left of budget for reading, leaving the call time to answer. It keeps back less than
// recheckTime, the least a push starts with, or that push could not be read at all.
func (m *memo) readingLeft(budget time.Duration) time.Duration {
	m.mu.Lock()
	spent := m.reading
	m.mu.Unlock()
	return min(budget-spent, m.left()-recheckTime/4)
}

func (m *memo) spendReading(start time.Time) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reading += time.Since(start)
}

func (m *memo) setUnfetched(branch string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.unfetched = branch
}

// originDefault reports whether branch is the default origin named that is not known here.
func (m *memo) originDefault(branch string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return branch != "" && strings.EqualFold(branch, m.unfetched)
}

// ask reports whether this hook call may still ask origin, and spends its question.
func (m *memo) ask() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	ok := m.out != nil && !m.asked
	m.asked = true
	return ok
}

// askAgain gives a hook call that goes on to another repository a question to its origin too; left bounds them all.
func (m *memo) askAgain() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.asked = false
}

func (m *memo) left() time.Duration {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.out == nil {
		return hookBudget
	}
	return hookBudget - time.Since(m.started)
}

func (m *memo) setOriginHead(repo, head string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.repo, m.head = repo, head
}

func (m *memo) originHead(dir string) string {
	m.mu.Lock()
	repo, head := m.repo, m.head
	m.mu.Unlock()
	if head == "" {
		return ""
	}
	if common, err := commonDir(dir); err != nil || common != repo {
		return ""
	}
	return head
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
	gitMemo.out, gitMemo.started, gitMemo.asked, gitMemo.head, gitMemo.unfetched = map[string]*memoEntry{}, time.Now(), false, "", ""
	gitMemo.reading, gitMemo.read = 0, map[string][]problem{}
	gitMemo.mu.Unlock()
	return func() {
		gitMemo.mu.Lock()
		gitMemo.out, gitMemo.head = nil, ""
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
func skewWarning(h agents.Host, dir string) string {
	if dir == "" {
		return ""
	}
	m, err := manifest.Load(dir)
	if errors.Is(err, manifest.ErrNewerSchema) {
		return "Bushi: this install was written by a newer bushi: upgrade bushi"
	}
	if err != nil || len(m.Artifacts) == 0 {
		return ""
	}
	if digest, err := content.Digest(h.RenderVersion); err == nil && digest != m.Digest {
		return "Bushi: this install was written by another bushi version: run " + h.Install
	}
	return ""
}
