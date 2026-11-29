package trial

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func model(t *testing.T, sidechain bool, tokens int, cmds ...string) string {
	t.Helper()
	var content []map[string]any
	for i, c := range cmds {
		content = append(content, map[string]any{"type": "tool_use", "id": id(sidechain, tokens, i), "name": "Bash", "input": map[string]any{"command": c}})
	}
	return line(t, map[string]any{"type": "assistant", "sessionId": "s1", "isSidechain": sidechain, "gitBranch": "feat/x", "madeBy": "model",
		"message": map[string]any{"model": "m", "usage": map[string]any{"input_tokens": 1, "cache_creation_input_tokens": tokens - 1001, "cache_read_input_tokens": 1000}, "content": content}})
}

func result(t *testing.T, sidechain bool, tokens, i int, isError bool) string {
	t.Helper()
	return line(t, map[string]any{"type": "user", "sessionId": "s1", "isSidechain": sidechain,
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
			synthetic := line(t, map[string]any{"type": "assistant", "sessionId": "s1", "gitBranch": "feat/x", "madeBy": "other",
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

func TestCommitRiskFromEditedPaths(t *testing.T) {
	s := session(t, transcript(t,
		tool(t, false, "", "e1", "Edit", map[string]any{"file_path": "/repo/go.mod"}),
		tool(t, false, "", "e2", "Write", map[string]any{"file_path": "/repo/.github/workflows/ci.yml"}),
		tool(t, false, "", "c1", "Bash", map[string]any{"command": "git commit -m 'build: bump'"}),
		toolResult(t, false, "c1", "", nil),
	))
	if len(s.Commits) != 1 || fmt.Sprint(s.Commits[0].Risk) != "[5]" {
		t.Errorf("commit risk: %+v, want items [5] from go.mod and the workflow", s.Commits)
	}
}

func TestWrite(t *testing.T) {
	var out bytes.Buffer
	Write(&out, []Session{
		{ID: "a", Commits: []Commit{{Branch: "feat/x", Subject: "feat: a", Conventional: true, Inspected: true, Tokens: 12345, Risk: []int{2, 5}}, {Branch: "feat/x", Subagent: true}}},
		{ID: "b"},
	})
	want := `session a: 2 commits
  conventional subject: 1 of 2
  staged diff inspected before: 1 of 2
  size measured before: 0 of 2
  high-risk commits (paths edited with Edit or Write): 1
  1. feat/x: feat: a (tokens 12K; staged diff yes; size no; risk items 2,5)
  2. feat/x: (no -m subject) (tokens 0K; staged diff no; size no; subagent)

session b: 0 commits
  high-risk commits (paths edited with Edit or Write): 0
`
	if out.String() != want {
		t.Errorf("got:\n%s\nwant:\n%s", out.String(), want)
	}
}
