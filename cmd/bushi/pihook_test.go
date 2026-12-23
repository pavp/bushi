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
	"time"

	"github.com/pavp/bushi/internal/hooklog"
)

type piReply struct {
	Block                   bool
	Reason, Context, Notice string
	Reload                  bool
	Confirm, Later          string
	Ask, Rule, Mode         string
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
		{"a reserve over the window", 5000, map[string]any{"compaction": map[string]any{"reserveTokens": 300000}}, []string{"Context: 5K of 200K tokens (2%), zone normal", "Pi compacts this session at 0K tokens", none}},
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

func TestAutocompactSetsTheSizeAtWhichPiCompactsForOneModel(t *testing.T) {
	repo, agentDir, relay := piSession(t)
	settings, project := filepath.Join(agentDir, "settings.json"), filepath.Join(repo, ".pi", "settings.json")
	put := func(path, text string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	spaceless := func(s string) string { return strings.ReplaceAll(s, " ", "") }
	const user = "{\n  \"theme\": \"dark\",\n  \"compaction\": {\n    \"modelOverrides\": {\"p/other\": {\"reserveTokens\": 5}}\n  }\n}\n"
	with := func(own string) string {
		return strings.Replace(user, "5}}", "5}, \"p/m\": {"+own+"}}", 1)
	}
	override := func(own string) map[string]any {
		return map[string]any{"compaction": map[string]any{"modelOverrides": map[string]any{"p/m": json.RawMessage(own)}}}
	}
	const help = "\nSet another size with /bushi:autocompact 150k, or Pi's own with auto; turn automatic compaction on or off in Pi's /settings"
	const noEffect = "\nAutomatic compaction is off, so this has no effect until you turn it on in Pi's /settings"
	off := map[string]any{"compaction": map[string]any{"enabled": false}}
	const between = " is not a size Pi can use with p/m: give one from 21K to 183K, such as 150k, or auto"
	set := piReply{Notice: "Pi now compacts at 150K of 200K tokens with p/m", Reload: true, Later: "Saved: from the next /reload, Pi compacts at 150K of 200K tokens with p/m"}
	for _, tc := range []struct {
		name, size, before string
		extra              map[string]any
		want               piReply
		after              string
	}{
		{"shown", "", user, nil, piReply{Notice: "Pi compacts by itself at 183K of 200K tokens with p/m" + help}, user},
		{"shown while off", "", user, off, piReply{Notice: "Automatic compaction is off, so Pi never compacts p/m's sessions by itself" + help}, user},
		{"set", " 150K ", user, nil, set, with("\"reserveTokens\": 50000")},
		{"set in tokens", "150000", user, nil, set, with("\"reserveTokens\": 50000")},
		{"set in millions", "0.15m", user, nil, set, with("\"reserveTokens\": 50000")},
		{"set with other keys", "150k", with("\"keepRecentTokens\": 9"), override(`{"keepRecentTokens":9}`), set, with("\"keepRecentTokens\": 9, \"reserveTokens\": 50000")},
		{"set while off", "150k", user, off, piReply{Notice: set.Notice + noEffect, Reload: true, Later: set.Later + noEffect}, with("\"reserveTokens\": 50000")},
		{"set during a run", "150k", user, map[string]any{"idle": false}, piReply{Notice: set.Later}, with("\"reserveTokens\": 50000")},
		{"set with commands running", "150k", user, map[string]any{"runningJobs": 2}, piReply{Notice: set.Notice, Reload: true, Later: set.Later, Confirm: "Pi has to reload to use the new size, which stops the 2 background commands still running."}, with("\"reserveTokens\": 50000")},
		{"set again", "150k", with("\"reserveTokens\": 50000"), override(`{"reserveTokens":50000}`), piReply{Notice: "Pi already compacts at 150K of 200K tokens with p/m"}, with("\"reserveTokens\": 50000")},
		{"saved during a run, then applied", "150k", with("\"reserveTokens\": 50000"), nil, set, with("\"reserveTokens\": 50000")},
		{"back to Pi's", "auto", with("\"keepRecentTokens\": 9, \"reserveTokens\": 50000"), override(`{"reserveTokens":50000}`), piReply{Notice: "Pi now compacts at 183K of 200K tokens with p/m", Reload: true, Later: "Saved: from the next /reload, Pi compacts at 183K of 200K tokens with p/m"}, with("\"keepRecentTokens\": 9")},
		{"over the largest", "184k", user, nil, piReply{Notice: "184k" + between}, user},
		{"what Pi keeps", "20k", user, nil, piReply{Notice: "20k" + between}, user},
		{"no size", "off", user, nil, piReply{Notice: "off" + between}, user},
		{"no model", "150k", user, map[string]any{"model": nil}, piReply{Notice: "Choose a model first: Pi compacts at a size of its own for each"}, user},
		{"no window", "150k", user, map[string]any{"usage": nil}, piReply{Notice: "Pi does not know the context window of p/m, so no size can be set for it"}, user},
		{"a small window", "20k", user, map[string]any{"usage": map[string]any{"contextWindow": 32000}}, piReply{Notice: "The context window of p/m, 32K tokens, is too small to set a size"}, user},
		{"unreadable settings", "150k", "{", nil, piReply{Notice: "No size was saved: " + settings + " is not valid JSON"}, "{"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			put(settings, tc.before)
			payload := map[string]any{"size": tc.size, "idle": true, "model": "p/m", "usage": map[string]any{"contextWindow": 200000}}
			for k, v := range tc.extra {
				payload[k] = v
			}
			if got := relay("autocompact", payload); got != tc.want {
				t.Errorf("%+v\nwant\n%+v", got, tc.want)
			}
			if got, _ := os.ReadFile(settings); spaceless(string(got)) != spaceless(tc.after) {
				t.Errorf("settings.json:\n%s\nwant\n%s", got, tc.after)
			}
			if _, err := os.Stat(settings + ".lock"); !os.IsNotExist(err) {
				t.Errorf("the lock was left behind: %v", err)
			}
		})
	}
	ask := func(extra map[string]any) piReply {
		payload := map[string]any{"size": "150k", "idle": true, "model": "p/m", "usage": map[string]any{"contextWindow": 200000}}
		for k, v := range extra {
			payload[k] = v
		}
		return relay("autocompact", payload)
	}
	put(settings, user)
	put(project, `{"compaction":{"modelOverrides":{"p/m":{"reserveTokens":80000}}}}`)
	if got := ask(override(`{"reserveTokens":80000}`)); got != (piReply{Notice: "Saved, but " + project + " sets its own size for p/m, which wins in this project: Pi compacts at 120K of 200K tokens"}) {
		t.Errorf("a project with its own size: %+v", got)
	}
	if got := ask(nil); got != set {
		t.Errorf("a project Pi does not trust: %+v", got)
	}
	put(settings, user)
	if err := os.Mkdir(settings+".lock", 0o755); err != nil {
		t.Fatal(err)
	}
	if got := ask(nil); got != (piReply{Notice: "No size was saved: another process is writing " + settings}) {
		t.Errorf("while Pi holds the lock: %+v", got)
	}
	if got, _ := os.ReadFile(settings); string(got) != user {
		t.Errorf("written under another's lock: %s", got)
	}
	old := time.Now().Add(-time.Minute)
	if err := os.Chtimes(settings+".lock", old, old); err != nil {
		t.Fatal(err)
	}
	if got := ask(nil); got != set {
		t.Errorf("a lock whose process died: %+v", got)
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

func TestPermissionRulesFollowTheFilePi111Uses(t *testing.T) {
	repo, agentDir, relay := piSession(t)
	putPermissions(t, agentDir, `{"permissions":{"deny":["Edit(locked.txt)","Edit(@own.txt)","Read(a secret.txt)"]}}`)
	if err := os.WriteFile(filepath.Join(repo, "a secret.txt"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		version, tool, path string
		block               bool
	}{
		{"1.11.0", "write", "@own.txt", true}, {"1.11.0", "write", "@locked.txt", false}, {"1.11.0", "write", "locked.txt", true},
		{"1.11.0", "read", "a\u3000secret.txt", true}, {"1.11.0", "read", repo + "/missing/../a\u3000secret.txt", true},
		{"1.10.0", "write", "@own.txt", false}, {"1.10.0", "write", "@locked.txt", true},
	} {
		call := fileCall(tc.tool, tc.path)
		call["piVersion"] = tc.version
		if r := relay("tool-call", call); r.Block != tc.block {
			t.Errorf("%s of %q on Pi %s: %+v, want block %v", tc.tool, tc.path, tc.version, r, tc.block)
		}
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

func TestPiAskRulesAskTheUser(t *testing.T) {
	repo, agentDir, relay := piSession(t)
	path := putPermissions(t, agentDir, `{"permissions":{"allow":["Bash(npm *)"],"ask":["Bash(npm publish *)","Bash(export *)","Bash(git push *)","Read(vault/**)","Edit","WebFetch(domain:example.com)","mcp__srv","WebSearch"],"deny":["Bash(npm publish --force)"]}}`)
	if err := os.Symlink(filepath.Join(repo, "real.txt"), filepath.Join(repo, "link.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(agentDir, filepath.Join(repo, "away")); err != nil {
		t.Fatal(err)
	}
	screen := func(call map[string]any, rules ...string) map[string]any {
		call["screen"], call["sessionRules"] = true, rules
		return call
	}
	for _, tc := range []struct {
		call              func() map[string]any
		shows, asks, rule string
	}{
		{func() map[string]any { return bashCall("cd x && npm publish --tag next") }, "cd x && npm publish --tag next", "Bash(npm publish *)", "Bash(cd x && npm publish --tag next)"},
		{func() map[string]any { return toolCall("bash_background", map[string]any{"command": "npm publish"}) }, "npm publish", "Bash(npm publish *)", "bash_background(npm publish)"},
		{func() map[string]any { return bashCall("npm publish \x1b[2J\u202e\u3164\u2800\ufe0f\nls") }, "npm publish \\u001b[2J\\u202e\\u3164\\u2800\\ufe0f\nls", "Bash(npm publish *)", ""},
		{func() map[string]any { return bashCall("export PATH=x") }, "export PATH=x", "Bash(export *)", ""},
		{func() map[string]any { return toolCall("read", map[string]any{"path": "vault/a"}) }, "vault/a", "Read(vault/**)", "Read(/" + repo + "/vault/a)"},
		{func() map[string]any { return toolCall("grep", map[string]any{"pattern": "needle", "path": "vault"}) }, "needle", "Read(vault/**)", ""},
		{func() map[string]any { return fileCall("edit", "link.txt") }, "link.txt (leads to " + repo + "/real.txt)", "Edit", "Edit(/" + repo + "/real.txt)"},
		// Pi drops ".." before it follows links.
		{func() map[string]any { return fileCall("edit", "away/../a.txt") }, "away/../a.txt\n", "Edit", "Edit(/" + repo + "/a.txt)"},
		{func() map[string]any { return fileCall("write", "vault/b") }, "vault/b", "Read(vault/**)", "Write(/" + repo + "/vault/b)"},
		{func() map[string]any { return fileCall("edit", ".git/config") }, ".git/config", "Edit", ""},
		{func() map[string]any {
			return toolCall("fetch_content", map[string]any{"url": "https://example.com/a"})
		}, "https://example.com/a", "WebFetch(domain:example.com)", "WebFetch(domain:example.com)"},
		{func() map[string]any {
			return toolCall("fetch_content", map[string]any{"urls": []string{"https://ok.org", "https://example.com"}})
		}, "https://ok.org", "WebFetch(domain:example.com)", ""},
		{func() map[string]any { return toolCall("mcp__srv__go", map[string]any{"a": "b"}) }, `{"a":"b"}`, "mcp__srv", "mcp__srv__go"},
		{func() map[string]any { return toolCall("web_search", map[string]any{"query": "bushi"}) }, "bushi", "WebSearch", "web_search"},
	} {
		r := relay("tool-call", screen(tc.call(), "Bash(npm *)", "Edit", "Read"))
		if !r.Block || !strings.Contains(r.Ask, tc.shows) || !strings.Contains(r.Ask, "The rule "+tc.asks+" of "+path) || r.Rule != tc.rule || !strings.Contains(r.Reason, "the user refused it") {
			t.Errorf("%s: %+v", tc.shows, r)
		}
		if tc.rule == "" {
			continue
		}
		if r := relay("tool-call", screen(tc.call(), tc.rule)); r.Ask != "" || r.Block {
			t.Errorf("%s is asked again: %+v", tc.rule, r)
		}
	}
	for _, call := range []map[string]any{bashCall("npm test"), toolCall("read", map[string]any{"path": "a.go"})} {
		if r := relay("tool-call", screen(call)); r != (piReply{}) {
			t.Errorf("%v: %+v", call, r)
		}
	}
	// What a deny rule or a guard refuses is not asked, whatever the session allows.
	for _, command := range []string{"npm publish --force", "git push --force origin main"} {
		if r := relay("tool-call", screen(bashCall(command), "Bash("+command+")")); !r.Block || r.Ask != "" {
			t.Errorf("%s: %+v", command, r)
		}
		if r := relay("tool-call", screen(bashCall(command))); !r.Block || r.Ask != "" {
			t.Errorf("%s: %+v", command, r)
		}
	}
	putPermissions(t, agentDir, `{"permissions":{"ask":["Bash(npm publish *)"]}}`)
	if r := relay("tool-call", screen(bashCall("npm publish"))); r.Ask == "" || r.Notice == "" {
		t.Errorf("without a deny list: %+v", r)
	}
	if r := relay("tool-call", bashCall("npm publish")); !r.Block || r.Ask != "" || !strings.Contains(r.Reason, "no screen") || !strings.Contains(r.Reason, "Bash(npm publish *)") {
		t.Errorf("without a screen: %+v", r)
	}
}

func TestPiModesDecideWhatIsAsked(t *testing.T) {
	repo, agentDir, relay := piSession(t)
	outside, _ := filepath.EvalSymlinks(t.TempDir())
	home, _ := filepath.EvalSymlinks(os.Getenv("HOME"))
	logs := filepath.Join(outside, "bushi-jobs-x")
	if err := os.Mkdir(logs, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("TMPDIR", outside)
	screen := func(call map[string]any, rules ...string) map[string]any {
		call["screen"], call["sessionRules"] = true, rules
		return call
	}
	read := func(path string) map[string]any { return toolCall("read", map[string]any{"path": path}) }
	// free runs in every mode, edits also in acceptEdits, and rest is asked in both and refused in dontAsk.
	free := []map[string]any{read("a.go"), toolCall("grep", map[string]any{"pattern": "x"}), toolCall("find", map[string]any{"pattern": "**/*.go"}), toolCall("ls", map[string]any{}), bashCall("git status"),
		read(agentDir + "/skills/a/SKILL.md"), read("~/.agents/skills/a/SKILL.md"), read(agentDir + "/bushi/package/skills/a/SKILL.md"), read(logs + "/b1.log"), toolCall("bash_output", map[string]any{"id": "b1"}),
		toolCall("kill_shell", map[string]any{"id": "b1"}), toolCall("codemode", map[string]any{"code": "1"}), toolCall("get_search_content", map[string]any{"responseId": "1"}),
		bashCall("npm test"), toolCall("fetch_content", map[string]any{"url": "https://ok.org/a"}), toolCall("mcp__srv_x__get", map[string]any{}), read("/opt/docs/a")}
	edits := []map[string]any{fileCall("edit", "a.go"), fileCall("write", "new/b.go"), bashCall("mkdir x"), bashCall("echo x > y")}
	rest := []map[string]any{bashCall("make"), toolCall("bash_background", map[string]any{"command": "make"}), read("/etc/hosts"), read(agentDir + "/auth.json"), read(logs + "/../b1.log"), toolCall("ls", map[string]any{"path": ".."}),
		fileCall("write", "../x"), fileCall("write", ".git/config"), fileCall("edit", agentDir+"/skills/a/SKILL.md"), toolCall("fetch_content", map[string]any{"url": "https://other.org"}),
		toolCall("fetch_content", map[string]any{"urls": []string{"https://ok.org", "/etc/hosts"}}), toolCall("fetch_content", map[string]any{}), toolCall("web_search", map[string]any{"query": "x"}),
		toolCall("mcp__srv_x__set", map[string]any{}), toolCall("unknown", map[string]any{}), toolCall("powershell", map[string]any{"command": "ls"}), bashCall("npm publish")}
	for _, mode := range []string{"", "bypassPermissions", "acceptEdits", "default", "dontAsk", "plan"} {
		putPermissions(t, agentDir, `{"permissions":{"defaultMode":"`+mode+`","allow":["Bash(npm *)","WebFetch(domain:ok.org)","mcp__srv-x__get","Read(//opt/docs/**)"],"ask":["Bash(npm publish *)"],"deny":["Bash(curl *)"]}}`)
		for i, calls := range [][]map[string]any{free, edits, rest} {
			for _, call := range calls {
				runs := i == 0 || mode == "" || mode == "bypassPermissions" || i == 1 && mode == "acceptEdits"
				if call["input"].(map[string]any)["command"] == "npm publish" {
					runs = false
				}
				r := relay("tool-call", screen(call))
				if r.Block == runs || (r.Ask != "") != (!runs && mode != "dontAsk") {
					t.Errorf("mode %q, %v: %+v", mode, call, r)
				}
				if mode == "dontAsk" && !runs && !strings.Contains(r.Reason, "dontAsk") {
					t.Errorf("%v is refused without its reason: %+v", call, r)
				}
			}
		}
		if r := relay("tool-call", screen(bashCall("curl x"), "Bash(curl *)")); !r.Block || r.Ask != "" {
			t.Errorf("mode %q asks what a deny rule refuses: %+v", mode, r)
		}
	}
	putPermissions(t, agentDir, `{"permissions":{"defaultMode":"default","ask":["Bash(git fetch *)","Edit(secret.txt)"],"deny":[]}}`)
	for _, tc := range []struct {
		call, other map[string]any
		rule        string
	}{
		{bashCall("make build -j8"), bashCall("make build"), "Bash(make build *)"},
		{bashCall("npm run build"), bashCall("npm run build -- x"), "Bash(npm run build *)"},
		{bashCall("cd . && npm ci && go vet ./..."), bashCall("go vet x"), "Bash(npm ci *)\nBash(go vet *)"},
		{bashCall("rm -rf build"), nil, "Bash(rm -rf build)"},
		{bashCall("sudo rm x"), nil, "Bash(sudo rm x)"},
		// The rule would not show what the program reads and runs.
		{bashCall("python3 - <<'EOF'\nprint(1)\nEOF"), nil, ""},
		{bashCall("echo ls | bash"), nil, ""},
		{bashCall("cat a.go | npm test"), nil, ""},
		{bashCall("npm test <<'EOF'\nx\nEOF"), nil, ""},
		{bashCall("npm test < a.go"), nil, ""},
		{bashCall("npm test | npm test"), nil, ""},
		{bashCall("npm test 2>&1 | tail -5 || true"), nil, ""},
		{bashCall("npm test 2>&1 | tail -5"), bashCall("npm test x"), "Bash(npm test *)"},
		{toolCall("ls", map[string]any{"path": filepath.Dir(home)}), nil, ""},
		{bashCall("rm *.o"), nil, ""},
		{bashCall("export A=b"), nil, ""},
		{fileCall("write", "a.go"), fileCall("edit", "b/c.go"), "Edit(/" + repo + "/**)"},
		{fileCall("write", outside+"/d/a"), fileCall("edit", outside+"/d/b"), "Edit(/" + outside + "/d/**)"},
		{fileCall("write", ".git/config"), nil, ""},
		{read(outside + "/d/a"), toolCall("grep", map[string]any{"pattern": "x", "path": outside + "/d"}), "Read(/" + outside + "/d/**)"},
		{toolCall("ls", map[string]any{"path": outside}), read(outside + "/z"), "Read(/" + outside + "/**)"},
		{read("~/.zshrc"), nil, ""},
		{toolCall("fetch_content", map[string]any{"urls": []string{"https://a.org/1", "https://b.org"}}), toolCall("fetch_content", map[string]any{"url": "https://b.org/x"}), "WebFetch(domain:a.org)\nWebFetch(domain:b.org)"},
		{toolCall("web_search", map[string]any{"query": "x"}), toolCall("source_check", map[string]any{"claim": "y"}), "WebSearch"},
		{toolCall("mcp__srv__go", map[string]any{}), nil, "mcp__srv__go"},
	} {
		r := relay("tool-call", screen(tc.call))
		if r.Ask == "" || r.Rule != tc.rule || !strings.Contains(r.Ask, "default mode") {
			t.Errorf("%v: rule %q, want %q: %+v", tc.call, r.Rule, tc.rule, r)
		}
		for _, call := range []map[string]any{tc.call, tc.other} {
			if tc.rule == "" || call == nil {
				continue
			}
			if r := relay("tool-call", screen(call, strings.Split(tc.rule, "\n")...)); r.Block {
				t.Errorf("%v is asked after %q: %+v", call, tc.rule, r)
			}
		}
	}
	putPermissions(t, agentDir, `{"permissions":{"defaultMode":"default","allow":["WebFetch"],"ask":["Bash(git fetch *)","Edit(secret.txt)"],"deny":[]}}`)
	if r := relay("tool-call", screen(toolCall("fetch_content", map[string]any{"url": "/etc/hosts"}))); r.Ask == "" {
		t.Errorf("a rule for the web reads a file: %+v", r)
	}
	// A wide answer leaves what an ask rule matches asked, and an exact answer to an ask rule covers the mode too.
	for _, call := range []map[string]any{bashCall("git fetch origin x"), fileCall("write", "secret.txt")} {
		r := relay("tool-call", screen(call, "Bash(git *)", "Bash(git fetch *)", "Edit(/"+repo+"/**)"))
		if r.Ask == "" || strings.Contains(r.Rule, "*") {
			t.Errorf("%v: %+v", call, r)
		}
		if r := relay("tool-call", screen(call, r.Rule)); r.Block {
			t.Errorf("%v is asked twice: %+v", call, r)
		}
	}
}

// The extension's tests go through the same file, since it decides alone when bushi does not answer.
func TestPiStartsInTheModeOfThePermissionsFile(t *testing.T) {
	_, agentDir, relay := piSession(t)
	path := filepath.Join(agentDir, "bushi", "permissions.json")
	data, err := os.ReadFile("../../internal/agents/pi/package/permissions.test.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name, Mode string
		Content    *string
	}
	if err := json.Unmarshal(data, &cases); err != nil {
		t.Fatal(err)
	}
	call := func(command, mode string, screen bool) piReply {
		c := bashCall(command)
		c["permissionMode"], c["screen"] = mode, screen
		return relay("tool-call", c)
	}
	for _, tc := range cases {
		os.Remove(path)
		if tc.Content != nil {
			putPermissions(t, agentDir, *tc.Content)
		}
		broken := tc.Mode == ""
		if r := relay("session-start", map[string]any{"reason": "startup"}); r.Mode != tc.Mode || strings.Contains(r.Notice, path) != broken {
			t.Errorf("%s: a session starts with %+v, want mode %q", tc.Name, r, tc.Mode)
		}
		if r := call("make", "", true); (r.Ask != "") != (broken || tc.Mode == "default") || r.Block != (tc.Mode != "bypassPermissions") {
			t.Errorf("%s: a call that is not free: %+v", tc.Name, r)
		}
		if r := call("git status", "", false); r.Block {
			t.Errorf("%s: a call every mode runs: %+v", tc.Name, r)
		}
		// The mode a session already has holds whatever happens to the file.
		if r := call("make", "bypassPermissions", false); r.Block {
			t.Errorf("%s: a session in bypassPermissions: %+v", tc.Name, r)
		}
		if r := call("make", "dontAsk", true); !r.Block || r.Ask != "" {
			t.Errorf("%s: a session in dontAsk: %+v", tc.Name, r)
		}
		if !broken {
			continue
		}
		if r := call("make", "", false); !r.Block || r.Ask != "" || !strings.Contains(r.Notice, "default mode") {
			t.Errorf("%s, without a screen: %+v", tc.Name, r)
		}
		if r := call("cat id.pem", "bypassPermissions", true); !r.Block || r.Ask != "" {
			t.Errorf("%s: the base rules do not hold: %+v", tc.Name, r)
		}
	}
	os.Remove(path)
	if err := os.Mkdir(path, 0o755); err != nil {
		t.Fatal(err)
	}
	if r := call("make", "", true); r.Ask == "" {
		t.Errorf("a file that cannot be opened: %+v", r)
	}
	if r := call("make", "plan", true); r.Ask == "" {
		t.Errorf("a mode Pi does not have: %+v", r)
	}
}

func TestPiPermissionsCommandShowsWhatEachRuleDoes(t *testing.T) {
	_, agentDir, relay := piSession(t)
	path := putPermissions(t, agentDir, `{"permissions":{"allow":["Bash(npm test *)","Bash(export *)"],"ask":["Write(x)"],"deny":["Read(.env)","bash"]}}`)
	before, _ := os.ReadFile(path)
	report := func(mode string) string {
		return relay("permissions", map[string]any{"permissionMode": mode, "sessionRules": []string{"Bash(git tag *)"}}).Notice
	}
	for mode, says := range map[string][]string{
		"":                  {"in bypassPermissions mode", "no effect in bypassPermissions mode:\n  Bash(npm test *)"},
		"bypassPermissions": {"no effect in bypassPermissions mode:\n  Bash(npm test *)", "Asked about each time:\n  Write(x)"},
		"acceptEdits":       {"in acceptEdits mode", "Run without asking:\n  Bash(npm test *)", "Asked about each time:\n  Write(x)"},
		"dontAsk":           {"Refused in dontAsk mode:\n  Write(x)", "Run without asking:\n  Bash(npm test *)"},
	} {
		got := report(mode)
		for _, want := range append(says, path, "Refused:\n  Read(.env)\n", "Run without asking until this session ends:\n  Bash(git tag *)", "Bash(export *) (has no effect: ", "Write(x) (has no effect: ", "bash (has no effect: ", "/bushi:permissions remove") {
			if !strings.Contains(got, want) {
				t.Errorf("mode %q lacks %q:\n%s", mode, want, got)
			}
		}
	}
	// A rule that would match nothing is not worth adding, and the user must know.
	for _, tc := range []struct{ list, rule, problem string }{
		{"deny", "Bash(npm publish *)", ""}, {"deny", "Bash", ""}, {"ask", "Read(~/x/**)", ""}, {"deny", "Edit(/a)", ""}, {"allow", "WebFetch(domain:a.org)", ""}, {"deny", "mcp__srv", ""},
		{"deny", "Bash(bushi uninstall *)", ""}, {"deny", "mcp__srv__*", ""}, {"deny", "codemode", ""}, {"deny", "bash_background", ""}, {"deny", "Write", ""}, {"deny", "Write(*)", ""}, {"deny", "Bash(export *)", ""}, {"remove", "Bash(npm", ""},
		{"deny", "Bash(npm", "Tool(what)"}, {"deny", "npm publish *", "Tool(what)"}, {"deny", "bash(rm *)", "Bash"}, {"deny", "read", "Read"}, {"ask", "Write(a)", "Edit(...)"}, {"ask", "Grep(a)", "Read(...)"}, {"deny", "WebFetch(https://a.org)", "domain:"},
		{"deny", "mcp__srv(x)", "parentheses"}, {"deny", "codemode(x)", "parentheses"}, {"allow", "Bash(export *)", "always asked"},
	} {
		r := relay("permissions", map[string]any{"list": tc.list, "rule": tc.rule})
		if (r.Notice == "") != (tc.problem == "") || !strings.Contains(r.Notice, tc.problem) {
			t.Errorf("%s %s: %q, want %q", tc.list, tc.rule, r.Notice, tc.problem)
		}
	}
	if after, _ := os.ReadFile(path); !bytes.Equal(before, after) {
		t.Errorf("bushi changed the rules: %s", after)
	}
	putPermissions(t, agentDir, `{"permissions":{"deny":[]}}`)
	if got := relay("permissions", map[string]any{}).Notice; !strings.Contains(got, "No rules") {
		t.Errorf("no rules: %s", got)
	}
	// Adding a first deny rule to a file without a list would end the base rules.
	for _, content := range []string{"{", `{"permissions":{"ask":["Edit"]}}`} {
		putPermissions(t, agentDir, content)
		for _, payload := range []map[string]any{{}, {"list": "deny", "rule": "Bash(x)"}, {"list": "remove", "rule": "Edit"}} {
			if got := relay("permissions", payload).Notice; !strings.Contains(got, "cannot be used") {
				t.Errorf("%s, %v: %q", content, payload, got)
			}
		}
	}
}
