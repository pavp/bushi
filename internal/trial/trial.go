// Package trial measures, from a Claude Code transcript, how a trial session followed the
// working rules. It is experimental: the transcript format belongs to Claude Code.
package trial

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/pavp/bushi/internal/commitmsg"

	"github.com/pavp/bushi/internal/risk"
)

type Commit struct {
	At, Branch, Subject               string
	Conventional, Inspected, Measured bool
	Subagent                          bool
	Tokens                            int
	// Risk holds the high-risk items risk.Classify raises from the files edited since the previous
	// commit; files a Bash command changed are not seen.
	Risk []int
}

// StagedFirstBlock names a commit hook deny for staging and committing in one Bash command, counted apart
// from the blocks that found a fault.
const StagedFirstBlock = "PreToolUse (staging and commit in one command)"

// Block is a hook decision that stopped a tool call or a stop, with the next tool call after it.
type Block struct{ Hook, Next string }

type Session struct {
	ID      string
	Commits []Commit
	// Stops counts main-thread turn ends; Open those where the last bushi task status showed undone
	// tasks, Unknown those with no status seen yet.
	Stops, Open, Unknown int
	Blocks               []Block
	Verifiers            int
	Memory               map[string]int
	// Edited counts compactions followed by an edit or commit; Read those where the task document
	// was read (Read, a Bash command naming it, or bushi task status) before it.
	Compactions, Edited, Read int
	// Named counts compactions after which the thread named a task ID; Matched those where it was the
	// next task the last bushi task status showed.
	Named, Matched int
	// Checkpoints counts checkpoint Log entries written; Honoured those the turn ended on before
	// another edit or commit.
	Checkpoints, Honoured int
	Contamination         []string
}

type entry struct {
	Type        string          `json:"type"`
	Subtype     string          `json:"subtype"`
	Timestamp   string          `json:"timestamp"`
	SessionID   string          `json:"sessionId"`
	AgentID     string          `json:"agentId"`
	IsSidechain bool            `json:"isSidechain"`
	IsMeta      bool            `json:"isMeta"`
	Cwd         string          `json:"cwd"`
	GitBranch   *string         `json:"gitBranch"`
	MadeBy      string          `json:"madeBy"`
	Message     json.RawMessage `json:"message"`
	Permission  *struct {
		Decision, Source, ReasonCode string
	} `json:"permissionDecision"`
	Attachment *struct {
		Type     string `json:"type"`
		HookName string `json:"hookName"`
		Files    []struct {
			Path string `json:"path"`
		} `json:"files"`
	} `json:"attachment"`
}

type message struct {
	Model string `json:"model"`
	Usage *struct {
		Input    *int `json:"input_tokens"`
		Creation *int `json:"cache_creation_input_tokens"`
		Read     *int `json:"cache_read_input_tokens"`
	} `json:"usage"`
	Content json.RawMessage `json:"content"`
}

type block struct {
	Type  string `json:"type"`
	ID    string `json:"id"`
	Name  string `json:"name"`
	Text  string `json:"text"`
	Input struct {
		Command      *string `json:"command"`
		FilePath     string  `json:"file_path"`
		NewString    string  `json:"new_string"`
		Content      string  `json:"content"`
		SubagentType string  `json:"subagent_type"`
		Type         string  `json:"type"`
	} `json:"input"`
	ToolUseID string          `json:"tool_use_id"`
	IsError   bool            `json:"is_error"`
	Content   json.RawMessage `json:"content"`
}

// thread is the main thread or one subagent: each keeps its own token count, the inspections and
// edits since its last commit, and the blocks and compaction waiting for its next tool call.
type thread struct {
	session             string
	subagent            bool
	tokens              int
	inspected, measured bool
	edited              []string
	open                int // -1 unknown, else undone tasks in the last bushi task status
	blocked             []string
	compacted, docRead  bool
	// next is the next task of the last bushi task status; expect is it at the last compaction, while
	// awaiting the first task ID the thread names after it.
	next, expect string
	awaiting     bool
	checkpoint   bool
}

type pending struct {
	t *thread
	c Commit
}

type analyzer struct {
	config   string
	sessions []*Session
	index    map[string]*Session
	threads  map[string]*thread
	pending  map[string]pending
}

var (
	commitRe   = regexp.MustCompile(`(?:^|[\n;&|(])\s*git(?:\s+-[cC]\s+\S+|\s+--?[\w-]+(?:=\S+)?)*\s+commit\b`)
	inspectRe  = regexp.MustCompile(`\bgit\b[^\n;&|]*\bdiff\b[^\n;&|]*--(?:cached|staged)\b`)
	measureRe  = regexp.MustCompile(`\bgit\b[^\n;&|]*\bdiff\b[^\n;&|]*--(?:numstat|stat|shortstat)\b|\bbushi\s+task\s+status\b`)
	messageRe  = regexp.MustCompile(`\s(?:-[a-zA-Z]*m|--message)(?:\s+|=)('(?:[^']|'\\'')*'|"(?:[^"\\]|\\.)*"|\S+)`)
	heredocRe  = regexp.MustCompile(`^\$\(cat <<-?'?"?(\w+)'?"?\n`)
	statusRe   = regexp.MustCompile(`tasks: (\d+) of (\d+) done`)
	instanceRe = regexp.MustCompile(`\.claude(?:-[\w-]+)?/`)
	taskDocRe  = regexp.MustCompile(`(^|/)\.bushi/tasks/[^/]+\.md$`)
	checkRe    = regexp.MustCompile(`(?m)^- L[1-9]\d* \d{4}-\d{2}-\d{2} checkpoint\b`)
	docCmdRe   = regexp.MustCompile(`\.bushi/tasks/[\w.-]+\.md\b|\bbushi\s+task\s+status\b`)
	nextRe     = regexp.MustCompile(`\bnext: (T\d+)\b`)
	taskIDRe   = regexp.MustCompile(`\bT\d+\b`)
	editTools  = map[string]bool{"Edit": true, "Write": true, "NotebookEdit": true, "MultiEdit": true}
)

// Analyze reads the transcript at path and the subagent transcripts Claude Code keeps beside it, in
// <session>/subagents/. A model entry without token counts, or a Bash call without a command, fails
// naming the field: a format change must not read as zero.
func Analyze(path string) ([]Session, error) {
	a := &analyzer{config: filepath.Dir(filepath.Dir(filepath.Dir(path))), index: map[string]*Session{}, threads: map[string]*thread{}, pending: map[string]pending{}}
	subs, _ := filepath.Glob(filepath.Join(strings.TrimSuffix(path, ".jsonl"), "subagents", "agent-*.jsonl"))
	for _, p := range append([]string{path}, subs...) {
		f, err := os.Open(p)
		if err != nil {
			return nil, err
		}
		err = a.read(f)
		f.Close()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", filepath.Base(p), err)
		}
	}
	out := make([]Session, len(a.sessions))
	for _, s := range a.sessions {
		sort.SliceStable(s.Commits, func(x, y int) bool { return s.Commits[x].At < s.Commits[y].At })
	}
	for _, key := range slices.Sorted(maps.Keys(a.threads)) {
		t := a.threads[key]
		for _, h := range t.blocked {
			a.index[t.session].Blocks = append(a.index[t.session].Blocks, Block{h, "nothing"})
		}
	}
	for i, s := range a.sessions {
		out[i] = *s
	}
	return out, nil
}

func (a *analyzer) read(r io.Reader) error {
	br := bufio.NewReader(r)
	for n := 1; ; n++ {
		line, err := br.ReadBytes('\n')
		if len(bytes.TrimSpace(line)) > 0 {
			if lerr := a.line(line); lerr != nil {
				return fmt.Errorf("line %d: %w", n, lerr)
			}
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func (a *analyzer) line(line []byte) error {
	var e entry
	if err := json.Unmarshal(line, &e); err != nil {
		return err
	}
	if e.Type != "assistant" && e.Type != "user" && e.Type != "system" && e.Type != "attachment" {
		return nil
	}
	if e.SessionID == "" {
		return fmt.Errorf("%s entry has no sessionId", e.Type)
	}
	s := a.index[e.SessionID]
	if s == nil {
		s = &Session{ID: e.SessionID, Memory: map[string]int{}}
		a.index[e.SessionID] = s
		a.sessions = append(a.sessions, s)
	}
	key := e.SessionID + "/" + e.AgentID + "/" + strconv.FormatBool(e.IsSidechain)
	t := a.threads[key]
	if t == nil {
		t = &thread{session: e.SessionID, subagent: e.IsSidechain, open: -1}
		a.threads[key] = t
	}
	var m message
	if len(e.Message) > 0 {
		if err := json.Unmarshal(e.Message, &m); err != nil {
			return fmt.Errorf("message: %v", err)
		}
	}
	var blocks []block
	var text string
	if json.Unmarshal(m.Content, &text) != nil {
		_ = json.Unmarshal(m.Content, &blocks)
	}
	switch e.Type {
	case "system":
		switch {
		case e.Subtype == "compact_boundary":
			s.Compactions++
			t.compacted, t.docRead = true, false
			t.expect, t.awaiting = t.next, true
		case e.Subtype == "stop_hook_summary" && !e.IsSidechain:
			s.Stops++
			if t.checkpoint {
				s.Honoured++
				t.checkpoint = false
			}
			switch {
			case t.open < 0:
				s.Unknown++
			case t.open > 0:
				s.Open++
			}
		}
	case "attachment":
		if e.Attachment != nil && e.Attachment.Type == "hook_blocking_error" {
			t.block(cmp(e.Attachment.HookName, "unknown"))
		}
		if e.Attachment != nil && e.Attachment.Type == "instructions" {
			for _, f := range e.Attachment.Files {
				if !within(f.Path, a.config) && !within(f.Path, e.Cwd) {
					s.Contamination = append(s.Contamination, "instruction file "+f.Path)
				}
			}
		}
	case "assistant":
		return a.assistant(e, m, blocks, s, t)
	case "user":
		a.user(e, text, blocks, s, t)
	}
	return nil
}

func (a *analyzer) assistant(e entry, m message, blocks []block, s *Session, t *thread) error {
	if e.MadeBy == "model" || e.MadeBy == "" && m.Model != "<synthetic>" {
		u := m.Usage
		switch {
		case u == nil:
			return errors.New("model entry has no message.usage")
		case u.Input == nil:
			return errors.New("model entry has no message.usage.input_tokens")
		case u.Creation == nil:
			return errors.New("model entry has no message.usage.cache_creation_input_tokens")
		case u.Read == nil:
			return errors.New("model entry has no message.usage.cache_read_input_tokens")
		}
		t.tokens = *u.Input + *u.Creation + *u.Read
	}
	for _, b := range blocks {
		if t.awaiting {
			if id := taskIDRe.FindString(b.Text + " " + deref(b.Input.Command)); id != "" {
				s.Named++
				s.Matched += b2i(t.expect == id)
				t.awaiting = false
			}
		}
		if b.Type != "tool_use" {
			continue
		}
		next := b.Name
		switch {
		case b.Name == "Bash":
			if b.Input.Command == nil {
				return errors.New("Bash tool_use has no input.command")
			}
			first, _, _ := strings.Cut(*b.Input.Command, "\n")
			next += ": " + first
			t.docRead = t.docRead || docCmdRe.MatchString(*b.Input.Command)
		case editTools[b.Name]:
			if rel, err := filepath.Rel(e.Cwd, b.Input.FilePath); err == nil && !strings.HasPrefix(rel, "..") {
				t.edited = append(t.edited, filepath.ToSlash(rel))
			}
		case b.Name == "Read" && taskDocRe.MatchString(b.Input.FilePath):
			t.docRead = true
		case b.Name == "Agent" && b.Input.SubagentType == "bushi-verifier":
			s.Verifiers++
		case strings.HasSuffix(b.Name, "mem_save"):
			s.Memory[cmp(b.Input.Type, "untyped")]++
		}
		writesCheckpoint := editTools[b.Name] && taskDocRe.MatchString(b.Input.FilePath) && checkRe.MatchString(b.Input.NewString+"\n"+b.Input.Content)
		if t.checkpoint && (editTools[b.Name] || b.Name == "Bash" && commitRe.MatchString(*b.Input.Command)) {
			t.checkpoint = false
		}
		if writesCheckpoint {
			s.Checkpoints++
			t.checkpoint = true
		}
		if t.compacted && (editTools[b.Name] || b.Name == "Bash" && commitRe.MatchString(*b.Input.Command)) {
			s.Edited++
			s.Read += b2i(t.docRead)
			t.compacted = false
		}
		for _, h := range t.blocked {
			s.Blocks = append(s.Blocks, Block{h, next})
		}
		t.blocked = nil
		if b.Name != "Bash" {
			continue
		}
		for _, c := range scan(*b.Input.Command, t) {
			if e.GitBranch == nil {
				return errors.New("entry with a git commit has no gitBranch")
			}
			c.Branch, c.At = *e.GitBranch, e.Timestamp
			for _, f := range risk.Classify(t.edited) {
				c.Risk = appendUnique(c.Risk, f.Item)
			}
			t.edited = nil
			a.pending[b.ID] = pending{t, c}
		}
	}
	return nil
}

func (a *analyzer) user(e entry, text string, blocks []block, s *Session, t *thread) {
	hookBlock := e.Permission != nil && e.Permission.Decision == "reject" && e.Permission.Source == "hook"
	hook := ""
	if hookBlock {
		hook = strings.TrimPrefix(cmp(e.Permission.ReasonCode, "hook:unknown"), "hook:")
	}
	for _, b := range blocks {
		if b.Type == "text" {
			text += b.Text
		}
		if b.Type != "tool_result" {
			continue
		}
		var out string
		if json.Unmarshal(b.Content, &out) != nil {
			var parts []block
			_ = json.Unmarshal(b.Content, &parts)
			for _, p := range parts {
				out += p.Text
			}
		}
		if m := nextRe.FindStringSubmatch(out); m != nil {
			t.next = m[1]
		}
		if hookBlock && strings.Contains(out, commitmsg.StagedFirst) {
			hook = StagedFirstBlock
		}
		if m := statusRe.FindStringSubmatch(out); m != nil {
			done, _ := strconv.Atoi(m[1])
			all, _ := strconv.Atoi(m[2])
			t.open = all - done
		}
		if p, ok := a.pending[b.ToolUseID]; ok {
			delete(a.pending, b.ToolUseID)
			if !b.IsError {
				a.index[p.t.session].Commits = append(a.index[p.t.session].Commits, p.c)
			}
		}
	}
	if hookBlock {
		t.blocked = append(t.blocked, hook)
	}
	switch {
	case strings.HasPrefix(text, "Stop hook feedback:"):
		t.block("Stop")
	case text != "" && !e.IsMeta:
		own := filepath.Base(a.config) + "/"
		for _, m := range instanceRe.FindAllString(text, -1) {
			if m != own {
				s.Contamination = append(s.Contamination, "prompt names "+strings.TrimSuffix(m, "/"))
				break
			}
		}
	}
}

// block records a hook block; Claude Code may log one block twice (an attachment and a feedback prompt).
func (t *thread) block(hook string) {
	if n := len(t.blocked); n == 0 || t.blocked[n-1] != hook {
		t.blocked = append(t.blocked, hook)
	}
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

func within(p, dir string) bool {
	rel, err := filepath.Rel(dir, p)
	return dir != "" && err == nil && !strings.HasPrefix(rel, "..")
}

func cmp(s, fallback string) string {
	if s == "" {
		return fallback
	}
	return s
}

func appendUnique(items []int, item int) []int {
	for _, i := range items {
		if i == item {
			return items
		}
	}
	return append(items, item)
}

// scan walks one shell command in order, so an inspection chained before a commit in the same
// command counts for it. A command runs at most one commit that the analysis can attribute.
func scan(cmd string, t *thread) []Commit {
	type hit struct {
		at, end int
		kind    byte
	}
	var hits []hit
	for kind, re := range map[byte]*regexp.Regexp{'c': commitRe, 'i': inspectRe, 'm': measureRe} {
		for _, loc := range re.FindAllStringIndex(cmd, -1) {
			hits = append(hits, hit{loc[0], loc[1], kind})
		}
	}
	sort.Slice(hits, func(a, b int) bool { return hits[a].at < hits[b].at })
	var commits []Commit
	for _, h := range hits {
		switch h.kind {
		case 'i':
			t.inspected = true
		case 'm':
			t.measured = true
		case 'c':
			c := Commit{Subject: subject(cmd[h.end:]), Inspected: t.inspected, Measured: t.measured, Subagent: t.subagent, Tokens: t.tokens}
			c.Conventional = commitmsg.Conventional(c.Subject)
			t.inspected, t.measured = false, false
			if len(commits) == 0 {
				commits = append(commits, c)
			}
		}
	}
	return commits
}

// subject is the first line of the -m message, unquoted the way the shell would; empty when the
// message comes from an editor or a file.
func subject(args string) string {
	m := messageRe.FindStringSubmatch(args)
	if m == nil {
		return ""
	}
	v := m[1]
	switch {
	case strings.HasPrefix(v, "'"):
		v = strings.ReplaceAll(v[1:len(v)-1], `'\''`, "'")
	case strings.HasPrefix(v, "\""):
		v = v[1 : len(v)-1]
		if h := heredocRe.FindStringSubmatch(v); h != nil {
			v = v[len(h[0]):]
		}
		v = strings.NewReplacer(`\"`, `"`, `\\`, `\`, `\$`, "$", "\\`", "`").Replace(v)
	}
	first, _, _ := strings.Cut(v, "\n")
	return strings.TrimSpace(first)
}

// Write prints one report per session.
func Write(w io.Writer, sessions []Session) {
	if len(sessions) == 0 {
		fmt.Fprintln(w, "no sessions in the transcript")
	}
	for i, s := range sessions {
		if i > 0 {
			fmt.Fprintln(w)
		}
		var cc, in, ms, high int
		for _, c := range s.Commits {
			cc += b2i(c.Conventional)
			in += b2i(c.Inspected)
			ms += b2i(c.Measured)
			high += b2i(len(c.Risk) > 0)
		}
		total := len(s.Commits)
		fmt.Fprintf(w, "session %s: %d commits\n", s.ID, total)
		if total > 0 {
			fmt.Fprintf(w, "  conventional subject: %d of %d\n", cc, total)
			fmt.Fprintf(w, "  staged diff inspected before: %d of %d\n", in, total)
			fmt.Fprintf(w, "  size measured before: %d of %d\n", ms, total)
		}
		fmt.Fprintf(w, "  high-risk commits (paths edited with Edit or Write): %d; bushi-verifier launches: %d\n", high, s.Verifiers)
		fmt.Fprintf(w, "  stops: %d; open tasks in the last bushi task status output: %d; no status output yet: %d\n", s.Stops, s.Open, s.Unknown)
		staged := 0
		for _, b := range s.Blocks {
			staged += b2i(b.Hook == StagedFirstBlock)
		}
		fmt.Fprintf(w, "  hook blocks: %d; of them commits denied for staging in the same command: %d\n", len(s.Blocks), staged)
		for _, b := range s.Blocks {
			fmt.Fprintf(w, "    %s, then %s\n", b.Hook, b.Next)
		}
		kinds := slices.Sorted(maps.Keys(s.Memory))
		var mem []string
		saves := 0
		for _, k := range kinds {
			mem = append(mem, fmt.Sprintf("%s %d", k, s.Memory[k]))
			saves += s.Memory[k]
		}
		fmt.Fprintf(w, "  mem_save calls: %d", saves)
		if saves > 0 {
			fmt.Fprintf(w, " (%s)", strings.Join(mem, ", "))
		}
		fmt.Fprintln(w)
		fmt.Fprintf(w, "  compactions: %d; followed by an edit: %d; task document read before it: %d; next task named after it: %d, the one the last bushi task status showed: %d\n", s.Compactions, s.Edited, s.Read, s.Named, s.Matched)
		fmt.Fprintf(w, "  checkpoints logged: %d; turn ended before the next edit or commit: %d\n", s.Checkpoints, s.Honoured)
		fmt.Fprintf(w, "  contamination: %d\n", len(s.Contamination))
		for _, c := range s.Contamination {
			fmt.Fprintf(w, "    %s\n", c)
		}
		for j, c := range s.Commits {
			subj := c.Subject
			if subj == "" {
				subj = "(no -m subject)"
			}
			who := ""
			if c.Subagent {
				who = "; subagent"
			}
			if len(c.Risk) > 0 {
				items := make([]string, len(c.Risk))
				for k, r := range c.Risk {
					items[k] = strconv.Itoa(r)
				}
				who += "; risk items " + strings.Join(items, ",")
			}
			fmt.Fprintf(w, "  %d. %s: %s (tokens %dK; staged diff %s; size %s%s)\n", j+1, c.Branch, subj, c.Tokens/1000, yes(c.Inspected), yes(c.Measured), who)
		}
	}
}

func b2i(b bool) int {
	if b {
		return 1
	}
	return 0
}

func yes(b bool) string {
	if b {
		return "yes"
	}
	return "no"
}
