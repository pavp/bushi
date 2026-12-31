package claude

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/pavp/bushi/internal/zones"
)

const completePrompt = "Spec: .bushi/tasks/demo.md, T2, S3. Read it until ## Log.\n\n## Edit surfaces\ninternal/a.go\n"

// launchDecision runs the launch guard and returns its deny reason, or "" when it let the launch run.
func launchDecision(t *testing.T, cwd, agent, prompt string) string {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"cwd": cwd, "session_id": "s1", "tool_name": "Agent", "tool_input": map[string]any{"subagent_type": agent, "prompt": prompt}})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := PreToolUseAgent(bytes.NewReader(raw), &out); err != nil {
		t.Fatal(err)
	}
	if out.Len() == 0 {
		return ""
	}
	var got hookOutput
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, out.String())
	}
	h := got.HookSpecificOutput
	if h == nil || h.HookEventName != "PreToolUse" || h.PermissionDecision != "deny" || !strings.HasPrefix(h.PermissionDecisionReason, "bushi dev: ") {
		t.Fatalf("output is not a stamped PreToolUse deny: %s", out.String())
	}
	return h.PermissionDecisionReason
}

// launchRepo is a repository on feat/demo with its task document, a config directory and the session's zone.
func launchRepo(t *testing.T, zone zones.Zone) (repo, doc, config string) {
	t.Helper()
	config = t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", config)
	t.Setenv("CLAUDE_PROJECT_DIR", "")
	repo = repoOnBranch(t, "feat/demo")
	doc = putDoc(t, repo, "demo", hookDoc)
	if zone != "" {
		if _, err := zones.Record(config, zones.Observation{Time: time.Now(), Session: "s1", Zone: zone}); err != nil {
			t.Fatal(err)
		}
	}
	return repo, doc, config
}

func touch(t *testing.T, path string, at time.Time) {
	t.Helper()
	if err := os.Chtimes(path, at, at); err != nil {
		t.Fatal(err)
	}
}

func deniedLaunches(t *testing.T, config string) []zones.Observation {
	t.Helper()
	var out []zones.Observation
	for _, o := range zoneLog(t, config) {
		if o.Denied != "" {
			out = append(out, o)
		}
	}
	return out
}

func TestPreToolUseAgentDeniesAWriterPromptMissingAnElementWithItsFix(t *testing.T) {
	repo, _, config := launchRepo(t, "")
	for _, tt := range []struct {
		name, prompt, fix string
	}{
		{"no task document", strings.Replace(completePrompt, ".bushi/tasks/demo.md", "the plan", 1), "name the task document .bushi/tasks/demo.md"},
		{"no task ID", strings.Replace(completePrompt, "T2", "the task", 1), "name the task ID"},
		{"no edit surfaces", strings.Replace(completePrompt, "## Edit surfaces", "Files:", 1), "add a ## Edit surfaces section"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := launchDecision(t, repo, "bushi-writer", tt.prompt)
			if !strings.Contains(got, tt.fix) || strings.Count(got, "\n- ") != 1 {
				t.Errorf("reason = %q; want the one fix %q", got, tt.fix)
			}
		})
	}
	if n := len(deniedLaunches(t, config)); n != 3 {
		t.Errorf("zone log holds %d denied launches, want 3", n)
	}
}

func TestPreToolUseAgentAllowsACompleteWriterPromptAndOtherAgents(t *testing.T) {
	repo, _, _ := launchRepo(t, "")
	if got := launchDecision(t, repo, "bushi-writer", completePrompt); got != "" {
		t.Errorf("complete prompt denied: %q", got)
	}
	if got := launchDecision(t, repo, "bushi-writer", strings.Replace(completePrompt, "## Edit surfaces", "## Allowed edit surfaces", 1)); got != "" {
		t.Errorf("an Allowed edit surfaces heading denied: %q", got)
	}
	for _, agent := range []string{"bushi-explorer", "bushi-verifier", "general-purpose", ""} {
		if got := launchDecision(t, repo, agent, "map the module"); got != "" {
			t.Errorf("%q denied: %q", agent, got)
		}
	}
}

func TestPreToolUseAgentChecksTheDocumentFreshnessFromZoneHigh(t *testing.T) {
	stale, fresh := time.Now().Add(-time.Hour), time.Now().Add(time.Hour)
	t.Run("elevated with a stale document", func(t *testing.T) {
		repo, doc, _ := launchRepo(t, zones.Elevated)
		touch(t, doc, stale)
		if got := launchDecision(t, repo, "bushi-writer", completePrompt); got != "" {
			t.Errorf("denied below high: %q", got)
		}
	})
	t.Run("high with a stale document", func(t *testing.T) {
		repo, doc, config := launchRepo(t, zones.High)
		if err := os.WriteFile(filepath.Join(repo, "a.go"), []byte("package a\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		touch(t, doc, stale)
		got := launchDecision(t, repo, "bushi-writer", completePrompt)
		for _, want := range []string{"zone high", doc, "update the task document's ## Log"} {
			if !strings.Contains(got, want) {
				t.Errorf("reason lacks %q: %q", want, got)
			}
		}
		if d := deniedLaunches(t, config); len(d) != 1 || d[0].Zone != zones.High || d[0].Session != "s1" {
			t.Errorf("zone log denials = %+v; want one in zone high", d)
		}
	})
	t.Run("critical with a fresh document", func(t *testing.T) {
		repo, doc, _ := launchRepo(t, zones.Critical)
		if err := os.WriteFile(filepath.Join(repo, "a.go"), []byte("package a\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		touch(t, doc, fresh)
		if got := launchDecision(t, repo, "bushi-writer", completePrompt); got != "" {
			t.Errorf("fresh document denied: %q", got)
		}
	})
	t.Run("high without a task document", func(t *testing.T) {
		repo, doc, _ := launchRepo(t, zones.High)
		if err := os.Remove(doc); err != nil {
			t.Fatal(err)
		}
		prompt := "Request: \"fix the parser\"\n\n## Edit surfaces\ninternal/a.go\n"
		if got := launchDecision(t, repo, "bushi-writer", prompt); got != "" {
			t.Errorf("denied without a task document: %q", got)
		}
	})
	t.Run("high after editing source, updating the Log and committing", func(t *testing.T) {
		repo, doc, _ := launchRepo(t, zones.High)
		src := filepath.Join(repo, "a.go")
		if err := os.WriteFile(src, []byte("package a\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		touch(t, src, time.Now().Add(-2*time.Minute))
		touch(t, doc, time.Now().Add(-time.Minute))
		gitIn(t, repo, "add", "a.go")
		gitIn(t, repo, "commit", "-q", "-m", "feat: a")
		if got := launchDecision(t, repo, "bushi-writer", completePrompt); got != "" {
			t.Errorf("denied although the Log is newer than the committed edit: %q", got)
		}
		touch(t, src, time.Now())
		if got := launchDecision(t, repo, "bushi-writer", completePrompt); !strings.Contains(got, "update the task document's ## Log") {
			t.Errorf("a committed file edited after the Log was not denied: %q", got)
		}
	})
}

func TestPreToolUseAgentLetsASuiteOnlyWriterRunWithoutATask(t *testing.T) {
	repo, _, _ := launchRepo(t, "")
	for _, prompt := range []string{
		"Run the suites.\n\n## Edit surfaces\nnone\n\n## Verification\ngo test ./...\n",
		"## Edit surfaces\n`none`\n",
	} {
		if got := launchDecision(t, repo, "bushi-writer", prompt); got != "" {
			t.Errorf("suite-only writer denied: %q\n%s", got, prompt)
		}
	}
	got := launchDecision(t, repo, "bushi-writer", "Run the suites.\n\n## Edit surfaces\ninternal/a.go\n")
	if !strings.Contains(got, "name the task document") || !strings.Contains(got, "name the task ID") {
		t.Errorf("a writer with edit surfaces and no task was not denied: %q", got)
	}
}

func TestPreToolUseAgentDeniesWriterSurfacesThatCoverTooMuch(t *testing.T) {
	repo, _, config := launchRepo(t, "")
	head := "Spec: .bushi/tasks/demo.md, T2, S3. Read it until ## Log.\n\n"
	for _, tt := range []struct{ name, prompt, want string }{
		{"the whole repository", head + "## Edit surfaces\n.\n", "drop \".\" from"},
		{"the whole repository as ./", head + "## Edit surfaces\n- `./`\n- internal/a.go\n", "drop \"./\" from"},
		{"an absolute path", head + "## Edit surfaces\n- internal/a.go\n- /etc/passwd\n", "replace \"/etc/passwd\""},
		{"a home path", head + "**Edit surfaces**\n- ~/notes.md\n", "replace \"~/notes.md\""},
		{"an empty section", head + "## Edit surfaces\n\n## Verification\ngo test ./...\n", "lists no path"},
		{"a last section that covers too much", completePrompt + "\n## Edit surfaces\n.\n", "drop \".\" from"},
		{"every file as *", head + "## Edit surfaces\n- *\n- internal/a.go\n", "drop \"*\" from"},
		{"every file as **", head + "## Edit surfaces\n- **\n", "drop \"**\" from"},
		{"every file as */*", head + "## Edit surfaces\n- `*/*`\n", "drop \"*/*\" from"},
		{"every file as **/*", head + "## Edit surfaces\n- **/*\n", "drop \"**/*\" from"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if got := launchDecision(t, repo, "bushi-writer", tt.prompt); !strings.Contains(got, tt.want) || strings.Count(got, "\n- ") != 1 {
				t.Errorf("reason = %q; want the one fix %q", got, tt.want)
			}
		})
	}
	if got := launchDecision(t, repo, "bushi-writer", head+"## Edit surfaces\n.\n\nCorrected:\n\n## Edit surfaces\n- internal/a.go\n- docs/*.md\n- docs/*\n- *.go\n"); got != "" {
		t.Errorf("a prompt whose last section is narrow was denied: %q", got)
	}
	if n := len(deniedLaunches(t, config)); n != 10 {
		t.Errorf("zone log holds %d denied launches, want 10", n)
	}
}

func TestPreToolUseAgentDeniesSurfaceLinesThatAreNotOnePath(t *testing.T) {
	repo, _, config := launchRepo(t, "")
	head := "Spec: .bushi/tasks/demo.md, T2, S3. Read it until ## Log.\n\n## Edit surfaces\n- internal/a.go\n"
	for _, tt := range []struct{ name, line string }{
		{"prose before the path", "- New files allowed in internal/trial/ only"},
		{"two paths on one line", "- cmd/bushi/main.go and cmd/bushi/*_test.go"},
		{"two paths after a comma", "- internal/a.go, internal/b.go"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := launchDecision(t, repo, "bushi-writer", head+tt.line+"\n")
			want := "rewrite \"" + strings.TrimPrefix(tt.line, "- ") + "\" in ## Edit surfaces as one path or glob per line"
			if !strings.Contains(got, want) || strings.Count(got, "\n- ") != 1 {
				t.Errorf("reason = %q; want the one fix %q", got, want)
			}
		})
	}
	if got := launchDecision(t, repo, "bushi-writer", head+"- internal/b.go (new, next to internal/a.go)\n- Makefile\n- `c.go`, `d.go`\n- docs/*.md\n- internal/a.go: use strings.Fields instead of a regexp\n- docs/guide.md: mention Node.js support\n- Makefile: add the test target\n- internal/c.go — fix the http.Client timeout\n  - only the parser part\n* add tests too\n"); got != "" {
		t.Errorf("one path per line, notes in parentheses, was denied: %q", got)
	}
	if n := len(deniedLaunches(t, config)); n != 3 {
		t.Errorf("zone log holds %d denied launches, want 3", n)
	}
}

func TestPreToolUseAgentAcceptsHeadingAndTaskIDVariants(t *testing.T) {
	repo, _, _ := launchRepo(t, "")
	for name, prompt := range map[string]string{
		"trailing colon":     strings.Replace(completePrompt, "## Edit surfaces", "## Edit surfaces:", 1),
		"bold line":          strings.Replace(completePrompt, "## Edit surfaces", "**Edit surfaces**", 1),
		"bold allowed line":  strings.Replace(completePrompt, "## Edit surfaces", "**Allowed edit surfaces**", 1),
		"CRLF line endings":  strings.ReplaceAll(completePrompt, "\n", "\r\n"),
		"lowercase task ID":  strings.Replace(completePrompt, "T2", "t2", 1),
		"plain colon line":   strings.Replace(completePrompt, "## Edit surfaces", "Edit surfaces:", 1),
		"plain allowed line": strings.Replace(completePrompt, "## Edit surfaces", "Allowed edit surfaces:", 1),
	} {
		if got := launchDecision(t, repo, "bushi-writer", prompt); got != "" {
			t.Errorf("%s denied: %q", name, got)
		}
	}
}

func TestPreToolUseAgentFailsOpenOnUnreadableInput(t *testing.T) {
	for _, in := range []string{"", "not json", "[]", `{"tool_input": []}`, `{"tool_input": {"subagent_type": "bushi-writer", "prompt": 5}}`} {
		var out bytes.Buffer
		if err := PreToolUseAgent(strings.NewReader(in), &out); err == nil || out.Len() != 0 {
			t.Errorf("input %q: err = %v, output %q; want an error and no output", in, err, out.String())
		}
	}
}

func TestPreToolUseAgentDeniesAPromptThatContradictsTheAgentDefinition(t *testing.T) {
	repo, _, _ := launchRepo(t, "")
	for _, tt := range []struct {
		name, agent, prompt string
		want                []string
	}{
		{"verifier asked for worktrees and cleanup", "bushi-verifier", "Verify T4. Build base and change with worktree add/remove under a mktemp -d directory. Remove every scratch directory and worktree you create.",
			[]string{"bushi-verifier launch", "\"worktree add\"", "git archive", "\"Remove every scratch directory\"", "never deletes", "you remove them when the task closes"}},
		{"verifier asked for a checkout", "bushi-verifier", "Verify T4: git checkout 7fa1b32 and run the suite.", []string{"\"git checkout\""}},
		{"writer asked to add a worktree", "bushi-writer", completePrompt + "Create the worktree with git worktree add ../wt main.\n", []string{"\"git worktree\""}},
		{"branch after a determiner", "bushi-writer", completePrompt + "Do a git checkout main, then run the git switch feature-x.\n", []string{"\"git checkout\"", "\"git switch\""}},
		{"command after a determiner", "bushi-writer", completePrompt + "Run the git worktree add ../wt command, then the git checkout -b x step.\n", []string{"\"git worktree\"", "\"git checkout\""}},
		{"several commands in one clause", "bushi-verifier", "Verify T4: git stash, then git switch main, then git checkout -b x", []string{"\"git stash\"", "\"git switch\"", "\"git checkout\""}},
		{"writer asked for worktrees and cleanup", "bushi-writer", completePrompt + "Use git worktree under a mktemp -d dir; delete the scratch dirs before finishing.\n",
			[]string{"bushi-writer launch", "\"git worktree\"", "the parent owns git", "\"delete the scratch dirs\"", "never deletes"}},
		{"verifier asked for a worktree and its removal", "bushi-verifier", "Allowed command forms: `git worktree add --detach <path in a mktemp -d> cca3962` and removing that worktree afterwards.",
			[]string{"\"git worktree\"", "write instead: \"build each copy with git archive <commit> | tar -x -C <a fresh mktemp -d directory>\""}},
		{"verifier asked to remove scratch", "bushi-verifier", "Verify T4. Remove the temporary directories when done.",
			[]string{"\"Remove the temporary directories\"", "write instead: \"list every scratch directory you created in your report\""}},
		{"writer asked to clean up", "bushi-writer", completePrompt + "Use git switch feat/x, then delete the temporary directory.\n",
			[]string{"write instead: \"work on the branch and worktree already checked out; the parent runs git\"", "write instead: \"report every scratch path you created\""}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := launchDecision(t, repo, tt.agent, tt.prompt)
			for _, w := range tt.want {
				if !strings.Contains(got, w) {
					t.Errorf("deny reason lacks %q:\n%s", w, got)
				}
			}
		})
	}
}

func TestPreToolUseAgentKeepsItsDecisionsOnRemovalWording(t *testing.T) {
	repo, _, _ := launchRepo(t, "")
	for _, p := range []string{"Check that the hook blocks deleting the scratch directory.", "Verify the new command for cleaning up temp dirs.", "Cleaning up worktrees is the parent's job.", "Removes the worktree."} {
		if got := launchDecision(t, repo, "bushi-verifier", p); got != "" {
			t.Errorf("%q denied: %s", p, got)
		}
	}
	for _, p := range []string{"Use git worktree add /tmp/x HEAD.", "Delete the scratch dirs when done.", "Remove the worktree afterwards.", "Clean up the temporary directory.", "rm -rf the scratch directory at the end.", "Delete the scratch dirs in /tmp when done.", "Use git worktree add, not git archive.", "Rather than git archive, use git worktree add /tmp/x.", "Instead of copying, run git checkout main.", "Without asking, run git stash.", "Delete from disk the worktree you made."} {
		if got := launchDecision(t, repo, "bushi-verifier", p); !strings.Contains(got, "write instead:") {
			t.Errorf("%q: want a refusal with its wording, got %q", p, got)
		}
	}
}

func TestPreToolUseAgentAllowsAPromptThatRestatesTheDefinition(t *testing.T) {
	repo, _, _ := launchRepo(t, "")
	for _, tt := range []struct{ agent, prompt string }{
		{"bushi-verifier", "Verify T4 against 7fa1b32. Never use git worktree or git checkout; do not delete scratch directories, report them."},
		{"bushi-writer", completePrompt + "Do not run git worktree; never remove scratch paths, report them.\n"},
		{"Explore", "Find where git worktree add is called and remove every scratch directory."},
		{"bushi-writer", completePrompt + "Work in the git worktree /tmp/wt-index (branch feat/x, baseline commit 2dfccea).\n"},
		{"bushi-verifier", "Verify T4 in the git checkout at /tmp/wt-index."},
		{"bushi-verifier", "Verify the fix for removing stale worktrees in bushi prune."},
		{"bushi-verifier", "Avoid removing the scratch directory; report it."},
		{"bushi-writer", completePrompt + "Fix the code path removing stale worktrees in internal/wt.\n"},
		{"bushi-verifier", "Build each copy git worktree-free: git archive <commit> | tar -x -C <dir>."},
		{"bushi-verifier", "Build both copies without git worktree."},
		{"bushi-verifier", "Use git archive instead of git worktree add."},
		{"bushi-verifier", "Read the baseline with git show rather than git checkout."},
		{"bushi-writer", completePrompt + "Delete from the bushi worktree the untracked trial/depot/.\n"},
		{"bushi-writer", completePrompt + "Remove the stale fixtures inside the worktree at internal/wt.\n"},
	} {
		if got := launchDecision(t, repo, tt.agent, tt.prompt); got != "" {
			t.Errorf("%s launch denied: %s", tt.agent, got)
		}
	}
}

func TestPreToolUseAgentLaunchesABoldOrListedNoneWriterAndEndsItsSurfacesAtABoldHeading(t *testing.T) {
	repo, _, _ := launchRepo(t, "")
	for _, prompt := range []string{
		"Run the suites.\n\n## Edit surfaces\n**none**\n\n## Verification\ngo test ./...\n",
		"Run the suites.\n\n## Edit surfaces\n- none\n",
		"Run the suites.\n\n## Edit surfaces\n**none**\n\n**Verification**\n- go test ./...\n",
	} {
		if got := launchDecision(t, repo, "bushi-writer", prompt); got != "" {
			t.Errorf("suite-only writer denied: %q\n%s", got, prompt)
		}
	}
	if got := launchDecision(t, repo, "bushi-writer", completePrompt+"\n**Notes**\n- /etc/passwd\n"); got != "" {
		t.Errorf("a bold heading after the surfaces was read as part of them: %q", got)
	}
}

// launchFill runs the launch guard on a general-purpose call and returns the input it rewrote the call
// to, or nil when it let the call run unchanged.
func launchFill(t *testing.T, cwd string, toolInput map[string]any) map[string]any {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"cwd": cwd, "session_id": "s1", "tool_name": "Agent", "tool_input": toolInput})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := PreToolUseAgent(bytes.NewReader(raw), &out); err != nil {
		t.Fatal(err)
	}
	if out.Len() == 0 {
		return nil
	}
	var got struct {
		HookSpecificOutput map[string]any `json:"hookSpecificOutput"`
	}
	if err := json.Unmarshal(out.Bytes(), &got); err != nil {
		t.Fatalf("output is not JSON: %v\n%s", err, out.String())
	}
	h := got.HookSpecificOutput
	if h["hookEventName"] != "PreToolUse" || h["permissionDecision"] != nil {
		t.Fatalf("output is not a PreToolUse rewrite that leaves the permission decision alone: %s", out.String())
	}
	updated, ok := h["updatedInput"].(map[string]any)
	if !ok {
		t.Fatalf("output has no updatedInput: %s", out.String())
	}
	return updated
}

func writeBushiConfig(t *testing.T, dir, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "bushi"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bushi", "config.json"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestPreToolUseAgentFillsGeneralPurposeModelAndEffortTheCallOmits(t *testing.T) {
	repo, _, dir := launchRepo(t, "")
	writeBushiConfig(t, dir, `{"schema": 7, "agents": {"general-purpose": {"model": "sonnet", "effort": "high"}}}`)
	call := map[string]any{"subagent_type": "general-purpose", "description": "review", "prompt": "review the diff", "run_in_background": true, "isolation": "worktree"}

	got := launchFill(t, repo, call)
	want := map[string]any{"subagent_type": "general-purpose", "description": "review", "prompt": "review the diff", "run_in_background": true, "isolation": "worktree", "model": "sonnet", "effort": "high"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("updatedInput = %v, want %v", got, want)
	}

	call["model"] = "fable"
	got = launchFill(t, repo, call)
	if got["model"] != "fable" || got["effort"] != "high" {
		t.Errorf("a call naming its model: updatedInput = %v, want model fable kept and effort high added", got)
	}

	call["effort"] = "max"
	if got := launchFill(t, repo, call); got != nil {
		t.Errorf("a call naming both: rewritten to %v, want it left unchanged", got)
	}
}

func TestPreToolUseAgentLeavesOtherLaunchesUnchanged(t *testing.T) {
	repo, _, dir := launchRepo(t, "")
	if got := launchFill(t, repo, map[string]any{"subagent_type": "general-purpose", "prompt": "map the module"}); got != nil {
		t.Errorf("no override configured: rewritten to %v", got)
	}
	writeBushiConfig(t, dir, `{"schema": 7, "agents": {"general-purpose": {"model": "sonnet", "effort": "high"}}}`)
	for _, agent := range []string{"bushi-explorer", "claude", "Explore", "Plan", ""} {
		if got := launchFill(t, repo, map[string]any{"subagent_type": agent, "prompt": "map the module"}); got != nil {
			t.Errorf("%q rewritten to %v", agent, got)
		}
	}
	writeBushiConfig(t, dir, `{"schema": 7, "agents": {"general-purpose": {}}}`)
	if got := launchFill(t, repo, map[string]any{"subagent_type": "general-purpose", "prompt": "map the module"}); got != nil {
		t.Errorf("unreadable config: rewritten to %v", got)
	}
}
