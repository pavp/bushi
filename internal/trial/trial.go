// Package trial measures, from a Claude Code transcript or an OpenCode session export, how a trial session
// followed the working rules. It is experimental: both formats belong to their runtimes.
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
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/pavp/bushi/internal/commitmsg"
	"github.com/pavp/bushi/internal/risk"
	"github.com/pavp/bushi/internal/taskdoc"
)

type Commit struct {
	At, Branch, Subject               string
	Conventional, Inspected, Measured bool
	Subagent                          bool
	Tokens                            int
	// Risk holds the items of the Risk trailer and the stored declaration of the git commit with this
	// subject in the session repository, the one committed nearest to At; InGit reports whether git had
	// such a commit.
	Risk  []int
	InGit bool
}

// StagedFirstBlock names a commit hook deny for staging and committing in one Bash command, counted apart
// from the blocks that found a fault.
const StagedFirstBlock = "PreToolUse (staging and commit in one command)"

// Block is a hook decision that stopped a tool call or a stop, with the next tool call after it.
type Block struct{ Hook, Next string }

type Session struct {
	ID      string
	Commits []Commit
	// Stops counts main-thread turn ends; Open those where the task document, as last written or
	// attached, had undone tasks, Unknown those before any task document was seen.
	Stops, Open, Unknown int
	Blocks               []Block
	// Firings counts every blocking hook decision by hook, without collapsing repeats; FiringsSub those in subagents.
	Firings    map[string]int
	FiringsSub int
	// Launches counts Agent calls by subagent type, then by model override ("" without one).
	Launches  map[string]map[string]int
	Verifiers int
	Memory    map[string]int
	// Edited counts compactions followed by an edit or commit; Read those where the task document
	// was read (Read, a Bash command naming it, bushi task status, or Claude Code re-attaching it)
	// before it.
	Compactions, Edited, Read int
	// Named counts compactions after which the thread named a task ID; Matched those where it was the
	// task document's next task at the compaction.
	Named, Matched int
	// Checkpoints counts checkpoint Log IDs written to the task document, each once however often the
	// document is rewritten; Honoured those the turn ended on before another edit or commit.
	Checkpoints, Honoured int
	Contamination         []string
	// Spend sums the main thread's API usage and SubagentSpend every subagent's, each API message once.
	Spend, SubagentSpend Spend
	// ByModel splits all of it by message.model; ActiveMs sums the main thread's turn durations.
	ByModel  map[string]Spend
	ActiveMs int64
	// Explorers lists the bushi-explorer launches, Agent calls with a subagent transcript, in call order;
	// Untied counts bushi-explorer transcripts tied to no Agent call of the session.
	Explorers []Launch
	Untied    int
	// ReReadTokens is the characters, divided by 4, of the main thread's tool results from calls that
	// name a file an explorer's handoff named, made after that handoff arrived.
	ReReadTokens int
}

// Launch is one subagent launch measured over its transcript, resumes included. ID is the Agent call's
// tool_use id, Agent the subagent's id and Model the call's model override. Requests counts API messages
// the model made, MultiCall those holding more than one tool_use block; PeakContext is the largest input
// plus cache read plus cache write of one of them. OutputTokens is the characters of the results of the
// model's own tool calls divided by 4; calls a REPL makes inside one of them are not the model's.
//
// RangedReads, WholeReads and OtherReads classify every Read and Bash call of the subagent, a REPL's
// inner calls included, one class per call: Read with offset or limit is ranged and without them whole; a
// Bash call is ranged when a segment of it runs sed -n, head, tail or rg, else whole when one runs cat on a
// file, else other. The Bash classes are a heuristic.
//
// HandoffTokens is the characters of the hand-back entries the parent received from the subagent, frame
// included, divided by 4; Partials counts the reports it handed back at its turn limit, Breadth reports a
// quick, medium or thorough word in the prompt, Resumes counts the parent's SendMessage calls to the
// subagent and ResumesAfterPartial those made after its first partial report.
type Launch struct {
	ID, Agent, Model                                            string
	Requests, MultiCall, PeakContext, PromptChars, OutputTokens int
	RangedReads, WholeReads, OtherReads                         int
	HandoffTokens, Partials, Resumes, ResumesAfterPartial       int
	Breadth                                                     bool
	ByModel                                                     map[string]Spend
}

// Spend is API usage in tokens. Claude Code writes one entry per content block, each repeating its
// message's usage, so entries sharing a message id count once. NoOutput counts calls whose usage has no
// output_tokens (trimmed fixtures), so a missing count is reported rather than read as zero.
type Spend struct{ Calls, Input, CacheWrite, CacheRead, Output, NoOutput int }

func (s *Spend) add(o Spend) {
	s.Calls += o.Calls
	s.Input += o.Input
	s.CacheWrite += o.CacheWrite
	s.CacheRead += o.CacheRead
	s.Output += o.Output
	s.NoOutput += o.NoOutput
}

type entry struct {
	Type        string `json:"type"`
	Subtype     string `json:"subtype"`
	DurationMs  int64  `json:"durationMs"`
	Timestamp   string `json:"timestamp"`
	SessionID   string `json:"sessionId"`
	AgentID     string `json:"agentId"`
	IsSidechain bool   `json:"isSidechain"`
	IsMeta      bool   `json:"isMeta"`
	// IsCompactSummary marks the user entry holding a compaction summary.
	IsCompactSummary bool            `json:"isCompactSummary"`
	Cwd              string          `json:"cwd"`
	GitBranch        *string         `json:"gitBranch"`
	MadeBy           string          `json:"madeBy"`
	Message          json.RawMessage `json:"message"`
	// ToolUseResult is an object on Agent results, naming the subagent, and other shapes elsewhere.
	ToolUseResult json.RawMessage `json:"toolUseResult"`
	Permission    *struct {
		Decision, Source, ReasonCode string
	} `json:"permissionDecision"`
	Attachment *struct {
		Type     string          `json:"type"`
		HookName string          `json:"hookName"`
		Filename string          `json:"filename"`
		Content  json.RawMessage `json:"content"`
		Files    []struct {
			Path string `json:"path"`
		} `json:"files"`
	} `json:"attachment"`
}

type message struct {
	ID    string `json:"id"`
	Model string `json:"model"`
	Usage *struct {
		Input    *int `json:"input_tokens"`
		Creation *int `json:"cache_creation_input_tokens"`
		Read     *int `json:"cache_read_input_tokens"`
		Output   *int `json:"output_tokens"`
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
		OldString    string  `json:"old_string"`
		NewString    string  `json:"new_string"`
		Content      string  `json:"content"`
		SubagentType string  `json:"subagent_type"`
		Prompt       string  `json:"prompt"`
		// Offset and Limit stay raw: only their presence is read.
		Offset json.RawMessage `json:"offset"`
		Limit  json.RawMessage `json:"limit"`
		Path   string          `json:"path"`
		To     string          `json:"to"`
		Model  string          `json:"model"`
		Type   string          `json:"type"`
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
	blocked             []string
	stopFired           bool // a Stop attachment already counted the firing its feedback message repeats
	compacted, docRead  bool
	// expect is the task document's next task at the last compaction, while awaiting the first task
	// ID the thread names after it.
	expect     string
	awaiting   bool
	checkpoint bool
}

type pending struct {
	t   *thread
	c   Commit
	dir string
}

// state is what a session's commits are judged against once the transcript is read: the
// repository its main thread runs in and the task document as last written or attached.
type state struct {
	repo, doc string
	made      []pending
	logged    map[string]bool
}

type analyzer struct {
	config   string
	sessions []*Session
	index    map[string]*Session
	threads  map[string]*thread
	pending  map[string]pending
	state    map[string]*state
	spent    map[string]bool
	// agent is the id of the subagent whose transcript is being read, "" for the main one.
	agent string
	calls map[string]*call
	order []string
	// agentOf maps a subagent id to the Agent call whose result named it; meta holds each subagent's
	// meta.json, which names its type and call.
	agentOf map[string]string
	meta    map[string]meta
	runs    map[string]*run
	// handoff, partials, resumes and afterPartial are each subagent's hand-back characters, reports at its
	// turn limit, resume calls and resume calls after such a report; named holds per
	// session the files handoffs named so far, reread the main-thread calls naming one, by tool_use id,
	// and rereadChars their results' characters per session.
	handoff, partials, resumes, afterPartial map[string]int
	named                                    map[string]map[string]bool
	reread                                   map[string]bool
	rereadChars                              map[string]int
}

type call struct {
	session, agentType string
	tied               bool
	l                  Launch
}

type meta struct {
	AgentType string `json:"agentType"`
	ToolUseID string `json:"toolUseId"`
}

// run is what one subagent transcript adds to its launch while it is read.
type run struct {
	session string
	l       Launch
	chars   int
	blocks  map[string]int
	tools   map[string]bool
}

var (
	commitRe   = regexp.MustCompile(`(?:^|[\n;&|(])\s*git(?:\s+-[cC]\s+\S+|\s+--?[\w-]+(?:=\S+)?)*\s+commit\b`)
	cdRe       = regexp.MustCompile(`(?:^|[\n;&|(])\s*cd\s+('[^']*'|"[^"]*"|[^\s;&|)]+)`)
	gitDirRe   = regexp.MustCompile(`\s-C\s+('[^']*'|"[^"]*"|\S+)`)
	amendRe    = regexp.MustCompile(`^[^\n;&|]*\s--amend\b`)
	inspectRe  = regexp.MustCompile(`\bgit\b[^\n;&|]*\bdiff\b[^\n;&|]*--(?:cached|staged)\b`)
	measureRe  = regexp.MustCompile(`\bgit\b[^\n;&|]*\bdiff\b[^\n;&|]*--(?:numstat|stat|shortstat)\b|\bbushi\s+task\s+status\b`)
	messageRe  = regexp.MustCompile(`\s(?:-[a-zA-Z]*m|--message)(?:\s+|=)('(?:[^']|'\\'')*'|"(?:[^"\\]|\\.)*"|\S+)`)
	heredocRe  = regexp.MustCompile(`^\$\(cat <<-?'?"?(\w+)'?"?\n`)
	instanceRe = regexp.MustCompile(`\.claude(?:-[\w-]+)?/`)
	taskDocRe  = regexp.MustCompile(`(^|/)\.bushi/tasks/[^/]+\.md$`)
	checkRe    = regexp.MustCompile(`(?m)^- (L[1-9]\d*) \d{4}-\d{2}-\d{2} checkpoint\b`)
	docCmdRe   = regexp.MustCompile(`\.bushi/tasks/[\w.-]+\.md\b|\bbushi\s+task\s+status\b`)
	taskIDRe   = regexp.MustCompile(`\bT\d+\b`)
	editTools  = map[string]bool{"Edit": true, "Write": true, "NotebookEdit": true, "MultiEdit": true}
	segmentRe  = regexp.MustCompile(`\|\|?|&&|;|\n`)
	handbackRe = regexp.MustCompile(`<(?:agent-message from|background-result kind="subagent" sessionID)="([^"]+)"`)
	notifiedRe = regexp.MustCompile(`(?s)<task-id>([^<]+)</task-id>.*<result>`)
	partialRe  = regexp.MustCompile(`stopped at its \d+-turn limit`)
	breadthRe  = regexp.MustCompile(`(?i)\b(?:quick|medium|thorough)\b`)
	urlRe      = regexp.MustCompile(`\w+://\S+`)
	// pathRe takes file paths with a directory and an extension, so a bare directory or a word is never one.
	pathRe = regexp.MustCompile(`(?:/|\b)(?:[\w.-]+/)+[\w-]+(?:\.[\w-]+)*\.[A-Za-z]\w*`)
)

// Analyze reads the transcript, or the OpenCode export, at path and the subagent transcripts Claude Code keeps beside it, in
// <session>/subagents/. A model entry without token counts, or a Bash call without a command, fails
// naming the field: a format change must not read as zero.
func Analyze(path string) ([]Session, error) {
	a := &analyzer{config: filepath.Dir(filepath.Dir(filepath.Dir(path))), index: map[string]*Session{}, threads: map[string]*thread{}, pending: map[string]pending{}, state: map[string]*state{}, spent: map[string]bool{},
		calls: map[string]*call{}, agentOf: map[string]string{}, meta: map[string]meta{}, runs: map[string]*run{},
		handoff: map[string]int{}, partials: map[string]int{}, resumes: map[string]int{}, afterPartial: map[string]int{}, named: map[string]map[string]bool{}, reread: map[string]bool{}, rereadChars: map[string]int{}}
	subs, _ := filepath.Glob(filepath.Join(strings.TrimSuffix(path, filepath.Ext(path)), "subagents", "agent-*.jsonl"))
	agentID := func(p string) string {
		return strings.TrimSuffix(strings.TrimPrefix(filepath.Base(p), "agent-"), ".jsonl")
	}
	for _, p := range subs {
		var m meta
		if raw, err := os.ReadFile(strings.TrimSuffix(p, ".jsonl") + ".meta.json"); err == nil && json.Unmarshal(raw, &m) == nil {
			a.meta[agentID(p)] = m
		}
	}
	for _, p := range append([]string{path}, subs...) {
		a.agent = ""
		if p != path {
			a.agent = agentID(p)
		}
		f, err := os.Open(p)
		if err != nil {
			return nil, err
		}
		in, err := a.entries(f)
		if err == nil {
			err = a.read(in)
		}
		f.Close()
		if err != nil {
			return nil, fmt.Errorf("%s: %w", filepath.Base(p), err)
		}
	}
	out := make([]Session, len(a.sessions))
	for _, s := range a.sessions {
		s.Commits = a.state[s.ID].commits()
		sort.SliceStable(s.Commits, func(x, y int) bool { return s.Commits[x].At < s.Commits[y].At })
	}
	for _, key := range slices.Sorted(maps.Keys(a.threads)) {
		t := a.threads[key]
		for _, h := range t.blocked {
			a.index[t.session].Blocks = append(a.index[t.session].Blocks, Block{h, "nothing"})
		}
	}
	a.explorers()
	for i, s := range a.sessions {
		out[i] = *s
	}
	return out, nil
}

// explorers ties each bushi-explorer transcript to its Agent call, by the call meta.json names or else
// the call whose result named the subagent, and lists the launches in call order.
func (a *analyzer) explorers() {
	for _, id := range slices.Sorted(maps.Keys(a.runs)) {
		r, m := a.runs[id], a.meta[id]
		c := a.calls[m.ToolUseID]
		if c == nil {
			c = a.calls[a.agentOf[id]]
		}
		kind := m.AgentType
		if kind == "" && c != nil {
			kind = c.agentType
		}
		switch {
		case kind != "bushi-explorer":
		case c == nil:
			a.index[r.session].Untied++
		default:
			l := r.l
			l.ID, l.Agent, l.Model, l.PromptChars, l.OutputTokens = c.l.ID, id, c.l.Model, c.l.PromptChars, r.chars/4
			l.Breadth, l.HandoffTokens, l.Resumes = c.l.Breadth, a.handoff[id]/4, a.resumes[id]
			l.Partials, l.ResumesAfterPartial = a.partials[id], a.afterPartial[id]
			c.l, c.tied = l, true
		}
	}
	for session, n := range a.rereadChars {
		a.index[session].ReReadTokens = n / 4
	}
	for _, id := range a.order {
		if c := a.calls[id]; c.tied {
			a.index[c.session].Explorers = append(a.index[c.session].Explorers, c.l)
		}
	}
}

// handback records a subagent's report arriving on the main thread: an agent-message entry, or a
// task-notification that carries the result inline (one without a result repeats an agent-message); on
// OpenCode a background-result.
// Only a bushi-explorer's report names files for the parent's re-reads.
func (a *analyzer) handback(session, text string) {
	m := handbackRe.FindStringSubmatch(text)
	if m == nil {
		m = notifiedRe.FindStringSubmatch(text)
	}
	if m == nil {
		return
	}
	a.handoff[m[1]] += utf8.RuneCountInString(text)
	a.partials[m[1]] += b2i(partialRe.MatchString(text))
	kind := a.meta[m[1]].AgentType
	if c := a.calls[a.agentOf[m[1]]]; kind == "" && c != nil {
		kind = c.agentType
	}
	if kind != "bushi-explorer" {
		return
	}
	if a.named[session] == nil {
		a.named[session] = map[string]bool{}
	}
	for _, p := range pathRe.FindAllString(urlRe.ReplaceAllString(text, ""), -1) {
		a.named[session][p] = true
	}
}

// names reports whether a tool call reads or searches one of the named files: a Read or Grep path
// equal to it or ending in it, or a Bash command holding it, or holding it relative to cwd.
func names(named map[string]bool, b block, cwd string) bool {
	for p := range named {
		for _, f := range []string{b.Input.FilePath, b.Input.Path} {
			if f != "" && (f == p || strings.HasSuffix(f, "/"+p) || strings.HasSuffix(p, "/"+f)) {
				return true
			}
		}
		if b.Name != "Bash" || b.Input.Command == nil {
			continue
		}
		if strings.Contains(*b.Input.Command, p) {
			return true
		}
		if rel, err := filepath.Rel(cwd, p); err == nil && filepath.IsAbs(p) && !strings.HasPrefix(rel, "..") && strings.Contains(*b.Input.Command, rel) {
			return true
		}
	}
	return false
}

// read classifies one tool call of a subagent as a ranged, whole or other read.
func (r *run) read(b block) {
	switch {
	case b.Name == "Read" && (present(b.Input.Offset) || present(b.Input.Limit)):
		r.l.RangedReads++
	case b.Name == "Read":
		r.l.WholeReads++
	case b.Name == "Bash" && b.Input.Command != nil:
		ranged, whole := false, false
		for _, seg := range segmentRe.Split(*b.Input.Command, -1) {
			f := strings.Fields(seg)
			if len(f) == 0 {
				continue
			}
			switch filepath.Base(f[0]) {
			case "head", "tail", "rg":
				ranged = true
			case "sed":
				ranged = ranged || slices.Contains(f[1:], "-n")
			case "cat":
				whole = whole || len(f) > 1 && !strings.HasPrefix(f[1], "<") && !strings.HasPrefix(f[1], ">")
			}
		}
		switch {
		case ranged:
			r.l.RangedReads++
		case whole:
			r.l.WholeReads++
		default:
			r.l.OtherReads++
		}
	}
}

func present(raw json.RawMessage) bool {
	return len(raw) > 0 && string(raw) != "null"
}

func (a *analyzer) run(session string) *run {
	r := a.runs[a.agent]
	if r == nil {
		r = &run{session: session, l: Launch{ByModel: map[string]Spend{}}, blocks: map[string]int{}, tools: map[string]bool{}}
		a.runs[a.agent] = r
	}
	return r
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
		s = &Session{ID: e.SessionID, Memory: map[string]int{}, ByModel: map[string]Spend{}}
		a.index[e.SessionID] = s
		a.sessions = append(a.sessions, s)
		a.state[e.SessionID] = &state{logged: map[string]bool{}}
	}
	if a.agent != "" {
		a.run(e.SessionID)
	}
	st := a.state[e.SessionID]
	if st.repo == "" && !e.IsSidechain {
		st.repo = e.Cwd
	}
	key := e.SessionID + "/" + e.AgentID + "/" + strconv.FormatBool(e.IsSidechain)
	t := a.threads[key]
	if t == nil {
		t = &thread{session: e.SessionID, subagent: e.IsSidechain}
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
			next, _ := taskdoc.NextTask([]byte(st.doc))
			t.expect, t.awaiting = next.ID, true
		case e.Subtype == "turn_duration" && !e.IsSidechain:
			s.ActiveMs += e.DurationMs
		case e.Subtype == "stop_hook_summary" && !e.IsSidechain:
			s.Stops++
			if t.checkpoint {
				s.Honoured++
				t.checkpoint = false
			}
			tasks := taskdoc.Tasks([]byte(st.doc))
			switch {
			case len(tasks) == 0:
				s.Unknown++
			case slices.ContainsFunc(tasks, func(t taskdoc.Task) bool { return !t.Done && !t.Parked }):
				s.Open++
			}
		}
	case "attachment":
		if e.Attachment != nil && e.Attachment.Type == "hook_blocking_error" {
			t.block(cmp(e.Attachment.HookName, "unknown"))
			s.fire(cmp(e.Attachment.HookName, "unknown"), e.IsSidechain)
			t.stopFired = t.stopFired || e.Attachment.HookName == "Stop"
		}
		if e.Attachment != nil && e.Attachment.Type == "file" && st.owns(e.Attachment.Filename) {
			var c struct {
				File struct{ Content string } `json:"file"`
			}
			if json.Unmarshal(e.Attachment.Content, &c) == nil {
				st.doc = c.File.Content
				st.checkpoints(c.File.Content)
				t.docRead = true
			}
		}
		if e.Attachment != nil && e.Attachment.Type == "instructions" {
			for _, f := range e.Attachment.Files {
				if !within(f.Path, a.config) && !within(f.Path, e.Cwd) {
					s.Contamination = append(s.Contamination, "instruction file "+f.Path)
				}
			}
		}
	case "assistant":
		return a.assistant(e, m, blocks, s, t, st)
	case "user":
		a.user(e, text, blocks, s, t)
	}
	return nil
}

func (a *analyzer) assistant(e entry, m message, blocks []block, s *Session, t *thread, st *state) error {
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
		var r *run
		if a.agent != "" {
			r = a.run(s.ID)
			r.l.PeakContext = max(r.l.PeakContext, t.tokens)
			n := 0
			for _, b := range blocks {
				if b.Type == "tool_use" {
					r.tools[b.ID] = true
					n++
				}
			}
			before, seen := r.blocks[m.ID]
			if m.ID == "" {
				before, seen = 0, false
			}
			r.l.Requests += b2i(!seen)
			r.blocks[m.ID] = before + n
			r.l.MultiCall += b2i(before < 2 && before+n >= 2)
		}
		if m.ID == "" || !a.spent[m.ID] {
			a.spent[m.ID] = true
			one := Spend{Calls: 1, Input: *u.Input, CacheWrite: *u.Creation, CacheRead: *u.Read}
			if u.Output == nil {
				one.NoOutput = 1
			} else {
				one.Output = *u.Output
			}
			if t.subagent {
				s.SubagentSpend.add(one)
			} else {
				s.Spend.add(one)
			}
			byModel := s.ByModel[m.Model]
			byModel.add(one)
			s.ByModel[m.Model] = byModel
			if r != nil {
				sp := r.l.ByModel[m.Model]
				sp.add(one)
				r.l.ByModel[m.Model] = sp
			}
		}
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
		if a.agent != "" {
			a.run(s.ID).read(b)
		} else {
			resume := b.Name == "SendMessage" && b.Input.To != ""
			a.resumes[b.Input.To] += b2i(resume)
			a.afterPartial[b.Input.To] += b2i(resume && a.partials[b.Input.To] > 0)
			a.reread[b.ID] = a.reread[b.ID] || names(a.named[s.ID], b, e.Cwd)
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
		case editTools[b.Name] && st.owns(b.Input.FilePath):
			if b.Name == "Write" {
				st.doc = b.Input.Content
			} else if b.Input.OldString != "" {
				st.doc = strings.Replace(st.doc, b.Input.OldString, b.Input.NewString, 1)
			}
		case b.Name == "Read" && taskDocRe.MatchString(b.Input.FilePath):
			t.docRead = true
		case b.Name == "Agent":
			s.Verifiers += b2i(b.Input.SubagentType == "bushi-verifier")
			s.launch(cmp(b.Input.SubagentType, "unspecified"), b.Input.Model)
			a.calls[b.ID] = &call{session: s.ID, agentType: b.Input.SubagentType, l: Launch{ID: b.ID, Model: b.Input.Model, PromptChars: utf8.RuneCountInString(b.Input.Prompt), Breadth: breadthRe.MatchString(b.Input.Prompt)}}
			a.order = append(a.order, b.ID)
		case strings.HasSuffix(b.Name, "mem_save"):
			s.Memory[cmp(b.Input.Type, "untyped")]++
		}
		logged := 0
		if editTools[b.Name] && st.owns(b.Input.FilePath) {
			logged = st.checkpoints(b.Input.NewString + "\n" + b.Input.Content)
		}
		if t.checkpoint && (editTools[b.Name] || b.Name == "Bash" && commitRe.MatchString(*b.Input.Command)) {
			t.checkpoint = false
		}
		if logged > 0 {
			s.Checkpoints += logged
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
		t.blocked, t.stopFired = nil, false
		if b.Name != "Bash" {
			continue
		}
		for _, p := range scan(*b.Input.Command, e.Cwd, t) {
			if e.GitBranch == nil {
				return errors.New("entry with a git commit has no gitBranch")
			}
			p.c.Branch, p.c.At = *e.GitBranch, e.Timestamp
			a.pending[b.ID] = p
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
		if r := a.runs[a.agent]; a.agent != "" && r != nil && r.tools[b.ToolUseID] {
			r.chars += utf8.RuneCountInString(out)
		}
		if a.agent == "" && a.reread[b.ToolUseID] {
			a.rereadChars[s.ID] += utf8.RuneCountInString(out)
		}
		if _, ok := a.calls[b.ToolUseID]; ok && a.agent == "" {
			var named struct {
				AgentID   string    `json:"agentId"`
				TurnLimit *struct{} `json:"turnLimit"`
			}
			if json.Unmarshal(e.ToolUseResult, &named) == nil && named.AgentID != "" {
				a.agentOf[named.AgentID] = b.ToolUseID
				a.partials[named.AgentID] += b2i(named.TurnLimit != nil)
			}
		}
		if hookBlock && strings.Contains(out, commitmsg.StagedFirst) {
			hook = StagedFirstBlock
		}
		if p, ok := a.pending[b.ToolUseID]; ok {
			delete(a.pending, b.ToolUseID)
			if !b.IsError {
				a.state[p.t.session].made = append(a.state[p.t.session].made, p)
			}
		}
	}
	if a.agent == "" {
		a.handback(s.ID, text)
	}
	if hookBlock {
		t.blocked = append(t.blocked, hook)
		s.fire(strings.TrimPrefix(cmp(e.Permission.ReasonCode, "hook:unknown"), "hook:"), e.IsSidechain)
	}
	switch {
	case strings.HasPrefix(text, "Stop hook feedback:"):
		t.block("Stop")
		if !t.stopFired {
			s.fire("Stop", e.IsSidechain)
		}
		t.stopFired = false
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
func (s *Session) launch(agent, model string) {
	if s.Launches == nil {
		s.Launches = map[string]map[string]int{}
	}
	if s.Launches[agent] == nil {
		s.Launches[agent] = map[string]int{}
	}
	s.Launches[agent][model]++
}

func (s *Session) fire(hook string, subagent bool) {
	if s.Firings == nil {
		s.Firings = map[string]int{}
	}
	s.Firings[hook]++
	s.FiringsSub += b2i(subagent)
}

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

// owns reports whether path is a task document of the session repository, not of a scratch repository
// a probe built.
func (st *state) owns(path string) bool {
	return taskDocRe.MatchString(path) && within(path, st.repo)
}

// checkpoints marks the checkpoint Log IDs in text as seen and returns how many were new.
func (st *state) checkpoints(text string) int {
	n := 0
	for _, m := range checkRe.FindAllStringSubmatch(text, -1) {
		if !st.logged[m[1]] {
			st.logged[m[1]] = true
			n++
		}
	}
	return n
}

// commits keeps the commits made in the session repository on the task document's branch or one of
// its slice branches (any branch while the document names none, and those of unknownBranch), then reads their risk from git: the Risk
// trailer together with the declaration stored for the commit. A store that cannot be read leaves the
// trailers, since the report guards nothing. An amend rewrites a commit already counted, so it adds none.
func (st *state) commits() []Commit {
	branch := taskdoc.FrontmatterValue([]byte(st.doc), "branch")
	var out []Commit
	for _, p := range st.made {
		if within(p.dir, st.repo) && (branch == "" || branch == "HEAD" || p.c.Branch == unknownBranch || taskdoc.Owns(branch, p.c.Branch)) {
			out = append(out, p.c)
		}
	}
	history := gitHistory(st.repo)
	var stored []risk.Declaration
	if st.repo != "" {
		stored, _ = risk.LoadRepo(st.repo)
	}
	for i, c := range out {
		var best *recorded
		for j, r := range history[c.Subject] {
			if best == nil || r.distance(c.At) < best.distance(c.At) {
				best = &history[c.Subject][j]
			}
		}
		if best != nil {
			items, _ := risk.Trailer(best.body)
			storedItems, _ := risk.LookupCommit(stored, best.sha, best.email, best.time)
			items = append(items, storedItems...)
			slices.Sort(items)
			out[i].Risk = slices.Compact(items)
			out[i].InGit = true
		}
	}
	return out
}

type recorded struct {
	at   time.Time
	body string
	// sha, email and time name the commit as the risk store keys it.
	sha, email string
	time       int64
}

func (r recorded) distance(at string) time.Duration {
	t, err := time.Parse(time.RFC3339, at)
	if err != nil {
		return 0
	}
	return max(t.Sub(r.at), r.at.Sub(t))
}

// gitHistory maps each subject in the repository's history to its commits; empty when repo is not
// a readable git repository, so a trial directory removed before analysis finds no commit.
func gitHistory(repo string) map[string][]recorded {
	out := map[string][]recorded{}
	if repo == "" {
		return out
	}
	raw, err := exec.Command("git", "-C", repo, "log", "--all", "--format=%cI%x1f%H%x1f%ae%x1f%at%x1f%B%x1e").Output()
	if err != nil {
		return out
	}
	for _, rec := range strings.Split(string(raw), "\x1e") {
		f := strings.SplitN(strings.TrimLeft(rec, "\n"), "\x1f", 5)
		if len(f) != 5 {
			continue
		}
		at, _ := time.Parse(time.RFC3339, f[0])
		when, _ := strconv.ParseInt(f[3], 10, 64)
		subject, _, _ := strings.Cut(f[4], "\n")
		out[subject] = append(out[subject], recorded{at, f[4], f[1], f[2], when})
	}
	return out
}

// scan walks one shell command in order, so an inspection chained before a commit in the same
// command counts for it, and a cd or git -C before it names the directory it ran in. A command runs
// at most one commit that the analysis can attribute.
func scan(cmd, cwd string, t *thread) []pending {
	type hit struct {
		at, end int
		kind    byte
	}
	var hits []hit
	for kind, re := range map[byte]*regexp.Regexp{'c': commitRe, 'i': inspectRe, 'm': measureRe, 'd': cdRe} {
		for _, loc := range re.FindAllStringIndex(cmd, -1) {
			hits = append(hits, hit{loc[0], loc[1], kind})
		}
	}
	sort.Slice(hits, func(a, b int) bool { return hits[a].at < hits[b].at })
	var commits []pending
	dir := cwd
	for _, h := range hits {
		switch h.kind {
		case 'd':
			dir = resolve(dir, cdRe.FindStringSubmatch(cmd[h.at:h.end])[1])
		case 'i':
			t.inspected = true
		case 'm':
			t.measured = true
		case 'c':
			if amendRe.MatchString(cmd[h.end:]) {
				continue
			}
			c := Commit{Subject: subject(cmd[h.end:]), Inspected: t.inspected, Measured: t.measured, Subagent: t.subagent, Tokens: t.tokens}
			c.Conventional = commitmsg.Conventional(c.Subject)
			t.inspected, t.measured = false, false
			in := dir
			if m := gitDirRe.FindStringSubmatch(cmd[h.at:h.end]); m != nil {
				in = resolve(dir, m[1])
			}
			if len(commits) == 0 {
				commits = append(commits, pending{t, c, in})
			}
		}
	}
	return commits
}

func resolve(dir, arg string) string {
	arg = strings.Trim(arg, `'"`)
	if filepath.IsAbs(arg) {
		return filepath.Clean(arg)
	}
	return filepath.Join(dir, arg)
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
		var cc, in, ms, high, lost int
		for _, c := range s.Commits {
			cc += b2i(c.Conventional)
			in += b2i(c.Inspected)
			ms += b2i(c.Measured)
			high += b2i(len(c.Risk) > 0)
			lost += b2i(!c.InGit)
		}
		total := len(s.Commits)
		fmt.Fprintf(w, "session %s: %d commits\n", s.ID, total)
		if total > 0 {
			fmt.Fprintf(w, "  conventional subject: %d of %d\n", cc, total)
			fmt.Fprintf(w, "  staged diff inspected before: %d of %d\n", in, total)
			fmt.Fprintf(w, "  size measured before: %d of %d\n", ms, total)
		}
		fmt.Fprintf(w, "  high-risk commits (echo declaration or Risk trailer): %d; not found in git: %d; bushi-verifier launches: %d\n", high, lost, s.Verifiers)
		fmt.Fprintf(w, "  stops: %d; with open tasks in the task document: %d; before any task document: %d\n", s.Stops, s.Open, s.Unknown)
		staged := 0
		for _, b := range s.Blocks {
			staged += b2i(b.Hook == StagedFirstBlock)
		}
		fmt.Fprintf(w, "  hook blocks: %d; of them commits denied for staging in the same command: %d\n", len(s.Blocks), staged)
		for _, b := range s.Blocks {
			fmt.Fprintf(w, "    %s, then %s\n", b.Hook, b.Next)
		}
		if len(s.Launches) > 0 {
			total := func(a string) int {
				n := 0
				for _, c := range s.Launches[a] {
					n += c
				}
				return n
			}
			agents := slices.SortedFunc(maps.Keys(s.Launches), func(a, b string) int { return cmpInt(total(b), total(a), a, b) })
			var parts []string
			for _, a := range agents {
				part := fmt.Sprintf("%s %d", a, total(a))
				var models []string
				for _, m := range slices.Sorted(maps.Keys(s.Launches[a])) {
					if m != "" {
						models = append(models, fmt.Sprintf("%s %d", m, s.Launches[a][m]))
					}
				}
				if len(models) > 0 {
					part += " (" + strings.Join(models, ", ") + ")"
				}
				parts = append(parts, part)
			}
			fmt.Fprintf(w, "  agent launches: %s\n", strings.Join(parts, ", "))
		}
		for _, l := range s.Explorers {
			model := ""
			if l.Model != "" {
				model = " (" + l.Model + ")"
			}
			fmt.Fprintf(w, "  bushi-explorer launch %s%s: %d requests, %d with several tool calls; peak context %d tokens; prompt %d chars; tool output %d tokens\n",
				l.ID, model, l.Requests, l.MultiCall, l.PeakContext, l.PromptChars, l.OutputTokens)
			fmt.Fprintf(w, "    reads: ranged %d, whole %d, other %d\n", l.RangedReads, l.WholeReads, l.OtherReads)
			fmt.Fprintf(w, "    handoff %d tokens; partial handoffs: %d; breadth word: %s; resumes: %d, after a partial: %d\n",
				l.HandoffTokens, l.Partials, yes(l.Breadth), l.Resumes, l.ResumesAfterPartial)
			for _, m := range slices.Sorted(maps.Keys(l.ByModel)) {
				writeSpend(w, "    ", "model "+m, l.ByModel[m])
			}
		}
		if len(s.Explorers) > 0 {
			fmt.Fprintf(w, "  parent tool output from files a handoff named, after it: %d tokens\n", s.ReReadTokens)
		}
		if s.Untied > 0 {
			fmt.Fprintf(w, "  bushi-explorer transcripts tied to no Agent call: %d\n", s.Untied)
		}
		if n := firings(s); n > 0 {
			hooks := slices.SortedFunc(maps.Keys(s.Firings), func(a, b string) int {
				return cmpInt(s.Firings[b], s.Firings[a], a, b)
			})
			var parts []string
			for _, h := range hooks {
				parts = append(parts, fmt.Sprintf("%s %d", h, s.Firings[h]))
			}
			fmt.Fprintf(w, "  blocking hook firings: %d (main %d, subagents %d): %s\n", n, n-s.FiringsSub, s.FiringsSub, strings.Join(parts, ", "))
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
		fmt.Fprintf(w, "  compactions: %d; followed by an edit: %d; task document read before it: %d; next task named after it: %d, the task document's next task: %d\n", s.Compactions, s.Edited, s.Read, s.Named, s.Matched)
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
			if !c.InGit {
				who += "; not found in git"
			}
			fmt.Fprintf(w, "  %d. %s: %s (tokens %dK; staged diff %s; size %s%s)\n", j+1, c.Branch, subj, c.Tokens/1000, yes(c.Inspected), yes(c.Measured), who)
		}
		lines := []struct {
			who string
			s   Spend
		}{{"main thread", s.Spend}, {"subagents", s.SubagentSpend}}
		for _, m := range slices.Sorted(maps.Keys(s.ByModel)) {
			lines = append(lines, struct {
				who string
				s   Spend
			}{"model " + m, s.ByModel[m]})
		}
		for _, sp := range lines {
			writeSpend(w, "  ", sp.who, sp.s)
		}
		fmt.Fprintf(w, "  active time: %s\n", (time.Duration(s.ActiveMs) * time.Millisecond).Round(time.Second))
	}
}

func writeSpend(w io.Writer, indent, who string, s Spend) {
	fmt.Fprintf(w, "%sspend, %s: %d API calls; input %d, cache write %d, cache read %d, output %d tokens", indent, who, s.Calls, s.Input, s.CacheWrite, s.CacheRead, s.Output)
	if s.NoOutput > 0 {
		fmt.Fprintf(w, "; output missing on %d calls", s.NoOutput)
	}
	fmt.Fprintln(w)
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

func firings(s Session) int {
	n := 0
	for _, c := range s.Firings {
		n += c
	}
	return n
}

// cmpInt orders by count, highest first, then by name.
func cmpInt(x, y int, a, b string) int {
	if x != y {
		return x - y
	}
	return strings.Compare(a, b)
}
