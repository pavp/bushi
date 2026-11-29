// Package trial measures, from a Claude Code transcript, how a trial session followed the
// work-unit commit rules. It is experimental: the transcript format belongs to Claude Code.
package trial

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"regexp"
	"sort"
	"strings"
)

type Commit struct {
	Branch, Subject                   string
	Conventional, Inspected, Measured bool
	Subagent                          bool
	Tokens                            int
}

type Session struct {
	ID      string
	Commits []Commit
}

type entry struct {
	Type        string          `json:"type"`
	SessionID   string          `json:"sessionId"`
	IsSidechain bool            `json:"isSidechain"`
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
		Command *string `json:"command"`
	} `json:"input"`
	ToolUseID string `json:"tool_use_id"`
	IsError   bool   `json:"is_error"`
}

// thread is one session's main thread or its subagents: each keeps its own token count and the
// inspections done since its last commit.
type thread struct {
	session             string
	subagent            bool
	tokens              int
	inspected, measured bool
}

var (
	commitRe  = regexp.MustCompile(`(?:^|[\n;&|(])\s*git(?:\s+-[cC]\s+\S+|\s+--?[\w-]+(?:=\S+)?)*\s+commit\b`)
	inspectRe = regexp.MustCompile(`\bgit\b[^\n;&|]*\bdiff\b[^\n;&|]*--(?:cached|staged)\b`)
	measureRe = regexp.MustCompile(`\bgit\b[^\n;&|]*\bdiff\b[^\n;&|]*--numstat\b|\bbushi\s+task\s+status\b`)
	messageRe = regexp.MustCompile(`\s(?:-[a-zA-Z]*m|--message)(?:\s+|=)('(?:[^']|'\\'')*'|"(?:[^"\\]|\\.)*"|\S+)`)
	heredocRe = regexp.MustCompile(`^\$\(cat <<-?'?"?(\w+)'?"?\n`)
	ccRe      = regexp.MustCompile(`^[a-z]+(?:\([^()\s]+\))?!?: \S`)
)

// Analyze reads a transcript and returns its sessions in order of first appearance. A model entry
// without token counts, or a Bash call without a command, fails naming the field: a format change
// must not read as zero.
func Analyze(r io.Reader) ([]Session, error) {
	var sessions []Session
	index := map[string]int{}
	threads := map[string]*thread{}
	pending := map[string]struct {
		t *thread
		c Commit
	}{}
	br := bufio.NewReader(r)
	for n := 1; ; n++ {
		line, err := br.ReadBytes('\n')
		if len(bytes.TrimSpace(line)) > 0 {
			var e entry
			if jerr := json.Unmarshal(line, &e); jerr != nil {
				return nil, fmt.Errorf("line %d: %v", n, jerr)
			}
			if e.SessionID == "" && (e.Type == "assistant" || e.Type == "user") {
				return nil, fmt.Errorf("line %d: %s entry has no sessionId", n, e.Type)
			}
			if _, ok := index[e.SessionID]; !ok && (e.Type == "assistant" || e.Type == "user") {
				index[e.SessionID] = len(sessions)
				sessions = append(sessions, Session{ID: e.SessionID})
			}
			key := fmt.Sprintf("%s/%t", e.SessionID, e.IsSidechain)
			if threads[key] == nil {
				threads[key] = &thread{session: e.SessionID, subagent: e.IsSidechain}
			}
			t := threads[key]
			var m message
			if len(e.Message) > 0 {
				if jerr := json.Unmarshal(e.Message, &m); jerr != nil {
					return nil, fmt.Errorf("line %d: message: %v", n, jerr)
				}
			}
			var blocks []block
			_ = json.Unmarshal(m.Content, &blocks)
			switch e.Type {
			case "assistant":
				if e.MadeBy == "model" || e.MadeBy == "" && m.Model != "<synthetic>" {
					u := m.Usage
					switch {
					case u == nil:
						return nil, fmt.Errorf("line %d: model entry has no message.usage", n)
					case u.Input == nil:
						return nil, fmt.Errorf("line %d: model entry has no message.usage.input_tokens", n)
					case u.Creation == nil:
						return nil, fmt.Errorf("line %d: model entry has no message.usage.cache_creation_input_tokens", n)
					case u.Read == nil:
						return nil, fmt.Errorf("line %d: model entry has no message.usage.cache_read_input_tokens", n)
					}
					t.tokens = *u.Input + *u.Creation + *u.Read
				}
				for _, b := range blocks {
					if b.Type != "tool_use" || b.Name != "Bash" {
						continue
					}
					if b.Input.Command == nil {
						return nil, fmt.Errorf("line %d: Bash tool_use has no input.command", n)
					}
					for _, c := range scan(*b.Input.Command, t) {
						if e.GitBranch == nil {
							return nil, fmt.Errorf("line %d: entry with a git commit has no gitBranch", n)
						}
						c.Branch = *e.GitBranch
						pending[b.ID] = struct {
							t *thread
							c Commit
						}{t, c}
					}
				}
			case "user":
				for _, b := range blocks {
					p, ok := pending[b.ToolUseID]
					if b.Type != "tool_result" || !ok {
						continue
					}
					delete(pending, b.ToolUseID)
					if !b.IsError {
						s := &sessions[index[p.t.session]]
						s.Commits = append(s.Commits, p.c)
					}
				}
			}
		}
		if errors.Is(err, io.EOF) {
			return sessions, nil
		}
		if err != nil {
			return nil, err
		}
	}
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
		if len(s.Commits) == 0 {
			fmt.Fprintf(w, "session %s: no commits\n", s.ID)
			continue
		}
		var cc, in, ms int
		for _, c := range s.Commits {
			cc += b2i(c.Conventional)
			in += b2i(c.Inspected)
			ms += b2i(c.Measured)
		}
		total := len(s.Commits)
		fmt.Fprintf(w, "session %s: %d commits\n", s.ID, total)
		fmt.Fprintf(w, "  conventional subject: %d of %d\n", cc, total)
		fmt.Fprintf(w, "  staged diff inspected before: %d of %d\n", in, total)
		fmt.Fprintf(w, "  size measured before: %d of %d\n", ms, total)
		for j, c := range s.Commits {
			subj := c.Subject
			if subj == "" {
				subj = "(no -m subject)"
			}
			who := ""
			if c.Subagent {
				who = "; subagent"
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
