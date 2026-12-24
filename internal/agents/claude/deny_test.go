package claude

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pavp/bushi/internal/hooklog"
)

// hookText feeds input to hook and returns what it printed.
func hookText(t *testing.T, hook func(io.Reader, io.Writer) error, input map[string]any) string {
	t.Helper()
	raw, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := hook(bytes.NewReader(raw), &out); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

// denyCase is one deny site: setup builds its fixture and returns the input that is refused (deny) or
// allowed (allow), with the config directory the ledger lives in.
type denyCase struct {
	event string
	hook  func(io.Reader, io.Writer) error
	setup func(t *testing.T) (config string, deny, allow map[string]any)
	rules []rule
	agent string
}

var denyCases = []denyCase{
	{
		event: "pre-tool-use-bash", hook: PreToolUseBash, agent: "bushi-writer",
		rules: []rule{ruleCommitSubject, ruleCommitRiskTrailer},
		setup: func(t *testing.T) (string, map[string]any, map[string]any) {
			config := withBushiConfig(t)
			repo := repoOnBranch(t, "feat/demo")
			stage(t, repo, "a.txt", "a\n")
			in := func(cmd string) map[string]any {
				return map[string]any{"cwd": repo, "session_id": "s1", "agent_type": "bushi-writer", "tool_name": "Bash", "tool_input": map[string]any{"command": cmd}}
			}
			return config, in(`git commit -m "Update stuff"`), in(`echo "Risk: none" && git commit -m "feat: add a"`)
		},
	},
	{
		event: "pre-tool-use-bash", hook: PreToolUseBash,
		rules: []rule{ruleCommitTestsUnstaged},
		setup: func(t *testing.T) (string, map[string]any, map[string]any) {
			config := withBushiConfig(t)
			repo := repoOnBranch(t, "feat/demo")
			stage(t, repo, "a.go", "package a\n")
			stage(t, repo, "a_test.go", "package a\n")
			gitIn(t, repo, "commit", "-q", "-m", "feat: a")
			stage(t, repo, "a.go", "package a\n\nvar x = 1\n")
			writeFile(t, repo, "a_test.go", "package a\n\nvar y = 1\n")
			in := func(cmd string) map[string]any {
				return map[string]any{"cwd": repo, "session_id": "s1", "tool_name": "Bash", "tool_input": map[string]any{"command": cmd}}
			}
			return config, in(`echo "Risk: none" && git commit -m "feat: a"`), in(`echo "Risk: none" && git commit -a -m "feat: a"`)
		},
	},
	{
		event: "pre-tool-use-bash", hook: PreToolUseBash,
		rules: []rule{ruleCommitTestWeakened},
		setup: func(t *testing.T) (string, map[string]any, map[string]any) {
			config := withBushiConfig(t)
			repo := repoOnBranch(t, "feat/demo")
			stage(t, repo, "a_test.go", "func skipSlow(t *testing.T) { "+skipCall+" }\n")
			in := func(cmd string) map[string]any {
				return map[string]any{"cwd": repo, "session_id": "s1", "tool_name": "Bash", "tool_input": map[string]any{"command": cmd}}
			}
			return config, in(`echo "Risk: none" && git commit -m "test: a"`), in(`echo "Risk: item 6 (needs a network)" && git commit -m "test: a"`)
		},
	},
	{
		event: "pre-tool-use-edit", hook: PreToolUseEdit,
		rules: []rule{rulePlanGate},
		setup: func(t *testing.T) (string, map[string]any, map[string]any) {
			repo, doc := gateRepo(t, "")
			config := os.Getenv("CLAUDE_CONFIG_DIR")
			// The fixture's document fails validation, so writing it already logged a post-tool-use block.
			if err := os.Remove(hooklog.DenialsPath(config)); err != nil {
				t.Fatal(err)
			}
			in := func(path string) map[string]any {
				return map[string]any{"cwd": repo, "session_id": "s1", "tool_name": "Edit", "tool_input": map[string]any{"file_path": path}}
			}
			return config, in(filepath.Join(repo, "a.go")), in(doc)
		},
	},
	{
		event: "pre-tool-use-edit", hook: PreToolUseEdit,
		rules: []rule{ruleBushiState},
		setup: func(t *testing.T) (string, map[string]any, map[string]any) {
			repo, _, config, common, _ := stateRepo(t)
			in := func(path string) map[string]any {
				return map[string]any{"cwd": repo, "session_id": "s1", "tool_name": "Edit", "tool_input": map[string]any{"file_path": path}}
			}
			return config, in(filepath.Join(common, "bushi", "plan-gate.json")), in(filepath.Join(common, "bushi", "evidence", "T1.md"))
		},
	},
	{
		event: "pre-tool-use-bash", hook: PreToolUseBash,
		rules: []rule{ruleBushiState},
		setup: func(t *testing.T) (string, map[string]any, map[string]any) {
			repo, _, config, _, _ := stateRepo(t)
			in := func(cmd string) map[string]any {
				return map[string]any{"cwd": repo, "session_id": "s1", "tool_name": "Bash", "tool_input": map[string]any{"command": cmd}}
			}
			return config, in("echo {} > .git/bushi/verifier.json && rm -f .git/bushi/plan-gate.json"), in("cat .git/bushi/verifier.json")
		},
	},
	{
		event: "pre-tool-use-agent", hook: PreToolUseAgent,
		rules: []rule{ruleLaunchPrompt, ruleLaunchContradiction},
		setup: func(t *testing.T) (string, map[string]any, map[string]any) {
			repo, _, config := launchRepo(t, "")
			in := func(prompt string) map[string]any {
				return map[string]any{"cwd": repo, "session_id": "s1", "tool_name": "Agent", "tool_input": map[string]any{"subagent_type": "bushi-writer", "prompt": prompt}}
			}
			return config, in(strings.Replace(completePrompt, "T2", "the task", 1) + "Then run git stash.\n"), in(completePrompt)
		},
	},
	{
		event: "pre-tool-use-agent", hook: PreToolUseAgent,
		rules: []rule{ruleLaunchSurfaces},
		setup: func(t *testing.T) (string, map[string]any, map[string]any) {
			repo, _, config := launchRepo(t, "")
			in := func(prompt string) map[string]any {
				return map[string]any{"cwd": repo, "session_id": "s1", "tool_name": "Agent", "tool_input": map[string]any{"subagent_type": "bushi-writer", "prompt": prompt}}
			}
			return config, in(strings.Replace(completePrompt, "internal/a.go", ".", 1)), in(completePrompt)
		},
	},
	{
		event: "pre-tool-use-edit", hook: PreToolUseEdit, agent: "bushi-writer",
		rules: []rule{ruleWriterSurfaces},
		setup: func(t *testing.T) (string, map[string]any, map[string]any) {
			config := withBushiConfig(t)
			repo := repoOnBranch(t, "feat/demo")
			tr := writerTranscript(t, "w1", completePrompt)
			in := func(path string) map[string]any {
				return map[string]any{"cwd": repo, "session_id": "s1", "agent_id": "w1", "agent_type": "bushi-writer", "transcript_path": tr, "tool_name": "Edit", "tool_input": map[string]any{"file_path": path}}
			}
			return config, in(filepath.Join(repo, "internal", "b.go")), in(filepath.Join(repo, "internal", "a.go"))
		},
	},
	{
		event: "stop", hook: Stop,
		rules: []rule{ruleStopRisk},
		setup: func(t *testing.T) (string, map[string]any, map[string]any) {
			config := withBushiConfig(t)
			repo := repoOnBranch(t, "feat/x")
			runSessionStart(t, map[string]any{"session_id": "s1", "cwd": repo, "source": "startup"})
			if err := os.WriteFile(filepath.Join(repo, "go.mod"), []byte("module x\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			ownWork(t, repo, "s1")
			in := func(msg string) map[string]any {
				return map[string]any{"session_id": "s1", "cwd": repo, "last_assistant_message": msg}
			}
			return config, in("Added the module.\n\nRisk: none"), in("Risk: delivery [R5] (dependency manifest go.mod)")
		},
	},
	{
		event: "post-tool-use", hook: PostToolUse,
		rules: []rule{ruleTaskDocument},
		setup: func(t *testing.T) (string, map[string]any, map[string]any) {
			config := withBushiConfig(t)
			_, bad := writeTaskDoc(t, strings.Replace(hookDoc, " Route: inline.", "", 1))
			_, good := writeTaskDoc(t, hookDoc)
			in := func(path string) map[string]any {
				return map[string]any{"session_id": "s1", "tool_name": "Edit", "tool_input": map[string]any{"file_path": path}}
			}
			return config, in(bad), in(good)
		},
	},
}

func ledger(t *testing.T, config string) []hooklog.Denial {
	t.Helper()
	ds, err := hooklog.DenialsSince(config, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	return ds
}

func TestEveryDenyIsLoggedByRule(t *testing.T) {
	for _, tc := range denyCases {
		t.Run(tc.event, func(t *testing.T) {
			config, deny, _ := tc.setup(t)
			start := time.Now().Add(-time.Second)
			if out := hookText(t, tc.hook, deny); out == "" {
				t.Fatal("the call was not refused")
			}
			ds := ledger(t, config)
			var got []rule
			for _, d := range ds {
				got = append(got, rule(d.Rule))
				if d.Event != tc.event || d.Session != "s1" || d.AgentType != tc.agent || d.Time.Before(start) || d.Time.After(time.Now()) {
					t.Errorf("entry %+v; want event %s, session s1, agent type %q, the time of the call", d, tc.event, tc.agent)
				}
			}
			if !slices.Equal(got, tc.rules) {
				t.Errorf("ledger rules = %v; want %v, one line per rule", got, tc.rules)
			}
		})
	}
}

func TestAnAllowedCallLogsNoDenial(t *testing.T) {
	for _, tc := range denyCases {
		t.Run(tc.event, func(t *testing.T) {
			config, _, allow := tc.setup(t)
			if out := hookText(t, tc.hook, allow); strings.Contains(out, "deny") || strings.Contains(out, "block") {
				t.Fatalf("the allowed call was refused: %s", out)
			}
			if _, err := os.Stat(hooklog.DenialsPath(config)); !os.IsNotExist(err) {
				t.Errorf("an allowed call wrote the ledger: %v %+v", err, ledger(t, config))
			}
		})
	}
}

func TestTheLedgerNeverHoldsTheReasonText(t *testing.T) {
	config := withBushiConfig(t)
	repo := repoOnBranch(t, "feat/demo")
	stage(t, repo, "creds.txt", "key = "+"AKIA"+"IOSFODNN7ABCDEFG\n")
	out := hookText(t, PreToolUseBash, map[string]any{"cwd": repo, "session_id": "s1", "tool_name": "Bash", "tool_input": map[string]any{"command": `echo "Risk: none" && git commit -m "feat: add creds"`}})
	if !strings.Contains(out, "AWS access key at creds.txt:1") {
		t.Fatalf("the secret was not refused: %s", out)
	}
	data, err := os.ReadFile(hooklog.DenialsPath(config))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), "creds.txt") || strings.Contains(string(data), "AKIA") || strings.Contains(string(data), "not run") {
		t.Errorf("the ledger holds reason text: %s", data)
	}
	if ds := ledger(t, config); len(ds) != 1 || ds[0].Rule != string(ruleCommitSecrets) {
		t.Errorf("ledger = %+v; want one commit-secrets line", ds)
	}
}

func TestAnUnwritableLedgerKeepsTheRefusal(t *testing.T) {
	config := withBushiConfig(t)
	repo := repoOnBranch(t, "feat/demo")
	stage(t, repo, "a.txt", "a\n")
	in := map[string]any{"cwd": repo, "session_id": "s1", "tool_name": "Bash", "tool_input": map[string]any{"command": `echo "Risk: none" && git commit -m "Update stuff"`}}
	want := hookText(t, PreToolUseBash, in)
	if err := os.Remove(hooklog.DenialsPath(config)); err != nil {
		t.Fatal(err)
	}
	if err := os.Mkdir(hooklog.DenialsPath(config), 0o755); err != nil {
		t.Fatal(err)
	}
	if got := hookText(t, PreToolUseBash, in); got != want || !strings.Contains(got, "Conventional Commit") {
		t.Errorf("refusal with an unwritable ledger = %q; want %q", got, want)
	}
}

func TestTheSuiteLeavesTheRealLedgerAlone(t *testing.T) {
	config := os.Getenv("CLAUDE_CONFIG_DIR")
	if config == "" || config == startConfigDir || !strings.HasPrefix(config, os.TempDir()) {
		t.Fatalf("CLAUDE_CONFIG_DIR = %q; want a temporary directory, not %q", config, startConfigDir)
	}
	repo, _, _, _, _ := stateRepo(t)
	t.Setenv("CLAUDE_CONFIG_DIR", config)
	session := "suite-ledger-probe-" + strconv.FormatInt(time.Now().UnixNano(), 10)
	out := hookText(t, PreToolUseBash, map[string]any{"cwd": repo, "session_id": session, "tool_name": "Bash", "tool_input": map[string]any{"command": "rm -f .git/bushi/plan-gate.json"}})
	wantStateRefusal(t, "a bare state write", out)
	if ds := ledger(t, config); len(ds) == 0 || ds[len(ds)-1].Session != session {
		t.Errorf("the refusal did not reach the temporary ledger: %+v", ds)
	}
	if data, err := os.ReadFile(hooklog.DenialsPath(startConfigDir)); err == nil && strings.Contains(string(data), session) {
		t.Errorf("the refusal reached the ledger in %s", startConfigDir)
	}
}
