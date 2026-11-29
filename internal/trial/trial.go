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
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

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

type Session struct {
	ID      string
	Commits []Commit
}

type entry struct {
	Type        string          `json:"type"`
	Timestamp   string          `json:"timestamp"`
	SessionID   string          `json:"sessionId"`
	AgentID     string          `json:"agentId"`
	IsSidechain bool            `json:"isSidechain"`
	Cwd         string          `json:"cwd"`
	GitBranch   *string         `json:"gitBranch"`
	MadeBy      string          `json:"madeBy"`
	Message     json.RawMessage `json:"message"`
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
	Input struct {
		Command  *string `json:"command"`
		FilePath string  `json:"file_path"`
	} `json:"input"`
	ToolUseID string `json:"tool_use_id"`
	IsError   bool   `json:"is_error"`
}

// thread is the main thread or one subagent: each keeps its own token count and the inspections and
// edits since its last commit.
type thread struct {
	session             string
	subagent            bool
	tokens              int
	inspected, measured bool
	edited              []string
}

type pending struct {
	t *thread
	c Commit
}

type analyzer struct {
	sessions []*Session
	index    map[string]*Session
	threads  map[string]*thread
	pending  map[string]pending
}

var (
	commitRe  = regexp.MustCompile(`(?:^|[\n;&|(])\s*git(?:\s+-[cC]\s+\S+|\s+--?[\w-]+(?:=\S+)?)*\s+commit\b`)
	inspectRe = regexp.MustCompile(`\bgit\b[^\n;&|]*\bdiff\b[^\n;&|]*--(?:cached|staged)\b`)
	measureRe = regexp.MustCompile(`\bgit\b[^\n;&|]*\bdiff\b[^\n;&|]*--numstat\b|\bbushi\s+task\s+status\b`)
	messageRe = regexp.MustCompile(`\s(?:-[a-zA-Z]*m|--message)(?:\s+|=)('(?:[^']|'\\'')*'|"(?:[^"\\]|\\.)*"|\S+)`)
	heredocRe = regexp.MustCompile(`^\$\(cat <<-?'?"?(\w+)'?"?\n`)
	ccRe      = regexp.MustCompile(`^[a-z]+(?:\([^()\s]+\))?!?: \S`)
	editTools = map[string]bool{"Edit": true, "Write": true, "NotebookEdit": true, "MultiEdit": true}
)

// Analyze reads the transcript at path and the subagent transcripts Claude Code keeps beside it, in
// <session>/subagents/. A model entry without token counts, or a Bash call without a command, fails
// naming the field: a format change must not read as zero.
func Analyze(path string) ([]Session, error) {
	a := &analyzer{index: map[string]*Session{}, threads: map[string]*thread{}, pending: map[string]pending{}}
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
	for i, s := range a.sessions {
		sort.SliceStable(s.Commits, func(x, y int) bool { return s.Commits[x].At < s.Commits[y].At })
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
	if e.Type != "assistant" && e.Type != "user" {
		return nil
	}
	if e.SessionID == "" {
		return fmt.Errorf("%s entry has no sessionId", e.Type)
	}
	s := a.index[e.SessionID]
	if s == nil {
		s = &Session{ID: e.SessionID}
		a.index[e.SessionID] = s
		a.sessions = append(a.sessions, s)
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
	_ = json.Unmarshal(m.Content, &blocks)
	if e.Type == "assistant" {
		return a.assistant(e, m, blocks, s, t)
	}
	a.user(blocks)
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
		if b.Type != "tool_use" {
			continue
		}
		switch {
		case b.Name == "Bash":
			if b.Input.Command == nil {
				return errors.New("Bash tool_use has no input.command")
			}
		case editTools[b.Name]:
			if rel, err := filepath.Rel(e.Cwd, b.Input.FilePath); err == nil && !strings.HasPrefix(rel, "..") {
				t.edited = append(t.edited, filepath.ToSlash(rel))
			}
		}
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

func (a *analyzer) user(blocks []block) {
	for _, b := range blocks {
		if p, ok := a.pending[b.ToolUseID]; ok && b.Type == "tool_result" {
			delete(a.pending, b.ToolUseID)
			if !b.IsError {
				a.index[p.t.session].Commits = append(a.index[p.t.session].Commits, p.c)
			}
		}
	}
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
			c.Conventional = ccRe.MatchString(c.Subject)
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
		fmt.Fprintf(w, "  high-risk commits (paths edited with Edit or Write): %d\n", high)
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
