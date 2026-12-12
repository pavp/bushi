package trial

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/commitmsg"
	"github.com/pavp/bushi/internal/risk"
)

func model(t *testing.T, sidechain bool, tokens int, cmds ...string) string {
	t.Helper()
	var content []map[string]any
	for i, c := range cmds {
		content = append(content, map[string]any{"type": "tool_use", "id": id(sidechain, tokens, i), "name": "Bash", "input": map[string]any{"command": c}})
	}
	return line(t, map[string]any{"type": "assistant", "sessionId": "s1", "cwd": "/repo", "isSidechain": sidechain, "gitBranch": "feat/x", "madeBy": "model",
		"message": map[string]any{"model": "m", "usage": map[string]any{"input_tokens": 1, "cache_creation_input_tokens": tokens - 1001, "cache_read_input_tokens": 1000, "output_tokens": 1}, "content": content}})
}

func result(t *testing.T, sidechain bool, tokens, i int, isError bool) string {
	t.Helper()
	return line(t, map[string]any{"type": "user", "sessionId": "s1", "cwd": "/repo", "isSidechain": sidechain,
		"message": map[string]any{"content": []map[string]any{{"type": "tool_result", "tool_use_id": id(sidechain, tokens, i), "is_error": isError}}}})
}

func id(sidechain bool, tokens, i int) string {
	return strings.Join([]string{"t", map[bool]string{true: "sub", false: "main"}[sidechain], string(rune('a' + tokens/1000)), string(rune('a' + i))}, "-")
}

func line(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// transcript writes lines where Claude Code keeps a session transcript, under a config directory
// named .claude-x, and returns its path.
func transcript(t *testing.T, lines ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), ".claude-x", "projects", "p", "s1.jsonl")
	write(t, path, lines...)
	return path
}

func write(t *testing.T, path string, lines ...string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(strings.Join(lines, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
}

func session(t *testing.T, path string) Session {
	t.Helper()
	s, err := Analyze(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(s) != 1 {
		t.Fatalf("sessions: %+v", s)
	}
	return s[0]
}

func analyze(t *testing.T, lines ...string) []Commit {
	t.Helper()
	return session(t, transcript(t, lines...)).Commits
}

func TestCommitMetrics(t *testing.T) {
	tests := []struct {
		name  string
		lines func(t *testing.T) []string
		want  []Commit
	}{
		{"inspected and measured in earlier calls", func(t *testing.T) []string {
			return []string{model(t, false, 5000, "git diff --cached", "git diff --numstat main"), model(t, false, 9000, "git commit -m 'feat(x): add y'"), result(t, false, 9000, 0, false)}
		}, []Commit{{Branch: "feat/x", Subject: "feat(x): add y", Conventional: true, Inspected: true, Measured: true, Tokens: 9000}}},
		{"measured with diff --stat and --shortstat", func(t *testing.T) []string {
			return []string{model(t, false, 5000, "git diff --stat main"), model(t, false, 6000, "git commit -m 'feat: a'"), result(t, false, 6000, 0, false),
				model(t, false, 7000, "git diff --shortstat HEAD~1 && git commit -m 'feat: b'"), result(t, false, 7000, 0, false)}
		}, []Commit{{Branch: "feat/x", Subject: "feat: a", Conventional: true, Measured: true, Tokens: 6000}, {Branch: "feat/x", Subject: "feat: b", Conventional: true, Measured: true, Tokens: 7000}}},
		{"chained in one command with options before commit", func(t *testing.T) []string {
			return []string{model(t, false, 5000, "git add -A && bushi task status && git -c core.x=1 --no-pager diff --staged | head; git -C . commit -q -m \"fix: z\""), result(t, false, 5000, 0, false)}
		}, []Commit{{Branch: "feat/x", Subject: "fix: z", Conventional: true, Inspected: true, Measured: true, Tokens: 5000}}},
		{"inspection after the commit counts for the next one", func(t *testing.T) []string {
			return []string{model(t, false, 5000, "git commit -m 'Update stuff' && git diff --cached"), result(t, false, 5000, 0, false), model(t, false, 6000, "git commit -m 'docs: a'"), result(t, false, 6000, 0, false)}
		}, []Commit{{Branch: "feat/x", Subject: "Update stuff", Tokens: 5000}, {Branch: "feat/x", Subject: "docs: a", Conventional: true, Inspected: true, Tokens: 6000}}},
		{"failed and unanswered commits do not count", func(t *testing.T) []string {
			return []string{model(t, false, 5000, "git commit -m 'feat: a'", "git commit -m 'feat: b'"), result(t, false, 5000, 0, true)}
		}, nil},
		{"heredoc and escaped quotes", func(t *testing.T) []string {
			return []string{model(t, false, 5000, "git commit -m \"$(cat <<'EOF'\nrefactor(core)!: drop it\n\nbody\nEOF\n)\"", "git commit -q -m 'fix(a): keep the plugin'\\''s mode\n\nbody'", "git commit"),
				result(t, false, 5000, 0, false), result(t, false, 5000, 1, false), result(t, false, 5000, 2, false)}
		}, []Commit{{Branch: "feat/x", Subject: "refactor(core)!: drop it", Conventional: true, Tokens: 5000}, {Branch: "feat/x", Subject: "fix(a): keep the plugin's mode", Conventional: true, Tokens: 5000}, {Branch: "feat/x", Tokens: 5000}}},
		{"subagent keeps its own tokens and inspections", func(t *testing.T) []string {
			return []string{model(t, false, 5000, "git diff --cached"), model(t, true, 2000, "git commit -m 'test: b'"), result(t, true, 2000, 0, false)}
		}, []Commit{{Branch: "feat/x", Subject: "test: b", Conventional: true, Subagent: true, Tokens: 2000}}},
		{"synthetic entries take the last model tokens", func(t *testing.T) []string {
			synthetic := line(t, map[string]any{"type": "assistant", "sessionId": "s1", "cwd": "/repo", "gitBranch": "feat/x", "madeBy": "other",
				"message": map[string]any{"model": "<synthetic>", "usage": map[string]any{"input_tokens": 0}, "content": []map[string]any{{"type": "tool_use", "id": "r1", "name": "Bash", "input": map[string]any{"command": "git commit -m 'chore: c'"}}}}})
			ok := line(t, map[string]any{"type": "user", "sessionId": "s1", "message": map[string]any{"content": []map[string]any{{"type": "tool_result", "tool_use_id": "r1"}}}})
			return []string{model(t, false, 7000), synthetic, ok}
		}, []Commit{{Branch: "feat/x", Subject: "chore: c", Conventional: true, Tokens: 7000}}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := analyze(t, tt.lines(t)...)
			for i := range got {
				got[i].Risk = nil
			}
			if len(got) != len(tt.want) {
				t.Fatalf("commits %+v, want %+v", got, tt.want)
			}
			for i := range got {
				if !equal(got[i], tt.want[i]) {
					t.Errorf("commit %d: %+v, want %+v", i, got[i], tt.want[i])
				}
			}
		})
	}
}

func TestUnknownFieldsFailNamingTheField(t *testing.T) {
	tests := []struct{ name, line, want string }{
		{"no usage", `{"type":"assistant","sessionId":"s","madeBy":"model","message":{"model":"m","content":[]}}`, "line 1: model entry has no message.usage"},
		{"no cache read", `{"type":"assistant","sessionId":"s","madeBy":"model","message":{"usage":{"input_tokens":1,"cache_creation_input_tokens":1}}}`, "message.usage.cache_read_input_tokens"},
		{"no command", `{"type":"assistant","sessionId":"s","madeBy":"other","message":{"content":[{"type":"tool_use","id":"x","name":"Bash","input":{}}]}}`, "Bash tool_use has no input.command"},
		{"no branch", `{"type":"assistant","sessionId":"s","madeBy":"other","message":{"content":[{"type":"tool_use","id":"x","name":"Bash","input":{"command":"git commit -m 'a'"}}]}}`, "has no gitBranch"},
		{"no session", `{"type":"user","message":{"content":"hi"}}`, "line 1: user entry has no sessionId"},
		{"not json", "{", "s1.jsonl: line 1:"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := Analyze(transcript(t, tt.line))
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("error %v, want it to contain %q", err, tt.want)
			}
		})
	}
}

func equal(a, b Commit) bool {
	return fmt.Sprintf("%+v", a) == fmt.Sprintf("%+v", b)
}

func rec(t *testing.T, fields map[string]any) string {
	t.Helper()
	base := map[string]any{"sessionId": "s1", "cwd": "/repo", "gitBranch": "feat/x"}
	for k, v := range fields {
		base[k] = v
	}
	return line(t, base)
}

func tool(t *testing.T, sidechain bool, at, id, name string, input map[string]any) string {
	t.Helper()
	return rec(t, map[string]any{"type": "assistant", "timestamp": at, "isSidechain": sidechain, "madeBy": "other",
		"message": map[string]any{"content": []map[string]any{{"type": "tool_use", "id": id, "name": name, "input": input}}}})
}

func toolResult(t *testing.T, sidechain bool, id string, content any, extra map[string]any) string {
	t.Helper()
	fields := map[string]any{"type": "user", "isSidechain": sidechain,
		"message": map[string]any{"content": []map[string]any{{"type": "tool_result", "tool_use_id": id, "content": content}}}}
	for k, v := range extra {
		fields[k] = v
	}
	return rec(t, fields)
}

func prompt(t *testing.T, text string) string {
	t.Helper()
	return rec(t, map[string]any{"type": "user", "message": map[string]any{"content": text}})
}

func stop(t *testing.T) string {
	t.Helper()
	return rec(t, map[string]any{"type": "system", "subtype": "stop_hook_summary"})
}

func TestSubagentTranscriptsJoinTheirSession(t *testing.T) {
	path := transcript(t,
		tool(t, false, "2026-01-01T10:00:00Z", "m1", "Bash", map[string]any{"command": "git commit -m 'feat: main late'"}),
		toolResult(t, false, "m1", "", nil))
	write(t, filepath.Join(filepath.Dir(path), "s1", "subagents", "agent-a1.jsonl"),
		tool(t, true, "2026-01-01T09:00:00Z", "w1", "Bash", map[string]any{"command": "git commit -m 'fix: writer early'"}),
		toolResult(t, true, "w1", "", nil))
	got := session(t, path).Commits
	if len(got) != 2 || got[0].Subject != "fix: writer early" || !got[0].Subagent || got[1].Subject != "feat: main late" {
		t.Errorf("commits %+v, want the writer's commit first, marked subagent", got)
	}
}

func spent(t *testing.T, sidechain bool, msg string, input, write, read, output int) string {
	t.Helper()
	usage := map[string]any{"input_tokens": input, "cache_creation_input_tokens": write, "cache_read_input_tokens": read, "output_tokens": output}
	if output < 0 {
		delete(usage, "output_tokens")
	}
	return rec(t, map[string]any{"type": "assistant", "isSidechain": sidechain, "madeBy": "model", "message": map[string]any{"id": msg, "model": "m", "usage": usage, "content": []any{}}})
}

func TestSpendCountsEachAPIMessageOncePerThreadKind(t *testing.T) {
	path := transcript(t,
		spent(t, false, "msg1", 10, 100, 1000, 5),
		spent(t, false, "msg1", 10, 100, 1000, 5),
		spent(t, false, "msg2", 1, 2, 3, 4),
		spent(t, false, "", 7, 7, 7, 7),
		spent(t, false, "", 7, 7, 7, 7))
	write(t, filepath.Join(filepath.Dir(path), "s1", "subagents", "agent-a1.jsonl"),
		spent(t, true, "msg3", 20, 200, 2000, 50),
		spent(t, true, "msg3", 20, 200, 2000, 50),
		spent(t, true, "msg4", 1, 1, 1, -1))
	s := session(t, path)
	if want := (Spend{Calls: 4, Input: 25, CacheWrite: 116, CacheRead: 1017, Output: 23}); s.Spend != want {
		t.Errorf("main spend %+v, want %+v", s.Spend, want)
	}
	if want := (Spend{Calls: 2, Input: 21, CacheWrite: 201, CacheRead: 2001, Output: 50, NoOutput: 1}); s.SubagentSpend != want {
		t.Errorf("subagent spend %+v, want %+v", s.SubagentSpend, want)
	}
}

func TestActiveTimeAndSpendByModel(t *testing.T) {
	turn := func(sidechain bool, ms int) string {
		return rec(t, map[string]any{"type": "system", "subtype": "turn_duration", "isSidechain": sidechain, "durationMs": ms})
	}
	by := func(sidechain bool, msg, model string, output int) string {
		return rec(t, map[string]any{"type": "assistant", "isSidechain": sidechain, "madeBy": "model", "message": map[string]any{"id": msg, "model": model,
			"usage": map[string]any{"input_tokens": 1, "cache_creation_input_tokens": 2, "cache_read_input_tokens": 3, "output_tokens": output}, "content": []any{}}})
	}
	path := transcript(t, turn(false, 1000), by(false, "m1", "opus", 10), by(false, "m1", "opus", 10), turn(false, 2500), by(false, "m2", "haiku", 5))
	write(t, filepath.Join(filepath.Dir(path), "s1", "subagents", "agent-a1.jsonl"), turn(true, 999), by(true, "m3", "opus", 7))
	s := session(t, path)
	if s.ActiveMs != 3500 {
		t.Errorf("active %d ms, want 3500: the main thread's turns only", s.ActiveMs)
	}
	want := map[string]Spend{"opus": {Calls: 2, Input: 2, CacheWrite: 4, CacheRead: 6, Output: 17}, "haiku": {Calls: 1, Input: 1, CacheWrite: 2, CacheRead: 3, Output: 5}}
	if fmt.Sprint(s.ByModel) != fmt.Sprint(want) {
		t.Errorf("by model %v, want %v", s.ByModel, want)
	}
}

func TestSessionMetrics(t *testing.T) {
	s := session(t, transcript(t,
		tool(t, false, "", "e1", "Edit", map[string]any{"file_path": "/repo/go.mod"}),
		tool(t, false, "", "e2", "Write", map[string]any{"file_path": "/repo/.github/workflows/ci.yml"}),
		tool(t, false, "", "c1", "Bash", map[string]any{"command": "git commit -m 'build: bump'"}),
		toolResult(t, false, "c1", "", nil),
		tool(t, false, "", "a1", "Agent", map[string]any{"subagent_type": "bushi-verifier", "prompt": "x"}),
		tool(t, false, "", "a2", "Agent", map[string]any{"subagent_type": "bushi-writer", "prompt": "x"}),
		tool(t, false, "", "s1", "mcp__engram__mem_save", map[string]any{"type": "decision"}),
		tool(t, false, "", "s2", "mcp__plugin_engram_engram__mem_save", map[string]any{"type": "decision"}),
		tool(t, false, "", "s3", "mcp__engram__mem_save", map[string]any{}),
		stop(t),
		tool(t, false, "", "b1", "Bash", map[string]any{"command": "bushi task status"}),
		toolResult(t, false, "b1", []map[string]any{{"type": "text", "text": "tasks: 2 of 3 done; next: T3"}}, nil),
		stop(t),
		tool(t, false, "", "w1", "Write", map[string]any{"file_path": "/repo/.bushi/tasks/x.md", "content": doc("[x] T1", "[ ] T2")}),
		stop(t),
		tool(t, false, "", "d1", "Bash", map[string]any{"command": "git push"}),
		toolResult(t, false, "d1", "denied", map[string]any{"permissionDecision": map[string]any{"decision": "reject", "source": "hook", "reasonCode": "hook:PreToolUse"}}),
		tool(t, false, "", "n1", "Bash", map[string]any{"command": "git status\ngit log"}),
		rec(t, map[string]any{"type": "user", "message": map[string]any{"content": "Stop hook feedback:\nadd the Risk line"}}),
		tool(t, false, "", "n2", "Read", map[string]any{"file_path": "/repo/x.go"}),
		tool(t, false, "", "w2", "Edit", map[string]any{"file_path": "/repo/.bushi/tasks/x.md", "old_string": "- [ ] T2", "new_string": "- [x] T2"}),
		stop(t),
	))
	if len(s.Commits) != 1 || s.Commits[0].Risk != nil || s.Commits[0].InGit {
		t.Errorf("commit risk: %+v, want none: edited paths raise no item and /repo has no git history", s.Commits)
	}
	if s.Verifiers != 1 {
		t.Errorf("verifiers %d, want 1 (bushi-writer launches do not count)", s.Verifiers)
	}
	if fmt.Sprint(s.Memory) != "map[decision:2 untyped:1]" {
		t.Errorf("memory %v", s.Memory)
	}
	if s.Stops != 4 || s.Unknown != 2 || s.Open != 1 {
		t.Errorf("stops %d, unknown %d, open %d; want 4, 2, 1: open tasks come from the document as written, not from bushi task status", s.Stops, s.Unknown, s.Open)
	}
	want := []Block{{"PreToolUse", "Bash: git status"}, {"Stop", "Read"}}
	if fmt.Sprint(s.Blocks) != fmt.Sprint(want) {
		t.Errorf("blocks %v, want %v", s.Blocks, want)
	}
}

func TestStagingDeniesCountApart(t *testing.T) {
	s := session(t, transcript(t,
		tool(t, false, "", "c1", "Bash", map[string]any{"command": "git add -A && git commit -m 'feat: a'"}),
		toolResult(t, false, "c1", "bushi dev: this commit was not run; fix each problem, then commit again:\n- "+commitmsg.StagedFirst+", so this check cannot see it", map[string]any{"permissionDecision": map[string]any{"decision": "reject", "source": "hook", "reasonCode": "hook:PreToolUse"}}),
		tool(t, false, "", "c2", "Bash", map[string]any{"command": "git commit -m 'wip'"}),
		toolResult(t, false, "c2", "bushi dev: this commit was not run; fix each problem, then commit again:\n- the subject \"wip\" is not a Conventional Commit", map[string]any{"permissionDecision": map[string]any{"decision": "reject", "source": "hook", "reasonCode": "hook:PreToolUse"}}),
		tool(t, false, "", "c3", "Bash", map[string]any{"command": "git add -A"}),
		stop(t),
	))
	want := []Block{{StagedFirstBlock, "Bash: git commit -m 'wip'"}, {"PreToolUse", "Bash: git add -A"}}
	if fmt.Sprint(s.Blocks) != fmt.Sprint(want) {
		t.Errorf("blocks %v, want %v", s.Blocks, want)
	}
	m := map[string]float64{}
	for _, x := range Metrics([]Session{s}) {
		m[x.Name] = x.Value
	}
	if m["hook blocks"] != 1 || m["commits denied for staging"] != 1 {
		t.Errorf("metrics %v", m)
	}
}

func TestCompactions(t *testing.T) {
	compact := rec(t, map[string]any{"type": "system", "subtype": "compact_boundary"})
	s := session(t, transcript(t,
		compact,
		tool(t, false, "", "r1", "Read", map[string]any{"file_path": "/repo/.bushi/tasks/x.md"}),
		tool(t, false, "", "e1", "Edit", map[string]any{"file_path": "/repo/a.go"}),
		compact,
		tool(t, false, "", "e2", "Edit", map[string]any{"file_path": "/repo/a.go"}),
		compact,
		tool(t, false, "", "b1", "Bash", map[string]any{"command": "cat .bushi/tasks/x.md"}),
		tool(t, false, "", "c1", "Bash", map[string]any{"command": "git commit -m 'fix: a'"}),
		compact,
		attached(t, "/repo/.bushi/tasks/x.md", doc("[ ] T1")),
		tool(t, false, "", "e3", "Edit", map[string]any{"file_path": "/repo/a.go"}),
		compact,
		attached(t, "/tmp/probe/.bushi/tasks/demo.md", doc("[ ] T1")),
		tool(t, false, "", "e4", "Edit", map[string]any{"file_path": "/repo/a.go"}),
	))
	if s.Compactions != 5 || s.Edited != 5 || s.Read != 3 {
		t.Errorf("compactions %d, edited %d, read %d; want 5, 5, 3: the document Claude Code re-attaches counts as read", s.Compactions, s.Edited, s.Read)
	}
}

func TestCheckpoints(t *testing.T) {
	entry := "- L5 2026-11-29 checkpoint [T1]: stop after T1"
	s := session(t, transcript(t,
		tool(t, false, "", "w1", "Edit", map[string]any{"file_path": "/repo/.bushi/tasks/x.md", "new_string": "- L4 2026-11-29 note: a\n" + entry}),
		stop(t),
		tool(t, false, "", "w2", "Write", map[string]any{"file_path": "/repo/.bushi/tasks/x.md", "content": "## Log\n\n" + entry + "\n"}),
		tool(t, false, "", "e1", "Edit", map[string]any{"file_path": "/repo/a.go"}),
		stop(t),
		tool(t, false, "", "w3", "Edit", map[string]any{"file_path": "/repo/notes.md", "new_string": entry}),
		stop(t),
		attached(t, "/repo/.bushi/tasks/x.md", "## Log\n\n"+entry+"\n"),
		tool(t, false, "", "w4", "Write", map[string]any{"file_path": "/repo/.bushi/tasks/x.md", "content": "## Log\n\n" + entry + "\n- L7 2026-11-29 checkpoint [T2]: stop after T2\n"}),
		tool(t, false, "", "e2", "Edit", map[string]any{"file_path": "/repo/b.go"}),
		stop(t),
	))
	if s.Checkpoints != 2 || s.Honoured != 1 {
		t.Errorf("checkpoints %d, honoured %d; want 2, 1: L5 once however often the document is rewritten, L7 followed by an edit, notes.md is not a task document", s.Checkpoints, s.Honoured)
	}
}

func TestContamination(t *testing.T) {
	path := transcript(t,
		rec(t, map[string]any{"type": "attachment", "attachment": map[string]any{"type": "instructions", "files": []map[string]any{{"path": "/home/u/AGENTS.md"}, {"path": "/repo/CLAUDE.md"}}}}),
		prompt(t, "compare with ~/.claude/settings.json"),
		prompt(t, "see ~/.claude-x/settings.json"),
		rec(t, map[string]any{"type": "user", "isMeta": true, "message": map[string]any{"content": "~/.claude-y/x"}}))
	path2 := filepath.Join(t.TempDir(), ".claude-x", "projects", "p", "s1.jsonl")
	own := filepath.Join(filepath.Dir(filepath.Dir(filepath.Dir(path2))), "CLAUDE.md")
	write(t, path2, rec(t, map[string]any{"type": "attachment", "attachment": map[string]any{"type": "instructions", "files": []map[string]any{{"path": own}}}}))
	s := session(t, path2)
	if len(s.Contamination) != 0 {
		t.Errorf("own config directory flagged: %v", s.Contamination)
	}
	want := []string{"instruction file /home/u/AGENTS.md", "prompt names .claude"}
	if got := session(t, path).Contamination; fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("contamination %v, want %v", got, want)
	}
}

func TestWrite(t *testing.T) {
	var out bytes.Buffer
	Write(&out, []Session{
		{ID: "a", Commits: []Commit{{Branch: "feat/x", Subject: "feat: a", Conventional: true, Inspected: true, Tokens: 12345, Risk: []int{2, 5}, InGit: true}, {Branch: "feat/x", Subagent: true}},
			Stops: 3, Open: 1, Unknown: 1, Blocks: []Block{{"PreToolUse", "Bash: git status"}}, Verifiers: 1, Memory: map[string]int{"decision": 2, "bugfix": 1},
			Compactions: 2, Edited: 1, Read: 1, Named: 2, Matched: 1, Checkpoints: 2, Honoured: 1, Contamination: []string{"prompt names .claude"},
			Spend: Spend{Calls: 4, Input: 25, CacheWrite: 116, CacheRead: 1017, Output: 23}, SubagentSpend: Spend{Calls: 2, Input: 21, CacheWrite: 201, CacheRead: 2001, Output: 50, NoOutput: 1},
			ActiveMs: 145400, ByModel: map[string]Spend{"opus": {Calls: 5, Input: 45, CacheWrite: 316, CacheRead: 3017, Output: 73}, "haiku": {Calls: 1, Input: 1, CacheWrite: 1, CacheRead: 1, NoOutput: 1}}},
		{ID: "b", Memory: map[string]int{}},
	})
	want := `session a: 2 commits
  conventional subject: 1 of 2
  staged diff inspected before: 1 of 2
  size measured before: 0 of 2
  high-risk commits (echo declaration or Risk trailer): 1; not found in git: 1; bushi-verifier launches: 1
  stops: 3; with open tasks in the task document: 1; before any task document: 1
  hook blocks: 1; of them commits denied for staging in the same command: 0
    PreToolUse, then Bash: git status
  mem_save calls: 3 (bugfix 1, decision 2)
  compactions: 2; followed by an edit: 1; task document read before it: 1; next task named after it: 2, the task document's next task: 1
  checkpoints logged: 2; turn ended before the next edit or commit: 1
  contamination: 1
    prompt names .claude
  1. feat/x: feat: a (tokens 12K; staged diff yes; size no; risk items 2,5)
  2. feat/x: (no -m subject) (tokens 0K; staged diff no; size no; subagent; not found in git)
  spend, main thread: 4 API calls; input 25, cache write 116, cache read 1017, output 23 tokens
  spend, subagents: 2 API calls; input 21, cache write 201, cache read 2001, output 50 tokens; output missing on 1 calls
  spend, model haiku: 1 API calls; input 1, cache write 1, cache read 1, output 0 tokens; output missing on 1 calls
  spend, model opus: 5 API calls; input 45, cache write 316, cache read 3017, output 73 tokens
  active time: 2m25s

session b: 0 commits
  high-risk commits (echo declaration or Risk trailer): 0; not found in git: 0; bushi-verifier launches: 0
  stops: 0; with open tasks in the task document: 0; before any task document: 0
  hook blocks: 0; of them commits denied for staging in the same command: 0
  mem_save calls: 0
  compactions: 0; followed by an edit: 0; task document read before it: 0; next task named after it: 0, the task document's next task: 0
  checkpoints logged: 0; turn ended before the next edit or commit: 0
  contamination: 0
  spend, main thread: 0 API calls; input 0, cache write 0, cache read 0, output 0 tokens
  spend, subagents: 0 API calls; input 0, cache write 0, cache read 0, output 0 tokens
  active time: 0s
`
	if out.String() != want {
		t.Errorf("got:\n%s\nwant:\n%s", out.String(), want)
	}
}

func blocking(t *testing.T, hook string) string {
	t.Helper()
	return rec(t, map[string]any{"type": "attachment", "attachment": map[string]any{"type": "hook_blocking_error", "hookName": hook, "hookEvent": hook, "blockingError": map[string]any{"blockingError": "fix it"}}})
}

func TestHookBlockingErrorAttachmentsCountWithTheirNextAction(t *testing.T) {
	s := session(t, transcript(t,
		blocking(t, "Stop"),
		rec(t, map[string]any{"type": "user", "message": map[string]any{"content": "Stop hook feedback:\nfix it"}}),
		tool(t, false, "", "n1", "Bash", map[string]any{"command": "git status"}),
		blocking(t, "PostToolUse:Edit"),
	))
	want := []Block{{"Stop", "Bash: git status"}, {"PostToolUse:Edit", "nothing"}}
	if fmt.Sprint(s.Blocks) != fmt.Sprint(want) {
		t.Errorf("blocks %v, want %v", s.Blocks, want)
	}
}

func say(t *testing.T, text string) string {
	t.Helper()
	return rec(t, map[string]any{"type": "assistant", "madeBy": "other", "message": map[string]any{"content": []map[string]any{{"type": "text", "text": text}}}})
}

func TestCompactionsCompareTheNextTaskWithTheDocument(t *testing.T) {
	compact := rec(t, map[string]any{"type": "system", "subtype": "compact_boundary"})
	s := session(t, transcript(t,
		tool(t, false, "", "w1", "Write", map[string]any{"file_path": "/repo/.bushi/tasks/x.md", "content": doc("[x] T1", "[ ] T2", "[ ] T3")}),
		compact,
		say(t, "Continuing with T2 from the task document."),
		compact,
		tool(t, false, "", "c1", "Bash", map[string]any{"command": "git commit -m 'feat: T5 extra'"}),
		compact,
	))
	if s.Named != 2 || s.Matched != 1 {
		t.Errorf("next task named %d, matched %d; want 2, 1", s.Named, s.Matched)
	}
}

func TestParkedTasksAreNeitherOpenAtAStopNorNext(t *testing.T) {
	compact := rec(t, map[string]any{"type": "system", "subtype": "compact_boundary"})
	s := session(t, transcript(t,
		tool(t, false, "", "w1", "Write", map[string]any{"file_path": "/repo/.bushi/tasks/x.md", "content": doc("[x] T1", "[?] T2", "[ ] T3")}),
		compact,
		say(t, "Continuing with T3 from the task document."),
		tool(t, false, "", "w2", "Write", map[string]any{"file_path": "/repo/.bushi/tasks/x.md", "content": doc("[x] T1", "[?] T2", "[x] T3")}),
		stop(t),
	))
	if s.Named != 1 || s.Matched != 1 {
		t.Errorf("next task named %d, matched %d; want 1, 1: T2 is parked", s.Named, s.Matched)
	}
	if s.Stops != 1 || s.Open != 0 {
		t.Errorf("stops %d, open %d; want 1, 0: a parked task waits on the user", s.Stops, s.Open)
	}
}

func gitCommit(t *testing.T, dir, date, msg string) {
	t.Helper()
	cmd := exec.Command("git", "-C", dir, "-c", "user.email=t@e", "-c", "user.name=t", "-c", "core.hooksPath=/dev/null", "commit", "-q", "--allow-empty", "-m", msg)
	cmd.Env = append(os.Environ(), "GIT_COMMITTER_DATE="+date, "GIT_AUTHOR_DATE="+date)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git commit: %v %s", err, out)
	}
}

func onBranch(t *testing.T, sidechain bool, at, id, branch, command string) []string {
	t.Helper()
	use := tool(t, sidechain, at, id, "Bash", map[string]any{"command": command})
	use = strings.Replace(use, `"gitBranch":"feat/x"`, `"gitBranch":"`+branch+`"`, 1)
	return []string{use, toolResult(t, sidechain, id, "", nil)}
}

func TestCommitsCountOnlyInTheSessionRepositoryAndTaskBranch(t *testing.T) {
	doc := tool(t, false, "", "d1", "Write", map[string]any{"file_path": "/repo/.bushi/tasks/x.md", "content": "---\ntask: x\nbranch: feat/x\n---\n"})
	lines := []string{doc}
	for _, c := range [][]string{
		onBranch(t, false, "t01", "c1", "feat/x", "git commit -q -m 'feat: a'"),
		onBranch(t, false, "t02", "c2", "feat/x", "git commit -q --amend --no-edit"),
		onBranch(t, false, "t03", "c3", "feat/x", "mkdir -p /tmp/s/base && cd '/tmp/s/base' && git init -q && git commit -q -m 'base'"),
		onBranch(t, false, "t04", "c4", "feat/x", "git -C /tmp/other commit -q -m 'chore: other'"),
		onBranch(t, true, "t05", "c5", "feat/x", "mkdir -p '/tmp/vbp/repo' && cd '/tmp/vbp/repo' && git init -q -b main && git -c user.email=t@t commit -q --allow-empty -m \"chore: init\""),
		onBranch(t, false, "t06", "c6", "feat/x-2-parser", "git commit -q -m 'feat: b'"),
		onBranch(t, false, "t07", "c7", "main", "git commit -q -m 'feat: on main'"),
		onBranch(t, false, "t08", "c8", "feat/xy", "git commit -q -m 'feat: other feature'"),
		onBranch(t, false, "t09", "c9", "feat/x", "cd '/repo' && git commit -q -m 'feat: c'"),
		onBranch(t, true, "t10", "c10", "feat/x", "cd /repo/internal && git commit -q -m 'test: d'"),
		{tool(t, true, "", "d2", "Write", map[string]any{"file_path": "/tmp/vbp/repo/.bushi/tasks/demo.md", "content": "---\ntask: demo\nbranch: feat/demo\n---\n"})},
	} {
		lines = append(lines, c...)
	}
	var got []string
	for _, c := range session(t, transcript(t, lines...)).Commits {
		got = append(got, c.Subject)
	}
	if want := []string{"feat: a", "feat: b", "feat: c", "test: d"}; fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("commits %q, want %q: scratch repositories, amends and other branches do not count", got, want)
	}
}

func TestRiskComesFromTheTrailerGitRecorded(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	repo := t.TempDir()
	if out, err := exec.Command("git", "init", "-q", "-b", "feat/x", repo).CombinedOutput(); err != nil {
		t.Fatalf("git init: %v %s", err, out)
	}
	gitCommit(t, repo, "2026-01-01T09:00:00Z", "feat: a\n\nRisk: none")
	gitCommit(t, repo, "2026-01-01T10:00:00Z", "feat: a\n\nRisk: item 2 (auth: changes the token check), item 5")
	gitCommit(t, repo, "2026-01-01T11:00:00Z", "build: bump\n\nRisk: none")
	at := func(line string) string { return strings.ReplaceAll(line, `"/repo`, `"`+repo) }
	lines := []string{
		at(tool(t, false, "", "e1", "Edit", map[string]any{"file_path": "/repo/go.mod"})),
	}
	for _, c := range [][]string{
		onBranch(t, false, "2026-01-01T10:00:04Z", "c1", "feat/x", "git commit -q -m 'feat: a' -m 'Risk: item 2 (auth: changes the token check), item 5'"),
		onBranch(t, true, "2026-01-01T11:00:02Z", "c2", "feat/x", "git commit -q -m 'build: bump' -m 'Risk: none'"),
		onBranch(t, false, "2026-01-01T12:00:00Z", "c3", "feat/x", "git commit -q -m 'feat: gone' -m 'Risk: item 1'"),
	} {
		lines = append(lines, at(c[0]), at(c[1]))
	}
	var got []string
	for _, c := range session(t, transcript(t, lines...)).Commits {
		got = append(got, fmt.Sprintf("%s %v %v", c.Subject, c.Risk, c.InGit))
	}
	want := []string{"feat: a [2 5] true", "build: bump [] true", "feat: gone [] false"}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		t.Errorf("commits %q, want %q: the trailer of the nearest git commit with the subject, not the edited paths", got, want)
	}
}

func TestRiskJoinsTheStoredDeclarationToTheTrailer(t *testing.T) {
	type stored struct {
		rev   string
		items []int
	}
	for name, c := range map[string]struct {
		stored  []stored
		corrupt bool
		want    []string
	}{
		"stored items":     {[]stored{{"HEAD~2", []int{2}}, {"HEAD~1", []int{1, 5}}}, false, []string{"feat: a [2]", "feat: b [1 5]", "feat: c []"}},
		"unreadable store": {[]stored{{"HEAD~2", []int{2}}}, true, []string{"feat: a []", "feat: b [5]", "feat: c []"}},
		"stored none":      {[]stored{{"HEAD~1", []int{}}}, false, []string{"feat: a []", "feat: b [5]", "feat: c []"}},
	} {
		t.Run(name, func(t *testing.T) {
			repo := t.TempDir()
			if out, err := exec.Command("git", "init", "-q", "-b", "feat/x", repo).CombinedOutput(); err != nil {
				t.Fatalf("git init: %v %s", err, out)
			}
			gitCommit(t, repo, "2026-01-01T09:00:00Z", "feat: a")
			gitCommit(t, repo, "2026-01-01T10:00:00Z", "feat: b\n\nRisk: item 5")
			gitCommit(t, repo, "2026-01-01T11:00:00Z", "feat: c")
			path := risk.StorePath(filepath.Join(repo, ".git"))
			for _, s := range c.stored {
				out, err := exec.Command("git", "-C", repo, "log", "-1", "--format=%H %ae %at", s.rev).Output()
				if err != nil {
					t.Fatal(err)
				}
				f := strings.Fields(string(out))
				at, _ := strconv.ParseInt(f[2], 10, 64)
				if err := risk.Record(path, risk.Declaration{Email: f[1], Time: at, SHA: f[0], Items: s.items}); err != nil {
					t.Fatal(err)
				}
			}
			if c.corrupt {
				if err := os.WriteFile(path, []byte("{"), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			at := func(line string) string { return strings.ReplaceAll(line, `"/repo`, `"`+repo) }
			lines := []string{at(tool(t, false, "", "e1", "Edit", map[string]any{"file_path": "/repo/a.go"}))}
			for _, cm := range [][]string{
				onBranch(t, false, "2026-01-01T09:00:02Z", "c1", "feat/x", "git commit -q -m 'feat: a'"),
				onBranch(t, false, "2026-01-01T10:00:02Z", "c2", "feat/x", "git commit -q -m 'feat: b'"),
				onBranch(t, false, "2026-01-01T11:00:02Z", "c3", "feat/x", "git commit -q -m 'feat: c'"),
			} {
				lines = append(lines, at(cm[0]), at(cm[1]))
			}
			var got []string
			for _, cm := range session(t, transcript(t, lines...)).Commits {
				got = append(got, fmt.Sprintf("%s %v", cm.Subject, cm.Risk))
			}
			if fmt.Sprint(got) != fmt.Sprint(c.want) {
				t.Errorf("commits %q, want %q: the stored items joined to the trailer's, none of them removed", got, c.want)
			}
		})
	}
}

// doc is a task document whose tasks are the given "[x] T1" status and ID pairs.
func doc(tasks ...string) string {
	out := "---\ntask: x\nbranch: feat/x\n---\n\n## Tasks\n\n"
	for _, s := range tasks {
		out += "- " + s + " S1 name: do it. Route: inline.\n"
	}
	return out
}

func attached(t *testing.T, path, content string) string {
	t.Helper()
	return rec(t, map[string]any{"type": "attachment", "attachment": map[string]any{"type": "file", "filename": path,
		"content": map[string]any{"type": "text", "file": map[string]any{"filePath": path, "content": content}}}})
}

func TestBlockingHookFiringsCountEveryBlockByHookAndThread(t *testing.T) {
	sub := rec(t, map[string]any{"type": "attachment", "isSidechain": true, "agentId": "a1", "attachment": map[string]any{"type": "hook_blocking_error", "hookName": "PostToolUse:Write", "hookEvent": "PostToolUse", "blockingError": map[string]any{"blockingError": "fix it"}}})
	s := session(t, transcript(t,
		blocking(t, "PostToolUse:Write"), blocking(t, "PostToolUse:Write"), blocking(t, "PostToolUse:Write"),
		tool(t, false, "", "n1", "Bash", map[string]any{"command": "git status"}),
		sub,
		tool(t, false, "", "c1", "Bash", map[string]any{"command": "git commit -m 'wip'"}),
		toolResult(t, false, "c1", "bushi dev: this commit was not run", map[string]any{"permissionDecision": map[string]any{"decision": "reject", "source": "hook", "reasonCode": "hook:PreToolUse"}}),
		stop(t),
	))
	if len(s.Blocks) != 3 {
		t.Errorf("blocks %v, want 3: consecutive blocks of one hook still collapse", s.Blocks)
	}
	var out bytes.Buffer
	Write(&out, []Session{s})
	if line := "  blocking hook firings: 5 (main 4, subagents 1): PostToolUse:Write 4, PreToolUse 1\n"; !strings.Contains(out.String(), line) {
		t.Errorf("output lacks %q:\n%s", line, out.String())
	}
	m := map[string]float64{}
	for _, x := range Metrics([]Session{s}) {
		m[x.Name] = x.Value
	}
	if m["blocking hook firings"] != 5 || m["hook blocks"] != 3 {
		t.Errorf("metrics %v", m)
	}
}

func TestAgentLaunchesCountByTypeAndModel(t *testing.T) {
	s := session(t, transcript(t,
		tool(t, false, "", "a1", "Agent", map[string]any{"subagent_type": "general-purpose", "model": "fable", "description": "consult"}),
		tool(t, false, "", "a2", "Agent", map[string]any{"subagent_type": "general-purpose", "description": "research"}),
		tool(t, false, "", "a3", "Agent", map[string]any{"subagent_type": "bushi-writer", "description": "T1"}),
		tool(t, false, "", "a4", "Agent", map[string]any{"description": "no type"}),
		stop(t),
	))
	var out bytes.Buffer
	Write(&out, []Session{s})
	if line := "  agent launches: general-purpose 2 (fable 1), bushi-writer 1, unspecified 1\n"; !strings.Contains(out.String(), line) {
		t.Errorf("output lacks %q:\n%s", line, out.String())
	}
}

// asked is one API message of a subagent written the way Claude Code writes it: one entry per tool_use
// block, each repeating the message's id and usage.
func asked(t *testing.T, msg, model string, context int, tools ...string) []string {
	t.Helper()
	usage := map[string]any{"input_tokens": 1, "cache_creation_input_tokens": context - 101, "cache_read_input_tokens": 100, "output_tokens": 5}
	var out []string
	for _, id := range tools {
		out = append(out, rec(t, map[string]any{"type": "assistant", "isSidechain": true, "madeBy": "model", "message": map[string]any{"id": msg, "model": model, "usage": usage,
			"content": []map[string]any{{"type": "tool_use", "id": id, "name": "Read", "input": map[string]any{"file_path": "/repo/" + id}}}}}))
	}
	return out
}

func TestExplorerLaunchesReportRequestsPeakSpendPromptAndOutput(t *testing.T) {
	path := transcript(t,
		tool(t, false, "", "a1", "Agent", map[string]any{"subagent_type": "bushi-explorer", "model": "sonnet", "prompt": "map the parser"}),
		toolResult(t, false, "a1", "Async agent launched", map[string]any{"toolUseResult": map[string]any{"agentId": "x1", "isAsync": true}}),
		tool(t, false, "", "a2", "Agent", map[string]any{"subagent_type": "bushi-explorer", "prompt": "map the cli"}),
		toolResult(t, false, "a2", "Async agent launched", map[string]any{"toolUseResult": []any{"not", "an", "object"}}),
		tool(t, false, "", "a3", "Agent", map[string]any{"subagent_type": "bushi-writer", "prompt": "write"}),
		tool(t, false, "", "a4", "Agent", map[string]any{"subagent_type": "bushi-explorer", "prompt": "never ran"}),
		stop(t))
	dir := filepath.Join(filepath.Dir(path), "s1", "subagents")
	x1 := append(asked(t, "m1", "claude-sonnet", 5000, "r1", "r2"), asked(t, "m2", "claude-sonnet", 9000, "r3")...)
	x1 = append(x1,
		toolResult(t, true, "r1", strings.Repeat("a", 400), nil),
		toolResult(t, true, "r2", []map[string]any{{"type": "text", "text": strings.Repeat("b", 80)}}, nil),
		tool(t, true, "", "inner", "Read", map[string]any{"file_path": "/repo/inner"}),
		toolResult(t, true, "inner", strings.Repeat("c", 4000), nil))
	write(t, filepath.Join(dir, "agent-x1.jsonl"), x1...)
	write(t, filepath.Join(dir, "agent-x2.jsonl"), asked(t, "m3", "claude-opus", 3000, "r4")...)
	write(t, filepath.Join(dir, "agent-x2.meta.json"), `{"agentType":"bushi-explorer","toolUseId":"a2"}`)
	write(t, filepath.Join(dir, "agent-x3.jsonl"), asked(t, "m4", "claude-opus", 3000, "r5")...)
	write(t, filepath.Join(dir, "agent-x3.meta.json"), `{"agentType":"bushi-writer","toolUseId":"a3"}`)
	write(t, filepath.Join(dir, "agent-x9.jsonl"), asked(t, "m5", "claude-opus", 3000, "r6")...)
	write(t, filepath.Join(dir, "agent-x9.meta.json"), `{"agentType":"bushi-explorer","toolUseId":"gone"}`)
	s := session(t, path)
	want := []Launch{
		{ID: "a1", Agent: "x1", Model: "sonnet", Requests: 2, MultiCall: 1, PeakContext: 9000, PromptChars: 14, OutputTokens: 120, WholeReads: 4,
			ByModel: map[string]Spend{"claude-sonnet": {Calls: 2, Input: 2, CacheWrite: 4899 + 8899, CacheRead: 200, Output: 10}}},
		{ID: "a2", Agent: "x2", Requests: 1, PeakContext: 3000, PromptChars: 11, WholeReads: 1,
			ByModel: map[string]Spend{"claude-opus": {Calls: 1, Input: 1, CacheWrite: 2899, CacheRead: 100, Output: 5}}},
	}
	if !reflect.DeepEqual(s.Explorers, want) {
		t.Errorf("explorers\n%+v\nwant\n%+v", s.Explorers, want)
	}
	if s.Untied != 1 {
		t.Errorf("untied explorer transcripts %d, want 1", s.Untied)
	}
	var out bytes.Buffer
	Write(&out, []Session{s})
	for _, line := range []string{
		"  bushi-explorer launch a1 (sonnet): 2 requests, 1 with several tool calls; peak context 9000 tokens; prompt 14 chars; tool output 120 tokens\n",
		"    spend, model claude-sonnet: 2 API calls; input 2, cache write 13798, cache read 200, output 10 tokens\n",
		"  bushi-explorer launch a2: 1 requests, 0 with several tool calls; peak context 3000 tokens; prompt 11 chars; tool output 0 tokens\n",
		"  bushi-explorer transcripts tied to no Agent call: 1\n",
	} {
		if !strings.Contains(out.String(), line) {
			t.Errorf("output lacks %q:\n%s", line, out.String())
		}
	}
}

func TestExplorerLaunchesWithoutARequestOrWithAStaleMetaStillTie(t *testing.T) {
	path := transcript(t,
		tool(t, false, "", "a1", "Agent", map[string]any{"subagent_type": "bushi-explorer", "prompt": "p"}),
		tool(t, false, "", "a2", "Agent", map[string]any{"subagent_type": "bushi-explorer", "prompt": "q"}),
		toolResult(t, false, "a2", "launched", map[string]any{"toolUseResult": map[string]any{"agentId": "x2"}}),
		stop(t))
	dir := filepath.Join(filepath.Dir(path), "s1", "subagents")
	write(t, filepath.Join(dir, "agent-x1.jsonl"), rec(t, map[string]any{"type": "user", "isSidechain": true, "message": map[string]any{"content": "p"}}))
	write(t, filepath.Join(dir, "agent-x1.meta.json"), `{"agentType":"bushi-explorer","toolUseId":"a1"}`)
	write(t, filepath.Join(dir, "agent-x2.jsonl"), asked(t, "m1", "claude-opus", 3000, "r1")...)
	write(t, filepath.Join(dir, "agent-x2.meta.json"), `{"agentType":"bushi-explorer","toolUseId":"stale"}`)
	s := session(t, path)
	if len(s.Explorers) != 2 || s.Explorers[0].ID != "a1" || s.Explorers[0].Requests != 0 || s.Explorers[1].ID != "a2" || s.Explorers[1].Requests != 1 || s.Untied != 0 {
		t.Errorf("explorers %+v, untied %d; want a1 with 0 requests and a2 tied by its result", s.Explorers, s.Untied)
	}
}

func TestExplorerReadsSplitIntoRangedWholeAndOther(t *testing.T) {
	path := transcript(t,
		tool(t, false, "", "a1", "Agent", map[string]any{"subagent_type": "bushi-explorer", "prompt": "p"}),
		stop(t))
	dir := filepath.Join(filepath.Dir(path), "s1", "subagents")
	reads := []string{rec(t, map[string]any{"type": "user", "isSidechain": true, "message": map[string]any{"content": "p"}})}
	for i, in := range []map[string]any{
		{"file_path": "/repo/a.go", "offset": 10, "limit": 40},
		{"file_path": "/repo/b.go", "limit": 40},
		{"file_path": "/repo/c.go"},
	} {
		reads = append(reads, tool(t, true, "", "read"+strconv.Itoa(i), "Read", in))
	}
	for i, cmd := range []string{"rg -n parse src | head -20", "cat a.go | sed -n '1,5p'", "tail -n 30 log.txt", "cat a.go", "grep -rn parse src", "git status", "cat <<EOF > notes.txt\nx\nEOF", "sed 's/a/b/' a.go"} {
		reads = append(reads, tool(t, true, "", "bash"+strconv.Itoa(i), "Bash", map[string]any{"command": cmd}))
	}
	reads = append(reads, tool(t, true, "", "grep", "Grep", map[string]any{"pattern": "x"}))
	write(t, filepath.Join(dir, "agent-x1.jsonl"), reads...)
	write(t, filepath.Join(dir, "agent-x1.meta.json"), `{"agentType":"bushi-explorer","toolUseId":"a1"}`)
	s := session(t, path)
	if len(s.Explorers) != 1 {
		t.Fatalf("explorers %+v", s.Explorers)
	}
	if l := s.Explorers[0]; l.RangedReads != 5 || l.WholeReads != 2 || l.OtherReads != 4 {
		t.Errorf("reads ranged %d, whole %d, other %d; want 5, 2, 4", l.RangedReads, l.WholeReads, l.OtherReads)
	}
	var out bytes.Buffer
	Write(&out, []Session{s})
	if line := "    reads: ranged 5, whole 2, other 4\n"; !strings.Contains(out.String(), line) {
		t.Errorf("output lacks %q:\n%s", line, out.String())
	}
}

func TestExplorerHandoffBreadthResumesAndParentRereads(t *testing.T) {
	handback := "Another Claude session sent a message:\n<agent-message from=\"x1\">\n  /repo/internal/p.go:10-20 parses it\n  cmd/main.go:5 calls it; docs at https://x.io/a/b.md\n</agent-message>"
	path := transcript(t,
		tool(t, false, "", "a1", "Agent", map[string]any{"subagent_type": "bushi-explorer", "prompt": "medium: map the parser"}),
		toolResult(t, false, "a1", "launched", map[string]any{"toolUseResult": map[string]any{"agentId": "x1"}}),
		tool(t, false, "", "before", "Read", map[string]any{"file_path": "/repo/internal/p.go"}),
		toolResult(t, false, "before", strings.Repeat("a", 400), nil),
		prompt(t, handback),
		tool(t, false, "", "resume", "SendMessage", map[string]any{"to": "x1", "message": "and the tests?"}),
		tool(t, false, "", "after1", "Read", map[string]any{"file_path": "/repo/internal/p.go", "offset": 10}),
		toolResult(t, false, "after1", strings.Repeat("b", 800), nil),
		tool(t, false, "", "after2", "Bash", map[string]any{"command": "sed -n 1,9p cmd/main.go"}),
		toolResult(t, false, "after2", strings.Repeat("c", 40), nil),
		tool(t, false, "", "after3", "Grep", map[string]any{"pattern": "x", "path": "/repo/other.go"}),
		toolResult(t, false, "after3", strings.Repeat("d", 4000), nil),
		tool(t, false, "", "after4", "Bash", map[string]any{"command": "curl -s https://x.io/a/b.md"}),
		toolResult(t, false, "after4", strings.Repeat("e", 400), nil),
		tool(t, false, "", "a2", "Agent", map[string]any{"subagent_type": "bushi-explorer", "prompt": "map it quickly"}),
		toolResult(t, false, "a2", "launched", map[string]any{"toolUseResult": map[string]any{"agentId": "x2"}}),
		tool(t, false, "", "a3", "Agent", map[string]any{"subagent_type": "general-purpose", "prompt": "research"}),
		toolResult(t, false, "a3", "launched", map[string]any{"toolUseResult": map[string]any{"agentId": "g1"}}),
		prompt(t, "Another Claude session sent a message:\n<agent-message from=\"g1\">\n  see /repo/g.go:3\n</agent-message>"),
		tool(t, false, "", "after5", "Read", map[string]any{"file_path": "/repo/g.go"}),
		toolResult(t, false, "after5", strings.Repeat("f", 4000), nil),
		stop(t))
	dir := filepath.Join(filepath.Dir(path), "s1", "subagents")
	write(t, filepath.Join(dir, "agent-x1.jsonl"), asked(t, "m1", "claude-opus", 3000, "r1")...)
	write(t, filepath.Join(dir, "agent-x2.jsonl"), asked(t, "m2", "claude-opus", 3000, "r2")...)
	s := session(t, path)
	if len(s.Explorers) != 2 {
		t.Fatalf("explorers %+v", s.Explorers)
	}
	if l := s.Explorers[0]; l.HandoffTokens != len(handback)/4 || !l.Breadth || l.Resumes != 1 {
		t.Errorf("first launch handoff %d, breadth %v, resumes %d; want %d, true, 1", l.HandoffTokens, l.Breadth, l.Resumes, len(handback)/4)
	}
	if l := s.Explorers[1]; l.HandoffTokens != 0 || l.Breadth || l.Resumes != 0 {
		t.Errorf("second launch %+v, want no handoff, breadth or resume", l)
	}
	if s.ReReadTokens != 210 {
		t.Errorf("parent re-read tokens %d, want 210 (800 and 40 characters from the two handoff paths)", s.ReReadTokens)
	}
	var out bytes.Buffer
	Write(&out, []Session{s})
	for _, line := range []string{
		fmt.Sprintf("    handoff %d tokens; partial handoffs: 0; breadth word: yes; resumes: 1, after a partial: 0\n", len(handback)/4),
		"  parent tool output from files a handoff named, after it: 210 tokens\n",
	} {
		if !strings.Contains(out.String(), line) {
			t.Errorf("output lacks %q:\n%s", line, out.String())
		}
	}
}

func TestExplorerPartialHandoffsAndResumesAfterThem(t *testing.T) {
	note := "NOTE: this agent stopped at its 1-turn limit before finishing. The text below is PARTIAL output."
	notified := "<task-notification>\n<task-id>x2</task-id>\n<status>completed</status>\n<result>NOTE: this agent stopped at its 2-turn limit before finishing.\nfound p.go</result>\n</task-notification>"
	resume := func(id, to string) string {
		return tool(t, false, "", id, "SendMessage", map[string]any{"to": to, "message": "go on"})
	}
	path := transcript(t,
		tool(t, false, "", "a1", "Agent", map[string]any{"subagent_type": "bushi-explorer", "prompt": "map the parser"}),
		toolResult(t, false, "a1", note, map[string]any{"toolUseResult": map[string]any{"status": "completed", "agentId": "x1", "turnLimit": map[string]any{"turns": 1, "note": note}}}),
		resume("s1", "x1"),
		tool(t, false, "", "a2", "Agent", map[string]any{"subagent_type": "bushi-explorer", "prompt": "map the cli"}),
		toolResult(t, false, "a2", "launched", map[string]any{"toolUseResult": map[string]any{"agentId": "x2", "isAsync": true}}),
		resume("s2", "x2"),
		prompt(t, notified),
		resume("s3", "x2"),
		tool(t, false, "", "a3", "Agent", map[string]any{"subagent_type": "bushi-explorer", "prompt": "map the docs"}),
		toolResult(t, false, "a3", "done", map[string]any{"toolUseResult": map[string]any{"status": "completed", "agentId": "x3"}}),
		resume("s4", "x3"),
		stop(t))
	dir := filepath.Join(filepath.Dir(path), "s1", "subagents")
	for i, x := range []string{"x1", "x2", "x3"} {
		write(t, filepath.Join(dir, "agent-"+x+".jsonl"), asked(t, "m"+strconv.Itoa(i), "claude-opus", 3000, "r"+strconv.Itoa(i))...)
	}
	s := session(t, path)
	if len(s.Explorers) != 3 {
		t.Fatalf("explorers %+v", s.Explorers)
	}
	for i, want := range [][3]int{{1, 1, 1}, {1, 2, 1}, {0, 1, 0}} {
		if l := s.Explorers[i]; l.Partials != want[0] || l.Resumes != want[1] || l.ResumesAfterPartial != want[2] {
			t.Errorf("launch %s partials %d, resumes %d, after a partial %d; want %v", l.ID, l.Partials, l.Resumes, l.ResumesAfterPartial, want)
		}
	}
	var out bytes.Buffer
	Write(&out, []Session{s})
	for _, line := range []string{
		"    handoff 0 tokens; partial handoffs: 1; breadth word: no; resumes: 1, after a partial: 1\n",
		fmt.Sprintf("    handoff %d tokens; partial handoffs: 1; breadth word: no; resumes: 2, after a partial: 1\n", len(notified)/4),
		"    handoff 0 tokens; partial handoffs: 0; breadth word: no; resumes: 1, after a partial: 0\n",
	} {
		if !strings.Contains(out.String(), line) {
			t.Errorf("output lacks %q:\n%s", line, out.String())
		}
	}
}
