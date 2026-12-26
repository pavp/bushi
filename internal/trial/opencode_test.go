package trial

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/commitmsg"
)

// exported writes a session as opencode session export gives it, one message a second from 10:00 on.
func exported(t *testing.T, repo string, messages ...map[string]any) string {
	t.Helper()
	for i, m := range messages {
		m["id"] = "msg_" + string(rune('a'+i))
		m["time"] = map[string]any{"created": 1767261600000 + int64(i)*1000}
	}
	path := filepath.Join(t.TempDir(), "transcript.jsonl")
	write(t, path, line(t, map[string]any{"info": map[string]any{"id": "ses_1", "location": map[string]any{"directory": repo}}, "messages": messages}))
	return path
}

func reply(input int, content ...map[string]any) map[string]any {
	return map[string]any{"type": "assistant", "model": map[string]any{"id": "sonnet", "providerID": "claude-agent"}, "content": content,
		"tokens": map[string]any{"input": input, "output": 40, "reasoning": 10, "cache": map[string]any{"read": 2000, "write": 300}}}
}

func called(name string, input, state map[string]any) map[string]any {
	s := map[string]any{"status": "completed", "input": input}
	for k, v := range state {
		s[k] = v
	}
	return map[string]any{"type": "tool", "id": fmt.Sprint(name, input), "name": name, "state": s}
}

func shell(command, output string, exit int) map[string]any {
	return called("shell", map[string]any{"command": command}, map[string]any{"content": []map[string]any{{"type": "text", "text": output}}, "metadata": map[string]any{"exit": exit}})
}

func refused(name string, input map[string]any, message string) map[string]any {
	return called(name, input, map[string]any{"status": "error", "error": map[string]any{"message": message}})
}

func said(kind, text string) map[string]any { return map[string]any{"type": kind, "text": text} }

func idle(outcome string) map[string]any { return map[string]any{"type": "idle", "outcome": outcome} }

func TestAnExportedOpenCodeSessionIsMeasured(t *testing.T) {
	repo := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", "-b", "feat/x", repo).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	gitCommit(t, repo, "2026-01-01T10:00:03Z", "feat: one\n\nRisk: item 2 (security)")
	gitCommit(t, repo, "2026-01-01T10:00:05Z", "fix: quiet")
	doc := "---\nbranch: feat/x\n---\n## Tasks\n\n- [x] T1 S1 a: b. Route: inline.\n- [ ] T2 S1 c: d. Route: inline.\n"
	sentBack := map[string]any{"type": "synthetic", "description": "Bushi sent the agent back to finish this turn", "text": "bushi dev: add the Risk line"}
	s := session(t, exported(t, repo,
		said("user", "build it"),
		reply(1000, called("write", map[string]any{"path": ".bushi/tasks/x.md", "content": doc}, nil)),
		reply(2000, refused("shell", map[string]any{"command": "git add . && git commit -m wip"}, "bushi dev: this command was not run:\n- "+commitmsg.StagedFirst)),
		reply(3000, shell("git diff --cached --stat", "", 0), shell("git commit -m 'feat: one'", "[feat/x 1234567] feat: one\n", 0)),
		reply(4000, shell("git commit -m 'fix: lost'", "nothing to commit", 1), refused("read", map[string]any{"path": "none"}, "File not found: none")),
		reply(5000, shell("git commit -qm 'fix: quiet'", "(no output, exit code 0)", 0)),
		reply(5100, map[string]any{"type": "text", "text": "done"}),
		sentBack,
		reply(5200, map[string]any{"type": "text", "text": "Risk: none"}),
		idle("succeeded"),
		said("user", "go on"),
		map[string]any{"type": "compaction", "status": "completed"},
		reply(100, called("read", map[string]any{"path": ".bushi/tasks/x.md"}, nil)),
		reply(200, map[string]any{"type": "text", "text": "T2 is next"}, called("edit", map[string]any{"path": "a.go", "oldString": "a", "newString": "b"}, nil)),
		reply(300, called("engram_mem_save", map[string]any{"type": "decision"}, nil)),
		map[string]any{"type": "assistant", "content": []any{}, "error": map[string]any{"message": "ECONNREFUSED"}},
		idle("failed"),
	))
	spend := Spend{Calls: 10, Input: 25900, CacheWrite: 3000, CacheRead: 20000, Output: 500}
	want := Session{
		ID: "ses_1",
		Commits: []Commit{
			{At: "2026-01-01T10:00:03Z", Branch: "feat/x", Subject: "feat: one", Conventional: true, Inspected: true, Measured: true, Tokens: 5300, Risk: []int{2}, InGit: true},
			{At: "2026-01-01T10:00:05Z", Branch: "?", Subject: "fix: quiet", Conventional: true, Tokens: 7300, InGit: true},
		},
		Stops: 2, Open: 2,
		Blocks:      []Block{{StagedFirstBlock, "Bash: git diff --cached --stat"}, {"Stop", "Read"}},
		Firings:     map[string]int{"PreToolUse": 1, "Stop": 1},
		Memory:      map[string]int{"decision": 1},
		Compactions: 1, Edited: 1, Read: 1, Named: 1, Matched: 1,
		Spend: spend, ByModel: map[string]Spend{"claude-agent/sonnet": spend}, ActiveMs: 15000,
	}
	if !reflect.DeepEqual(s, want) {
		t.Errorf("got  %+v\nwant %+v", s, want)
	}
}

func TestAnUnfinishedReplyCountsOnlyWhatFinished(t *testing.T) {
	running := called("shell", map[string]any{"command": "git commit -m 'feat: running'"}, map[string]any{"status": "running"})
	streaming := map[string]any{"type": "tool", "id": "c9", "name": "shell", "state": map[string]any{"status": "streaming", "input": "{\"comm"}}
	unparsed := refused("shell", map[string]any{}, "invalid input")
	s := session(t, exported(t, "/repo",
		said("user", "go"),
		map[string]any{"type": "assistant", "error": map[string]any{"message": "aborted"}, "content": []any{shell("git commit -m 'feat: done'", "[feat/x 1234567] feat: done", 0), unparsed}},
		reply(10, running, streaming)))
	if len(s.Commits) != 1 || s.Commits[0].Subject != "feat: done" || s.Spend.Calls != 1 || len(s.Blocks) != 0 {
		t.Errorf("commits %+v, calls %d, blocks %v; want the finished commit, the call with usage and no block", s.Commits, s.Spend.Calls, s.Blocks)
	}
}

func TestATranscriptIsReadFromAPipe(t *testing.T) {
	for name, path := range map[string]string{"Claude Code": transcript(t, stop(t)), "OpenCode": exported(t, "/repo", said("user", "go"), idle("succeeded"))} {
		raw, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		r, w, err := os.Pipe()
		if err != nil {
			t.Fatal(err)
		}
		go func() { w.Write(raw); w.Close() }()
		s, err := Analyze(fmt.Sprintf("/dev/fd/%d", r.Fd()))
		r.Close()
		if err != nil || len(s) != 1 || s[0].Stops != 1 {
			t.Errorf("%s: sessions %+v, error %v, want one stop", name, s, err)
		}
	}
}

func TestAnEmptyExportBesideSubagentsIsNoPanic(t *testing.T) {
	path := exported(t, "/repo", map[string]any{"type": "model-switched"})
	raw, err := os.ReadFile(exported(t, "/repo", reply(1, shell("ls", "", 0)), idle("succeeded")))
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(strings.TrimSuffix(path, ".jsonl"), "subagents", "agent-x.jsonl"), string(raw))
	if s := session(t, path); s.SubagentSpend.Calls != 1 {
		t.Errorf("session %+v, want the subagent's call", s)
	}
}

func TestAnExportedSessionCountsItsSubagents(t *testing.T) {
	launch := func(agent, child string) map[string]any {
		return called("subagent", map[string]any{"agent": agent, "description": child, "prompt": "a quick map"}, map[string]any{"metadata": map[string]any{"sessionID": child}})
	}
	back := "<background-result kind=\"subagent\" sessionID=\"ses_x\" state=\"completed\" description=\"map\">\n/repo/p.go:3 has it, see ~/.claude/a.md\n</background-result>"
	report := said("synthetic", back)
	report["description"] = "map"
	path := exported(t, "/repo",
		said("user", "map it"),
		reply(10, launch("bushi-explorer", "ses_x"), launch("bushi-verifier", "ses_v")),
		idle("succeeded"),
		report,
		reply(20, called("read", map[string]any{"path": "p.go"}, map[string]any{"content": []map[string]any{{"text": "12345678"}}})),
		reply(30, called("subagent", map[string]any{"agent": "bushi-explorer", "prompt": "and the tests?", "sessionID": "ses_x"}, nil)),
		idle("succeeded"))
	child := func(id, agent, parent string, messages ...map[string]any) {
		from := exported(t, "/repo", messages...)
		raw, err := os.ReadFile(from)
		if err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(strings.TrimSuffix(path, ".jsonl"), "subagents", "agent-"+id+".jsonl"),
			strings.Replace(strings.ReplaceAll(strings.TrimSpace(string(raw)), `"msg_`, `"msg_`+id), `"id":"ses_1"`, `"id":"`+id+`","agent":"`+agent+`","parentID":"`+parent+`"`, 1))
	}
	child("ses_x", "bushi-explorer", "ses_1", said("user", "a quick map"),
		reply(100, shell("head -5 a.txt", "abcd", 0), called("read", map[string]any{"path": "p.go", "limit": 5}, nil)),
		reply(200, map[string]any{"type": "text", "text": "found"}), idle("succeeded"))
	child("ses_v", "bushi-verifier", "ses_1", reply(1000, shell("git commit -m 'fix: no'", "[feat/x 1234567] fix: no", 0)),
		reply(1100, refused("shell", map[string]any{"command": "rm x"}, "bushi dev: no")), idle("succeeded"))
	child("ses_n", "bushi-explorer", "ses_v", reply(5, map[string]any{"type": "text", "text": "nested"}), idle("succeeded"))

	s := session(t, path)
	if len(s.Explorers) != 1 {
		t.Fatalf("explorers %+v, want one", s.Explorers)
	}
	explorer := map[string]Spend{"claude-agent/sonnet": {Calls: 2, Input: 300, CacheWrite: 600, CacheRead: 4000, Output: 100}}
	want := Session{
		ID:      "ses_1",
		Commits: []Commit{{At: "2026-01-01T10:00:00Z", Branch: "feat/x", Subject: "fix: no", Conventional: true, Subagent: true, Tokens: 3300}},
		Stops:   2, Unknown: 2,
		Blocks: []Block{{"PreToolUse", "nothing"}}, Firings: map[string]int{"PreToolUse": 1}, FiringsSub: 1,
		Launches: map[string]map[string]int{"bushi-explorer": {"": 1}, "bushi-verifier": {"": 1}}, Verifiers: 1,
		Memory:        map[string]int{},
		Spend:         Spend{Calls: 3, Input: 60, CacheWrite: 900, CacheRead: 6000, Output: 150},
		SubagentSpend: Spend{Calls: 5, Input: 2405, CacheWrite: 1500, CacheRead: 10000, Output: 250},
		ByModel:       map[string]Spend{"claude-agent/sonnet": {Calls: 8, Input: 2465, CacheWrite: 2400, CacheRead: 16000, Output: 400}},
		ActiveMs:      5000,
		Explorers: []Launch{{ID: s.Explorers[0].ID, Agent: "ses_x", Requests: 2, MultiCall: 1, PeakContext: 2500, PromptChars: 11, OutputTokens: 1, RangedReads: 2,
			HandoffTokens: len(back) / 4, Resumes: 1, Breadth: true, ByModel: explorer}},
		Untied:       1,
		ReReadTokens: 2,
	}
	if !reflect.DeepEqual(s, want) {
		t.Errorf("got  %+v\nwant %+v", s, want)
	}
}

func TestAnExportWithoutAnExpectedFieldNamesIt(t *testing.T) {
	good := func() map[string]any {
		return map[string]any{"info": map[string]any{"id": "ses_1", "location": map[string]any{"directory": "/repo"}},
			"messages": []any{map[string]any{"id": "msg_a", "type": "assistant", "time": map[string]any{"created": 1}, "model": map[string]any{"id": "m", "providerID": "p"},
				"content": []any{map[string]any{"type": "tool", "id": "c", "name": "shell", "state": map[string]any{"status": "completed", "input": map[string]any{"command": "ls"}}}},
				"tokens":  map[string]any{"input": 1, "output": 1, "reasoning": 0, "cache": map[string]any{"read": 0, "write": 0}}},
				map[string]any{"id": "msg_b", "type": "idle", "time": map[string]any{"created": 2}, "outcome": "succeeded"},
				map[string]any{"id": "msg_c", "type": "compaction", "time": map[string]any{"created": 3}, "status": "completed"}}}
	}
	holder := map[string]int{"outcome": 1, "status": 2}
	for _, field := range []string{"info", "info.id", "info.location.directory", "messages", "type", "time.created", "model.id", "content", "tokens", "tokens.input", "tokens.output", "tokens.reasoning", "outcome", "status", "tokens.cache.read", "tokens.cache.write",
		"content.name", "content.state.status", "content.state.input.command"} {
		t.Run(field, func(t *testing.T) {
			doc := good()
			at := doc
			if field != "messages" && !strings.HasPrefix(field, "info") {
				at = doc["messages"].([]any)[holder[field]].(map[string]any)
			}
			keys := strings.Split(field, ".")
			for _, k := range keys[:len(keys)-1] {
				if list, ok := at[k].([]any); ok {
					at = list[0].(map[string]any)
				} else {
					at = at[k].(map[string]any)
				}
			}
			delete(at, keys[len(keys)-1])
			path := filepath.Join(t.TempDir(), "s.json")
			write(t, path, line(t, doc))
			if s, err := Analyze(path); err == nil || !strings.Contains(err.Error(), "no "+field) {
				t.Errorf("sessions %+v, error %v, want one naming %s", s, err, field)
			}
		})
	}
}
