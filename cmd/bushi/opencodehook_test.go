package main

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pavp/bushi/internal/config"
	"github.com/pavp/bushi/internal/hooklog"
	"github.com/pavp/bushi/internal/risk"
)

// hookOut runs bushi hook with args and payload, and returns what it prints.
func hookOut(t *testing.T, payload string, args ...string) string {
	t.Helper()
	saved := stdin
	stdin = strings.NewReader(payload)
	defer func() { stdin = saved }()
	var stdout, stderr bytes.Buffer
	if code := run(append([]string{"hook"}, args...), &stdout, &stderr); code != 0 || stderr.Len() != 0 {
		t.Fatalf("hook %v: exit %d, stderr %q", args, code, stderr.String())
	}
	return stdout.String()
}

func jsonOf(t *testing.T, v any) string {
	t.Helper()
	raw, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

type openCodeAnswer struct {
	Deny                    bool
	Reason, Notice, Context string
}

// onOpenCode asks OpenCode's hook about command, from a child session when child is set.
func onOpenCode(t *testing.T, dir, repo, command string, child bool) openCodeAnswer {
	t.Helper()
	in := map[string]any{"sessionID": "s1", "agent": "build", "callID": "c1", "cwd": repo, "configDir": dir, "tool": "shell", "input": map[string]any{"command": command}}
	if child {
		in["sessionID"], in["parentID"], in["agent"] = "s2", "s1", "bushi-writer"
	}
	var got openCodeAnswer
	if out := hookOut(t, jsonOf(t, in), "--runtime", "opencode", "pre-tool-use-bash"); json.Unmarshal([]byte(out), &got) != nil {
		t.Fatalf("the hook gave no answer: %q", out)
	}
	return got
}

// onClaudeCode returns the reason Claude Code's hook refuses command with, empty when it runs.
func onClaudeCode(t *testing.T, repo, command string, child bool) string {
	t.Helper()
	in := map[string]any{"session_id": "s1", "tool_use_id": "t1", "cwd": repo, "tool_input": map[string]any{"command": command}}
	if child {
		in["agent_id"], in["agent_type"] = "s2", "bushi-writer"
	}
	var got struct {
		HookSpecificOutput struct{ PermissionDecisionReason string }
	}
	if out := hookOut(t, jsonOf(t, in), "pre-tool-use-bash"); out != "" {
		if err := json.Unmarshal([]byte(out), &got); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	return got.HookSpecificOutput.PermissionDecisionReason
}

// hookRepo returns a repository on feat/x and a state directory for each runtime, holding config when it is given.
func hookRepo(t *testing.T, controls map[string]string) (repo, dir string) {
	t.Helper()
	repo, dir = t.TempDir(), t.TempDir()
	claudeDir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", claudeDir)
	t.Setenv("OPENCODE_CONFIG_DIR", dir)
	if controls != nil {
		for _, d := range []string{dir, claudeDir} {
			writeFile(t, config.Path(d), jsonOf(t, config.Config{Schema: config.SchemaVersion, Controls: controls}))
		}
	}
	gitIn(t, repo, "init", "-q", "-b", "main")
	gitIn(t, repo, "config", "user.email", "t@example.invalid")
	writeFile(t, filepath.Join(repo, "a.txt"), "a\n")
	gitIn(t, repo, "add", ".")
	gitIn(t, repo, "commit", "-q", "-m", "chore: start")
	gitIn(t, repo, "switch", "-q", "-c", "feat/x")
	return repo, dir
}

func writeFile(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestOpenCodeKeepsTheControlsBesideAnEffortOfItsOwn(t *testing.T) {
	repo, dir := hookRepo(t, nil)
	cfg := jsonOf(t, config.Config{Schema: config.SchemaVersion, Controls: map[string]string{"git-discard-uncommitted": "off", "commit-subject": "block"},
		Agents: map[string]config.AgentOverride{"bushi-verifier": {Model: "prov/x", Effort: "turbo"}}})
	for _, d := range []string{dir, os.Getenv("CLAUDE_CONFIG_DIR")} {
		writeFile(t, config.Path(d), cfg)
	}
	writeFile(t, filepath.Join(repo, "a.txt"), "changed\n")
	gitIn(t, repo, "add", ".")
	if got := onOpenCode(t, dir, repo, "git reset --hard", false); got.Deny {
		t.Errorf("a control turned off still refuses: %+v", got)
	}
	if got := onOpenCode(t, dir, repo, `git commit -m "bad subject"`, false); !got.Deny {
		t.Errorf("a control set to block does not refuse: %+v", got)
	}
	// Claude Code cannot take that effort, so there the config is unreadable and the defaults apply.
	if got := onClaudeCode(t, repo, "git reset --hard", false); got == "" {
		t.Error("Claude Code read a config with an effort it does not know")
	}
}

func TestOpenCodeRefusesWithClaudeCodesReason(t *testing.T) {
	for _, c := range []struct{ name, command, want string }{
		{"secrets", `git commit -m "feat: conf"`, "may hold secrets"},
		{"discarded work", "git reset --hard", "a.txt"},
		{"force push", "git push --force origin main", "force-pushes the default branch"},
		{"deleted default branch", "git push origin --delete main", "deletes the default branch"},
		{"mirror push", "git push --mirror", "any remote branch"},
		{"state", "rm .git/bushi/plan-gate.json", "Bushi's state"},
		{"clean", "git clean -xfd", ".bushi"},
	} {
		t.Run(c.name, func(t *testing.T) {
			repo, dir := hookRepo(t, nil)
			writeFile(t, filepath.Join(repo, ".bushi", "tasks", "x.md"), "x\n")
			writeFile(t, filepath.Join(repo, ".git", "info", "exclude"), ".bushi/\n")
			writeFile(t, filepath.Join(repo, "conf.go"), "package conf\n\nconst id = \"AKIA"+"ABCDEFGHIJKLMNOP\"\n")
			writeFile(t, filepath.Join(repo, "a.txt"), "changed\n")
			gitIn(t, repo, "add", "conf.go")
			for _, child := range []bool{false, true} {
				want := onClaudeCode(t, repo, c.command, child)
				if !strings.Contains(want, c.want) {
					t.Fatalf("Claude Code's reason lacks %q: %q", c.want, want)
				}
				if got := onOpenCode(t, dir, repo, c.command, child); !got.Deny || got.Reason != want {
					t.Errorf("child %v: got %+v, want the reason %q", child, got, want)
				}
			}
		})
	}
}

func TestOpenCodeGuardsItsOwnStateDirectory(t *testing.T) {
	repo, dir := hookRepo(t, nil)
	if got := onOpenCode(t, dir, repo, "rm "+filepath.Join(dir, "bushi", "manifest.json"), false); !strings.Contains(got.Reason, "Bushi's state") {
		t.Errorf("got %+v, want a refusal", got)
	}
}

func TestOpenCodeGuardsAWorkdirUnderHome(t *testing.T) {
	repo, dir := hookRepo(t, nil)
	t.Setenv("HOME", filepath.Dir(repo))
	writeFile(t, filepath.Join(repo, "a.txt"), "changed\n")
	in := map[string]any{"sessionID": "s1", "callID": "c1", "cwd": t.TempDir(), "configDir": dir, "tool": "shell", "input": map[string]any{"command": "git reset --hard", "workdir": "~/" + filepath.Base(repo)}}
	if out := hookOut(t, jsonOf(t, in), "--runtime", "opencode", "pre-tool-use-bash"); !strings.Contains(out, `"deny":true`) || !strings.Contains(out, "a.txt") {
		t.Errorf("got %s, want a refusal that names a.txt", out)
	}
}

const twoSlices = `---
task: x
branch: feat/x
base: main
base-commit: BASE
test: go test ./...
created: 2026-12-02
budget: 400
budget-source: default
forecast: 500-700
delivery: stacked
slices:
  - 1 one T1
  - 2 two T2
---

Goal.

## Specs

- S1 [test]: "x"

## Tasks

- [ ] T1 S1 one: a. Route: inline.
- [ ] T2 S1 two: b. Route: inline.

## Log

- L1 2026-12-02 user: "x"
`

func TestOpenCodeAppliesOnlyTheRulesItsHooksSettle(t *testing.T) {
	plan := func(t *testing.T, repo, src string) {
		doc := filepath.Join(repo, ".bushi", "tasks", "x.md")
		writeFile(t, doc, strings.Replace(src, "BASE", gitIn(t, repo, "rev-parse", "--short", "main"), 1))
		hookOut(t, jsonOf(t, map[string]any{"cwd": repo, "session_id": "s1", "tool_input": map[string]any{"file_path": doc}}), "post-tool-use")
	}
	highRisk := func(t *testing.T, repo string) {
		writeFile(t, filepath.Join(repo, "internal", "auth", "a.go"), "package auth\n")
		gitIn(t, repo, "add", "internal")
	}
	for _, c := range []struct {
		rule, command, want string
		setup               func(t *testing.T, repo string)
		served              bool
	}{
		{"plan-gate", `git commit -m "feat: x"`, "waits for the user's approval", func(t *testing.T, repo string) { plan(t, repo, twoSlices) }, false},
		{"plan-changed", `git commit -m "feat: x"`, "the plan the user approved", func(t *testing.T, repo string) {
			plan(t, repo, twoSlices)
			hookOut(t, jsonOf(t, map[string]any{"cwd": repo, "session_id": "s1", "prompt": "yes, go on"}), "user-prompt-submit")
			plan(t, repo, strings.NewReplacer("  - 2 two T2\n", "  - 2 two T2\n  - 3 three T3\n", "\n## Log", "- [ ] T3 S1 three: c. Route: inline.\n\n## Log").Replace(twoSlices))
		}, false},
		{"publish-unverified", "gh pr create --fill", "high-risk", func(t *testing.T, repo string) {
			highRisk(t, repo)
			gitIn(t, repo, "commit", "-q", "-m", "feat: x")
		}, false},
		{"merge-unverified", "git push origin feat/x:main", "high-risk", func(t *testing.T, repo string) {
			highRisk(t, repo)
			gitIn(t, repo, "commit", "-q", "-m", "feat: x")
		}, false},
		{"commit-risk-trailer", `git commit -m "feat: x"`, "Risk: ", highRisk, true},
		{"commit-default-branch-risk", `git commit -m "feat: x"`, "on the default branch main", func(t *testing.T, repo string) {
			gitIn(t, repo, "switch", "-q", "main")
			highRisk(t, repo)
		}, true},
	} {
		t.Run(c.rule, func(t *testing.T) {
			repo, dir := hookRepo(t, map[string]string{c.rule: "block"})
			c.setup(t, repo)
			for _, child := range []bool{true, false} {
				got := onOpenCode(t, dir, repo, c.command, child)
				if c.served && !strings.Contains(got.Reason, c.want) {
					t.Errorf("child %v: OpenCode's reason lacks %q: %+v", child, c.want, got)
				}
				if !c.served && got != (openCodeAnswer{}) {
					t.Errorf("child %v: OpenCode answers %+v, want silence", child, got)
				}
			}
			if got := onClaudeCode(t, repo, c.command, false); !strings.Contains(got, c.want) {
				t.Errorf("Claude Code's reason lacks %q: %q", c.want, got)
			}
		})
	}
}

func TestBothRuntimesLeaveAPendingDeclaration(t *testing.T) {
	repo, dir := hookRepo(t, nil)
	writeFile(t, filepath.Join(repo, "a.txt"), "changed\n")
	gitIn(t, repo, "add", "a.txt")
	pending := risk.PendingPath(filepath.Join(repo, ".git"))
	const commit = `echo "Risk: none" && git commit -m "feat: x"`
	if got := onOpenCode(t, dir, repo, commit, false); got.Deny {
		t.Fatalf("OpenCode refused: %+v", got)
	}
	if _, err := os.Stat(pending); err != nil {
		t.Errorf("OpenCode left no pending declaration: %v", err)
	}
	if err := os.Remove(pending); err != nil {
		t.Fatal(err)
	}
	if got := onClaudeCode(t, repo, commit, false); got != "" {
		t.Fatalf("Claude Code refused: %q", got)
	}
	if _, err := os.Stat(pending); err != nil {
		t.Errorf("Claude Code left no pending declaration: %v", err)
	}
}

func TestAnOpenCodeHookErrorIsLoggedAndRefusesNothing(t *testing.T) {
	_, fromEnv := hookRepo(t, nil)
	named := t.TempDir()
	for _, c := range []struct{ dir, payload string }{
		{fromEnv, "{"},
		{named, jsonOf(t, map[string]any{"configDir": named, "input": map[string]any{"command": 1}})},
	} {
		if out := hookOut(t, c.payload, "--runtime", "opencode", "pre-tool-use-bash"); out != "" {
			t.Errorf("output %q, want none", out)
		}
		if lines, err := hooklog.Since(c.dir, time.Time{}); err != nil || len(lines) != 1 || !strings.Contains(lines[0], "pre-tool-use-bash") {
			t.Errorf("hook log of %s = %q, %v; want the error alone", c.dir, lines, err)
		}
	}
	if lines, _ := hooklog.Since(os.Getenv("CLAUDE_CONFIG_DIR"), time.Time{}); len(lines) != 0 {
		t.Errorf("Claude Code's hook log = %q, want nothing", lines)
	}
}

func TestAnUnknownRuntimeOrEventExitsQuietly(t *testing.T) {
	saved := hooks["stop"]
	t.Cleanup(func() { hooks["stop"] = saved })
	hooks["stop"] = func(_ io.Reader, w io.Writer) error { _, err := io.WriteString(w, "ran"); return err }
	for _, args := range [][]string{{"--runtime"}, {"--runtime", "opencode"}, {"--runtime", "opencode", "stop"}, {"--runtime", "other", "stop"}} {
		if out := hookOut(t, "{}", args...); out != "" {
			t.Errorf("hook %v prints %q", args, out)
		}
	}
	if out := hookOut(t, "{}", "stop"); out != "ran" {
		t.Errorf("hook stop prints %q", out)
	}
}
