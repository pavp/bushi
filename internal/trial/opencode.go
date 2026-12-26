package trial

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

// openCodeSession is what opencode session export writes, one JSON object. Pointers are fields whose absence
// must not read as zero.
type openCodeSession struct {
	Info *struct {
		ID       string `json:"id"`
		Agent    string `json:"agent"`
		Location struct {
			Directory string `json:"directory"`
		} `json:"location"`
	} `json:"info"`
	Messages *[]openCodeMessage `json:"messages"`
}

type openCodeMessage struct {
	ID, Type, Text, Description, Outcome, Status string
	Time                                         struct{ Created int64 }
	Model                                        struct{ ID, ProviderID string }
	Error                                        json.RawMessage
	Tokens                                       *struct {
		Input, Output *int
		Reasoning     *int
		Cache         struct{ Read, Write *int }
	}
	Content *[]struct {
		Type, Text, ID, Name string
		State                struct {
			Status string
			// Input is text while the call is still being written.
			Input    any
			Error    struct{ Message string }
			Content  []struct{ Text string }
			Metadata struct {
				Exit      int
				SessionID string
			}
		}
	}
}

// unknownBranch stands for the branch of a commit whose output does not name it: an export has no branch.
const unknownBranch = "?"

// sentBack is the description Bushi's OpenCode plugin gives the message that continues a turn it refused to end.
const sentBack = "Bushi sent the agent back to finish this turn"

var (
	refusalRe   = regexp.MustCompile(`^bushi \S+: `)
	committedRe = regexp.MustCompile(`(?m)^\[(\S+) (?:\(root-commit\) )?[0-9a-f]{7,}\] `)
	// openCodeTools names OpenCode's tools as Claude Code does. A patch names its files in its text, so it
	// counts as an edit of none.
	openCodeTools  = map[string]string{"shell": "Bash", "read": "Read", "write": "Write", "edit": "Edit", "patch": "Edit", "grep": "Grep", "glob": "Glob", "subagent": "Agent"}
	openCodeInputs = map[string]string{"path": "file_path", "oldString": "old_string", "newString": "new_string", "agent": "subagent_type"}
)

// entries returns r unchanged for a Claude Code transcript, and an OpenCode export as the entries Claude Code
// would have written for it, so that both are measured by the same code. A subagent's export joins the session
// already read, whatever subagent launched it.
func (a *analyzer) entries(r io.Reader) (io.Reader, error) {
	var s openCodeSession
	// A pipe cannot be read twice, so what the first value took is kept.
	var taken bytes.Buffer
	err := json.NewDecoder(io.TeeReader(r, &taken)).Decode(&s)
	if s.Info == nil && s.Messages == nil {
		return io.MultiReader(&taken, r), nil
	}
	switch {
	case err != nil:
		return nil, err
	case s.Info == nil:
		return nil, errors.New("export has no info")
	case s.Info.ID == "":
		return nil, errors.New("export has no info.id")
	case s.Info.Location.Directory == "":
		return nil, errors.New("export has no info.location.directory")
	case s.Messages == nil:
		return nil, errors.New("export has no messages")
	}
	id, dir := s.Info.ID, s.Info.Location.Directory
	if a.agent != "" {
		a.meta[a.agent] = meta{AgentType: s.Info.Agent}
		if len(a.sessions) > 0 {
			id = a.sessions[0].ID
		}
	}
	var out bytes.Buffer
	enc := json.NewEncoder(&out)
	var began int64
	for _, m := range *s.Messages {
		if err := m.check(); err != nil {
			return nil, fmt.Errorf("message %s: %w", m.ID, err)
		}
		put := func(kind string, fields map[string]any) {
			fields["type"], fields["sessionId"], fields["cwd"] = kind, id, dir
			fields["isSidechain"], fields["agentId"] = a.agent != "", a.agent
			fields["timestamp"] = time.UnixMilli(m.Time.Created).UTC().Format(time.RFC3339)
			_ = enc.Encode(fields)
		}
		if began == 0 {
			began = m.Time.Created
		}
		switch m.Type {
		case "user":
			put("user", map[string]any{"message": map[string]any{"content": m.Text}})
		case "synthetic":
			if m.Description == sentBack {
				put("user", map[string]any{"message": map[string]any{"content": "Stop hook feedback:\n" + m.Text}})
				put("system", map[string]any{"subtype": "stop_hook_summary"})
			} else {
				put("user", map[string]any{"isMeta": true, "message": map[string]any{"content": m.Text}})
			}
		case "compaction":
			if m.Status == "completed" {
				put("system", map[string]any{"subtype": "compact_boundary"})
			}
		case "idle":
			if m.Outcome == "succeeded" {
				put("system", map[string]any{"subtype": "stop_hook_summary"})
			}
			put("system", map[string]any{"subtype": "turn_duration", "durationMs": m.Time.Created - began})
			began = 0
		case "assistant":
			m.put(put, dir)
		}
	}
	return &out, nil
}

// check names the first field the measures need and m lacks. A reply that failed may have no tokens: it counts
// as no call, and the tools it ran before still count.
func (m openCodeMessage) check() error {
	switch {
	case m.Type == "":
		return errors.New("no type")
	case m.Time.Created == 0:
		return errors.New("no time.created")
	case m.Type == "idle" && m.Outcome == "":
		return errors.New("no outcome")
	case m.Type == "compaction" && m.Status == "":
		return errors.New("no status")
	case m.Type != "assistant":
		return nil
	case m.Content == nil:
		return errors.New("no content")
	case m.failed():
	case m.Model.ID == "":
		return errors.New("no model.id")
	case m.Tokens == nil:
		return errors.New("no tokens")
	case m.Tokens.Input == nil:
		return errors.New("no tokens.input")
	case m.Tokens.Output == nil:
		return errors.New("no tokens.output")
	case m.Tokens.Reasoning == nil:
		return errors.New("no tokens.reasoning")
	case m.Tokens.Cache.Read == nil:
		return errors.New("no tokens.cache.read")
	case m.Tokens.Cache.Write == nil:
		return errors.New("no tokens.cache.write")
	}
	for _, c := range *m.Content {
		if c.Type != "tool" {
			continue
		}
		switch {
		case c.Name == "":
			return errors.New("no content.name")
		case c.State.Status == "":
			return errors.New("no content.state.status")
		case c.Name == "shell" && c.State.Status == "completed" && !hasCommand(c.State.Input):
			return errors.New("no content.state.input.command")
		}
	}
	return nil
}

func (m openCodeMessage) failed() bool { return m.Tokens == nil && present(m.Error) }

func hasCommand(input any) bool {
	fields, _ := input.(map[string]any)
	_, ok := fields["command"].(string)
	return ok
}

// put writes a reply: its text, then each call followed by its result, all with the reply's id so that its
// tokens count once.
func (m openCodeMessage) put(put func(string, map[string]any), dir string) {
	reply := func(branch string, content ...map[string]any) {
		message := map[string]any{"id": m.ID, "model": strings.TrimPrefix(m.Model.ProviderID+"/"+m.Model.ID, "/"), "content": content}
		madeBy := "failed"
		if !m.failed() {
			madeBy = "model"
			message["usage"] = map[string]any{"input_tokens": *m.Tokens.Input, "cache_creation_input_tokens": *m.Tokens.Cache.Write,
				"cache_read_input_tokens": *m.Tokens.Cache.Read, "output_tokens": *m.Tokens.Output + *m.Tokens.Reasoning}
		}
		put("assistant", map[string]any{"madeBy": madeBy, "gitBranch": branch, "message": message})
	}
	var text string
	for _, c := range *m.Content {
		if c.Type == "text" {
			text += c.Text
		}
	}
	reply(unknownBranch, map[string]any{"type": "text", "text": text})
	for _, c := range *m.Content {
		if c.Type != "tool" {
			continue
		}
		input := map[string]any{}
		fields, _ := c.State.Input.(map[string]any)
		for k, v := range fields {
			input[cmp(openCodeInputs[k], k)] = v
		}
		if p, ok := input["file_path"].(string); ok && !filepath.IsAbs(p) {
			input["file_path"] = filepath.Join(dir, p)
		}
		output := c.State.Error.Message
		for _, part := range c.State.Content {
			output += part.Text
		}
		branch := unknownBranch
		if named := committedRe.FindStringSubmatch(output); named != nil {
			branch = named[1]
		}
		name := cmp(openCodeTools[c.Name], c.Name)
		if name == "Bash" && !hasCommand(c.State.Input) {
			name = c.Name // its input never became a command, so none ran
		}
		if child, ok := input["sessionID"].(string); ok && child != "" && name == "Agent" {
			name, input = "SendMessage", map[string]any{"to": child}
		}
		reply(branch, map[string]any{"type": "tool_use", "id": c.ID, "name": name, "input": input})
		if c.State.Status != "completed" && c.State.Status != "error" {
			continue
		}
		result := map[string]any{"toolUseResult": map[string]any{"agentId": c.State.Metadata.SessionID}, "message": map[string]any{"content": []map[string]any{{"type": "tool_result", "tool_use_id": c.ID,
			"content": output, "is_error": c.State.Status == "error" || c.State.Metadata.Exit != 0}}}}
		if c.State.Status == "error" && refusalRe.MatchString(output) {
			result["permissionDecision"] = map[string]any{"decision": "reject", "source": "hook", "reasonCode": "hook:PreToolUse"}
		}
		put("user", result)
	}
}
