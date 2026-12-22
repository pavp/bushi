package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/hooklog"
)

type piReply struct {
	Block                   bool
	Reason, Context, Notice string
}

// piSession is a repository on a feature branch and a way to relay events from a Pi session in it.
func piSession(t *testing.T) (repo, agentDir string, relay func(event string, payload map[string]any) piReply) {
	t.Helper()
	home := t.TempDir()
	repo, _ = filepath.EvalSymlinks(t.TempDir())
	agentDir, _ = filepath.EvalSymlinks(t.TempDir())
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, "claude"))
	t.Setenv("PI_CODING_AGENT_DIR", agentDir)
	t.Setenv("PI_CODING_AGENT", "true")
	t.Setenv("ENGRAM_PORT", "1")
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"config", "user.email", "t@example.com"}, {"config", "user.name", "t"},
		{"commit", "-q", "--allow-empty", "-m", "chore: start"}, {"switch", "-q", "-c", "feat/x"}} {
		if out, err := exec.Command("git", append([]string{"-C", repo}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v: %s", args, err, out)
		}
	}
	putPermissions(t, agentDir, `{"permissions":{"deny":[]}}`)
	return repo, agentDir, func(event string, payload map[string]any) piReply {
		t.Helper()
		payload["cwd"], payload["sessionId"] = repo, "s1"
		in, _ := json.Marshal(payload)
		old := stdin
		stdin = bytes.NewReader(in)
		defer func() { stdin = old }()
		var stdout, stderr bytes.Buffer
		if code := run([]string{"hook", "--runtime", "pi", event}, &stdout, &stderr); code != 0 || stderr.Len() != 0 {
			t.Fatalf("%s: exit %d, stderr %q", event, code, stderr.String())
		}
		var r piReply
		if stdout.Len() > 0 {
			if err := json.Unmarshal(stdout.Bytes(), &r); err != nil {
				t.Fatalf("%s: %v: %s", event, err, stdout.String())
			}
		}
		return r
	}
}

func bashCall(command string) map[string]any {
	return map[string]any{"toolName": "bash", "toolCallId": "c1", "input": map[string]any{"command": command}}
}

func fileCall(tool, path string) map[string]any {
	return map[string]any{"toolName": tool, "toolCallId": "c2", "input": map[string]any{"path": path}}
}

func TestPiToolCallsMeetBushisGuards(t *testing.T) {
	repo, agentDir, relay := piSession(t)
	if r := relay("tool-call", bashCall("git push --force origin main")); !r.Block || !strings.Contains(r.Reason, "force-pushes the default branch") {
		t.Errorf("force push: %+v", r)
	}
	if r := relay("tool-call", bashCall("git status")); r != (piReply{}) {
		t.Errorf("git status: %+v", r)
	}
	if r := relay("tool-call", fileCall("write", filepath.Join(agentDir, "bushi", "package", "index.ts"))); !r.Block {
		t.Errorf("a write to Bushi's own package passed: %+v", r)
	}
	if r := relay("tool-call", fileCall("edit", "@"+filepath.Join(repo, ".git", "bushi", "plan-gate.json"))); !r.Block {
		t.Errorf("an edit of the plan approvals passed through Pi's @ spelling: %+v", r)
	}
	if got, err := os.ReadFile(hooklog.DenialsPath(agentDir)); err != nil || !strings.Contains(string(got), "push-scope") {
		t.Errorf("denials in the agent directory: %q, %v", got, err)
	}
	if _, err := os.Stat(os.Getenv("CLAUDE_CONFIG_DIR")); !os.IsNotExist(err) {
		t.Errorf("a Pi event wrote to Claude Code's directory: %v", err)
	}
}

func backgroundCall(command, mode string, running int) map[string]any {
	call := toolCall("bash_background", map[string]any{"command": command})
	call["mode"], call["runningJobs"] = mode, running
	return call
}

func TestABackgroundCommandInPiMeetsTheChecksOfBash(t *testing.T) {
	_, agentDir, relay := piSession(t)
	rules := putPermissions(t, agentDir, `{"permissions":{"deny":["Bash(npm publish *)"]}}`)
	for command, reason := range map[string]string{
		"git push --force origin main":                   "force-pushes the default branch",
		"cd x && npm publish --tag next":                 "Bash(npm publish *)",
		"echo '{}' > " + rules:                           "permission rules",
		"echo \"Risk: none\" && git commit -m 'feat: x'": "run it in the foreground, without bash_background or a trailing &",
	} {
		if r := relay("tool-call", backgroundCall(command, "tui", 0)); !r.Block || !strings.Contains(r.Reason, reason) {
			t.Errorf("%s: %+v", command, r)
		}
	}
	if r := relay("tool-call", backgroundCall("npm test", "tui", 0)); r != (piReply{}) {
		t.Errorf("a command no check refuses: %+v", r)
	}
}

func TestARuleCanDenyOnlyBackgroundCommandsInPi(t *testing.T) {
	_, agentDir, relay := piSession(t)
	putPermissions(t, agentDir, `{"permissions":{"deny":["bash_background"]}}`)
	if r := relay("tool-call", backgroundCall("npm test", "tui", 0)); !r.Block || !strings.Contains(r.Reason, "the rule bash_background of") {
		t.Errorf("in the background: %+v", r)
	}
	if r := relay("tool-call", bashCall("npm test")); r != (piReply{}) {
		t.Errorf("in the foreground: %+v", r)
	}
}

func TestPiRefusesABackgroundCommandItCannotKeep(t *testing.T) {
	_, agentDir, relay := piSession(t)
	for _, tc := range []struct {
		mode    string
		running int
		reason  string
	}{{"tui", 24, ""}, {"rpc", 0, ""}, {"", 0, ""}, {"print", 0, "ends after one answer"}, {"json", 0, "ends after one answer"}, {"tui", 25, "25 background commands"}, {"rpc", 26, "26 background commands"}} {
		r := relay("tool-call", backgroundCall("npm test", tc.mode, tc.running))
		if r.Block != (tc.reason != "") || !strings.Contains(r.Reason, tc.reason) {
			t.Errorf("%s mode with %d running: %+v", tc.mode, tc.running, r)
		}
	}
	bash := bashCall("npm test")
	bash["mode"], bash["runningJobs"] = "print", 25
	if r := relay("tool-call", bash); r != (piReply{}) {
		t.Errorf("a command in the foreground: %+v", r)
	}
	putPermissions(t, agentDir, "{")
	if r := relay("tool-call", backgroundCall("npm test", "print", 0)); !r.Block || !strings.Contains(r.Notice, "base rules") {
		t.Errorf("the notice about the rules is lost: %+v", r)
	}
	if got, err := os.ReadFile(hooklog.DenialsPath(agentDir)); err != nil || !strings.Contains(string(got), "background-command") {
		t.Errorf("denials in the agent directory: %q, %v", got, err)
	}
}

func TestAPiEditNamedByAFileURLIsRefused(t *testing.T) {
	repo, agentDir, relay := piSession(t)
	for _, tool := range []string{"edit", "write"} {
		for _, path := range []string{"file://" + repo + "/a.go", "@file://" + repo + "/a.go", "FILE://" + repo + "/a.go", "\u00a0file://" + repo + "/a.go",
			"file://" + repo + "/.git//%2e%2e/bushi/plan-gate.json"} {
			if r := relay("tool-call", fileCall(tool, path)); !r.Block || !strings.Contains(r.Reason, "plain path") {
				t.Errorf("%s %q: %+v", tool, path, r)
			}
		}
	}
	if r := relay("tool-call", fileCall("write", filepath.Join(repo, "docs", "file:notes.md"))); r.Block {
		t.Errorf("a plain path was refused: %+v", r)
	}
	if got, err := os.ReadFile(hooklog.DenialsPath(agentDir)); err != nil || !strings.Contains(string(got), "file-url-path") {
		t.Errorf("denials in the agent directory: %q, %v", got, err)
	}
}

func TestATypedReplyInPiApprovesAWaitingPlan(t *testing.T) {
	repo, _, relay := piSession(t)
	doc := filepath.Join(repo, ".bushi", "tasks", "x.md")
	base, err := exec.Command("git", "-C", repo, "rev-parse", "--short", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	write := func(log string) piReply {
		t.Helper()
		body := "---\ntask: x\nbranch: feat/x\nbase: main\nbase-commit: " + strings.TrimSpace(string(base)) + "\ntest: true\ncreated: 2026-12-22\nbudget: 400\nbudget-source: default\nforecast: 20-40\ndelivery: chain\npublish:\nsubstacks:\nslices:\n  - 1 one T1 10-20\n  - 2 two T2 10-20\n---\n\nThe user gets x.\nWhy: it is missing.\nDone when: it works.\n\n## Specs\n\n- S1 [test]: it works.\n  User: \"x\"\n\n## Scope\n\n- In: x.\n\n## Tasks\n\n- [ ] T1 S1 One: do it. Route: inline.\n- [ ] T2 S1 Two: do it. Route: inline.\n\n## Notes\n\n## Log\n\n- L1 2026-12-22 user: \"x\"\n" + log
		if err := os.MkdirAll(filepath.Dir(doc), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(doc, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		return relay("tool-result", fileCall("write", doc))
	}
	edit := func() piReply { return relay("tool-call", fileCall("edit", filepath.Join(repo, "a.go"))) }
	if r := write(""); strings.Contains(r.Context, "invalid") {
		t.Fatalf("the plan is invalid: %s", r.Context)
	}
	if r := edit(); !r.Block {
		t.Fatalf("an edit passed while the plan waits: %+v", r)
	}
	settled := map[string]any{"outcome": "completed", "lastMessage": "The plan is ready."}
	if r := relay("before-settle", settled); r.Context != "" || !strings.Contains(r.Notice, "waits for your approval") {
		t.Errorf("a run that ends while the plan waits: %+v", r)
	}
	approval := "- L2 2026-12-22 approval: \"yes, chain\"\n"
	relay("input", map[string]any{"text": "yes, chain", "source": "extension"})
	write(approval)
	if r := edit(); !r.Block {
		t.Error("a message an extension sent approved the plan")
	}
	relay("input", map[string]any{"text": "yes, chain", "source": "interactive"})
	write(approval)
	if r := edit(); r.Block {
		t.Errorf("the user's reply did not approve the plan: %s", r.Reason)
	}
	if r := relay("session-start", map[string]any{"reason": "startup"}); !strings.Contains(r.Context, doc) || strings.Contains(r.Context, "Claude Code") {
		t.Errorf("session start: %+v", r)
	}
	want := "bushi: this session was just compacted; go on from: the task document " + doc + "; the current task: T1 One, in slice 1 one"
	if r := relay("compacted", map[string]any{}); !strings.HasPrefix(strings.ToLower(r.Context), strings.ToLower(want)) || !strings.Contains(r.Context, "its next step: read the task document") || !strings.Contains(r.Context, "there is no open checkpoint") {
		t.Errorf("after a compaction: %+v", r)
	}
	if r := relay("session-start", map[string]any{"reason": "reload"}); r != (piReply{}) {
		t.Errorf("reload: %+v", r)
	}
	if err := os.WriteFile(doc, []byte("broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	if r := relay("tool-result", fileCall("write", doc)); r.Block || !strings.Contains(r.Context, "is invalid; fix it now") {
		t.Errorf("an invalid document: %+v", r)
	}
}

func TestARunThatCompletesInPiMeetsBushisStopChecks(t *testing.T) {
	repo, _, relay := piSession(t)
	settle := func(outcome, last string) piReply {
		return relay("before-settle", map[string]any{"outcome": outcome, "lastMessage": last})
	}
	relay("session-start", map[string]any{"reason": "startup"})
	if err := os.MkdirAll(filepath.Join(repo, "internal", "auth"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(repo, "internal", "auth", "a.go"), []byte("package auth\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, outcome := range []string{"error", "aborted"} {
		if r := settle(outcome, "Done."); r != (piReply{}) {
			t.Errorf("%s: %+v", outcome, r)
		}
	}
	if r := settle("completed", "Done."); !strings.Contains(r.Context, "[R2]") || !strings.Contains(r.Context, "internal/auth/a.go") {
		t.Errorf("an undeclared high-risk item: %+v", r)
	}
	if r := settle("completed", "Done."); r != (piReply{}) {
		t.Errorf("the same work checked twice: %+v", r)
	}
	if err := os.WriteFile(filepath.Join(repo, "internal", "auth", "a.go"), []byte("package auth // b\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if r := settle("completed", "Done.\n\nRisk: security [R2] (auth)"); r != (piReply{}) {
		t.Errorf("a declared item: %+v", r)
	}
}

func TestPisOwnUsageGivesTheContextZones(t *testing.T) {
	_, _, relay := piSession(t)
	turn := func(tokens any) piReply {
		return relay("turn-end", map[string]any{"usage": map[string]any{"tokens": tokens, "contextWindow": 200000}, "model": "p/m"})
	}
	said := func(zone, used string) piReply {
		s := "bushi dev: context zone " + zone + ": usage reached about " + used + " tokens of a 183K-token usable context window."
		return piReply{Context: s, Notice: s}
	}
	for _, step := range []struct {
		tokens any
		want   piReply
	}{{50000, piReply{}}, {70000, piReply{}}, {nil, piReply{}}, {101000, said("high", "101K")}, {102000, piReply{}}, {150000, said("critical", "150K")}, {20000, piReply{}}} {
		if r := turn(step.tokens); r != step.want {
			t.Errorf("%v tokens: %+v, want %+v", step.tokens, r, step.want)
		}
	}
	prompt := map[string]any{"text": "go on", "source": "interactive"}
	if r := relay("input", prompt); r != said("normal", "20K") {
		t.Errorf("a change below high did not come with the next prompt: %+v", r)
	}
	if r := relay("input", prompt); r != (piReply{}) {
		t.Errorf("told twice: %+v", r)
	}
}

func TestTheContextReportInPi(t *testing.T) {
	repo, agentDir, relay := piSession(t)
	report := func(tokens any, extra map[string]any) []string {
		payload := map[string]any{"usage": map[string]any{"tokens": tokens, "contextWindow": 200000}, "model": "p/m"}
		for k, v := range extra {
			payload[k] = v
		}
		r := relay("context", payload)
		if r.Block || r.Context != "" {
			t.Errorf("the report is for the user alone: %+v", r)
		}
		return strings.Split(r.Notice, "\n")
	}
	none := "Task document: none for this branch"
	for _, tc := range []struct {
		name   string
		tokens any
		extra  map[string]any
		want   []string
	}{
		{"in use", 101000, nil, []string{"Context: 101K of 183K tokens (55%), zone high", "Pi compacts this session at 183K tokens", none}},
		{"compaction off", 20000, map[string]any{"compaction": map[string]any{"enabled": false}}, []string{"Context: 20K of 200K tokens (10%), zone normal", "Automatic compaction is off", none}},
		{"just compacted", nil, nil, []string{"Context: not known until the next answer", "Pi compacts this session at 183K tokens", none}},
		{"no window", nil, map[string]any{"usage": nil}, []string{"Context: Pi does not know this model's context window", none}},
		{"jobs", 20000, map[string]any{"jobs": []string{"job_1: npm run dev", "job_2: make"}}, []string{"Context: 20K of 183K tokens (10%), zone normal", "Pi compacts this session at 183K tokens", none, "Running in the background:", "  job_1: npm run dev", "  job_2: make"}},
	} {
		if got := report(tc.tokens, tc.extra); !slices.Equal(got, tc.want) {
			t.Errorf("%s:\n%q\nwant\n%q", tc.name, got, tc.want)
		}
	}
	doc := filepath.Join(repo, ".bushi", "tasks", "x.md")
	if err := os.MkdirAll(filepath.Dir(doc), 0o755); err != nil {
		t.Fatal(err)
	}
	src := "---\ntask: x\nbranch: feat/x\nslices:\n  - 1 first T1\n---\n\n## Tasks\n\n- [ ] T1 S1 Do it: now. Route: inline.\n\n## Log\n\n- L1 2026-12-22 user: \"go\"\n- L2 2026-12-22 checkpoint: stop here\n"
	if err := os.WriteFile(doc, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	want := []string{"Task document: " + doc, "Current task: T1 Do it, in slice 1 first", "Open checkpoint: L2 stop here"}
	if got := report(20000, nil); !slices.Equal(got[2:], want) {
		t.Errorf("with a task document:\n%q\nwant\n%q", got[2:], want)
	}
	if _, err := os.Stat(filepath.Join(agentDir, "bushi", "zones")); !os.IsNotExist(err) {
		t.Errorf("the report recorded a zone: %v", err)
	}
}

func TestAPiHookThatFailsAnswersNothingAndLogsInTheAgentDirectory(t *testing.T) {
	_, agentDir, _ := piSession(t)
	old := stdin
	defer func() { stdin = old }()
	for _, args := range [][]string{{"tool-call"}, {"retired"}, {}} {
		stdin = strings.NewReader("{")
		var stdout, stderr bytes.Buffer
		if code := run(append([]string{"hook", "--runtime", "pi"}, args...), &stdout, &stderr); code != 0 || stdout.Len()+stderr.Len() != 0 {
			t.Errorf("%v: exit %d, %q, %q", args, code, stdout.String(), stderr.String())
		}
	}
	if got, err := os.ReadFile(hooklog.Path(agentDir)); err != nil || !strings.Contains(string(got), "tool-call") {
		t.Errorf("hook log in the agent directory: %q, %v", got, err)
	}
	if _, err := os.Stat(os.Getenv("CLAUDE_CONFIG_DIR")); !os.IsNotExist(err) {
		t.Errorf("the failure was logged in Claude Code's directory: %v", err)
	}
}

func putPermissions(t *testing.T, agentDir, content string) string {
	t.Helper()
	path := filepath.Join(agentDir, "bushi", "permissions.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func toolCall(tool string, input map[string]any) map[string]any {
	return map[string]any{"toolName": tool, "toolCallId": "c3", "input": input}
}

func TestPiToolCallsMeetTheUsersPermissionRules(t *testing.T) {
	repo, agentDir, relay := piSession(t)
	path := putPermissions(t, agentDir, `{"permissions":{"deny":["Bash(npm publish *)","Read(plain.txt)","Read(vault/**)","Edit(locked.txt)","Read(/own/**)",
		"WebFetch(domain:example.com)","WebSearch","mcp__my-server","mcp__other__get_*","codemode"]}}`)
	refused := map[string]map[string]any{
		"Bash(npm publish *)":          bashCall("cd x && npm publish --tag next"),
		"Read(plain.txt)":              toolCall("read", map[string]any{"path": "@plain.txt"}),
		"Read(vault/**)":               toolCall("ls", map[string]any{"path": "vault"}),
		"Edit(locked.txt)":             toolCall("write", map[string]any{"path": "locked.txt", "content": "x"}),
		"Read(/own/**)":                toolCall("read", map[string]any{"path": agentDir + "/own/a"}),
		"WebFetch(domain:example.com)": toolCall("fetch_content", map[string]any{"urls": []string{"https://ok.org", "https://example.com/a"}}),
		"WebSearch":                    toolCall("web_search", map[string]any{"query": "x"}),
		"mcp__my-server":               toolCall("mcp__my_server__go", map[string]any{}),
		"mcp__other__get_*":            toolCall("mcp__other__get_x", map[string]any{}),
		"codemode":                     toolCall("codemode", map[string]any{"code": "1"}),
	}
	for rule, payload := range refused {
		if r := relay("tool-call", payload); !r.Block || !strings.Contains(r.Reason, rule) || !strings.Contains(r.Reason, path) {
			t.Errorf("%s: %+v", rule, r)
		}
	}
	for _, payload := range []map[string]any{
		bashCall("cat plain.txt"), bashCall("echo x > locked.txt"), toolCall("edit", map[string]any{"path": "plain.txt"}),
		toolCall("grep", map[string]any{"pattern": "x", "path": "vault"}), toolCall("grep", map[string]any{"pattern": "x", "glob": "**/plain.txt"}),
		toolCall("find", map[string]any{"pattern": "*", "path": "a/vault"}), toolCall("find", map[string]any{"pattern": "plain.txt"}),
		toolCall("fetch_content", map[string]any{"url": "https://EXAMPLE.com"}), toolCall("fetch_content", map[string]any{"url": "file://" + repo + "/plain.txt"}),
		toolCall("fetch_content", map[string]any{"url": "./plain.txt"}), toolCall("fetch_content", map[string]any{"url": "file://" + repo + "/pl%61in.txt"}),
		toolCall("fetch_content", map[string]any{"url": "FILE://localhost" + repo + "/pl%61in.txt"}), toolCall("source_check", map[string]any{"claim": "x"}),
		toolCall("read", map[string]any{"path": "file://" + repo + "/plain.txt"}),
	} {
		if r := relay("tool-call", payload); !r.Block {
			t.Errorf("%v passed: %+v", payload, r)
		}
	}
	for _, payload := range []map[string]any{
		bashCall("npm test"), toolCall("read", map[string]any{"path": "a.go"}), toolCall("read", map[string]any{"path": "locked.txt"}), toolCall("ls", map[string]any{}),
		toolCall("grep", map[string]any{"pattern": "plain.txt"}), toolCall("grep", map[string]any{"pattern": "x", "glob": "!**/plain.txt"}), toolCall("grep", map[string]any{"pattern": "x", "glob": "!plain.txt"}), toolCall("find", map[string]any{"pattern": "*.go"}), toolCall("fetch_content", map[string]any{"url": "https://ok.org"}),
		toolCall("get_search_content", map[string]any{"responseId": "1"}), toolCall("mcp__other__set_x", map[string]any{}), toolCall("subagent", map[string]any{}),
		toolCall("read", map[string]any{"path": path}),
	} {
		if r := relay("tool-call", payload); r != (piReply{}) {
			t.Errorf("%v: %+v", payload, r)
		}
	}
	if got, err := os.ReadFile(hooklog.DenialsPath(agentDir)); err != nil || !strings.Contains(string(got), "permission-rule") {
		t.Errorf("denials in the agent directory: %q, %v", got, err)
	}
}

func TestABareRuleNameCoversOnePiTool(t *testing.T) {
	_, agentDir, relay := piSession(t)
	tools := map[string]string{"read": "Read", "grep": "Grep", "find": "Glob", "ls": "LS", "edit": "Edit", "write": "Write", "bash": "Bash", "bash_background": "Bash", "bash_output": "bash_output", "kill_shell": "kill_shell",
		"web_search": "WebSearch", "source_check": "WebSearch", "fetch_content": "WebFetch", "codemode": "codemode"}
	for _, rule := range tools {
		putPermissions(t, agentDir, `{"permissions":{"deny":["`+rule+`"]}}`)
		for tool, name := range tools {
			input := map[string]any{"path": "a.go", "pattern": "x", "command": "ls", "url": "https://ok.org", "query": "x"}
			if r := relay("tool-call", toolCall(tool, input)); r.Block != (name == rule) {
				t.Errorf("rule %s, tool %s: %+v", rule, tool, r)
			}
		}
	}
}

func TestPiKeepsTheBaseRulesWithoutAReadablePermissionsFile(t *testing.T) {
	_, agentDir, relay := piSession(t)
	path := filepath.Join(agentDir, "bushi", "permissions.json")
	for name, content := range map[string]string{"missing": "", "broken": "{", "another shape": `{"deny":["Bash(ls)"]}`, "a rule that is not text": `{"permissions":{"deny":[1]}}`} {
		putPermissions(t, agentDir, content)
		if content == "" {
			os.Remove(path)
		}
		if r := relay("tool-call", toolCall("read", map[string]any{"path": "id.pem"})); !r.Block || !strings.Contains(r.Reason, "Read(**/*.pem)") || !strings.Contains(r.Notice, path) {
			t.Errorf("%s: %+v", name, r)
		}
		if r := relay("tool-call", toolCall("read", map[string]any{"path": "a.go"})); r.Block || !strings.Contains(r.Notice, "base rules") {
			t.Errorf("%s, a call no rule refuses: %+v", name, r)
		}
	}
	putPermissions(t, agentDir, `{"permissions":{"deny":[]}}`)
	if r := relay("tool-call", toolCall("read", map[string]any{"path": "id.pem"})); r != (piReply{}) {
		t.Errorf("an empty list: %+v", r)
	}
}

func TestTheAgentCannotChangeItsPermissionsOrBushisPackage(t *testing.T) {
	repo, agentDir, relay := piSession(t)
	path := putPermissions(t, agentDir, `{"permissions":{"deny":[]}}`)
	if err := os.MkdirAll(filepath.Join(agentDir, "bushi", "package"), 0o755); err != nil {
		t.Fatal(err)
	}
	for link, target := range map[string]string{"rules": path, "pkg": filepath.Join(agentDir, "bushi", "package"), "agent": agentDir} {
		if err := os.Symlink(target, filepath.Join(repo, link)); err != nil {
			t.Fatal(err)
		}
	}
	for _, target := range []string{path, "rules", "pkg/index.ts", "agent/bushi/permissions.json", filepath.Join(agentDir, "BUSHI", "Permissions.json")} {
		for _, payload := range []map[string]any{
			fileCall("edit", target), fileCall("write", target), bashCall("echo '{}' > " + target), bashCall("f=" + target + "; cp x \"$f\""),
			bashCall("sed -i s/a/b/ " + target), bashCall("rm " + target), bashCall("mv x " + target),
		} {
			if r := relay("tool-call", payload); !r.Block {
				t.Errorf("%v passed", payload["input"])
			}
		}
	}
	for _, target := range []string{filepath.Join(agentDir, "settings.json"), filepath.Join(agentDir, "bushi", "config.json")} {
		for _, payload := range []map[string]any{fileCall("edit", target), bashCall("echo '{}' > " + target)} {
			if r := relay("tool-call", payload); r.Block {
				t.Errorf("%v: %s", payload["input"], r.Reason)
			}
		}
	}
}
