package main

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/config"
)

const envValue = "tok-made-up"

// envRepo is hookRepo with an ignored .env.local, and a linked worktree made outside any agent.
func envRepo(t *testing.T) (repo, wt, dir string) {
	t.Helper()
	repo, dir = hookRepo(t, nil)
	writeFile(t, filepath.Join(repo, ".gitignore"), ".env*\n.bushi/\n")
	gitIn(t, repo, "add", ".gitignore")
	gitIn(t, repo, "commit", "-q", "-m", "chore: ignore")
	writeFile(t, filepath.Join(repo, ".env.local"), "KEY="+envValue+"\n")
	wt = filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/y", wt)
	return repo, wt, dir
}

// startSession starts a session in cwd and returns what the agent and the user are told.
func startSession(t *testing.T, runtime, dir, cwd, source string) (context, notice string) {
	t.Helper()
	if runtime == "opencode" {
		a := sessionAnswer(t, "session-start", map[string]any{"sessionID": "s1", "cwd": cwd, "configDir": dir, "source": source})
		return a.Context, a.Notice
	}
	var got struct {
		SystemMessage      string
		HookSpecificOutput struct{ AdditionalContext string }
	}
	if out := hookOut(t, jsonOf(t, map[string]any{"session_id": "s1", "cwd": cwd, "source": source}), "session-start"); out != "" {
		if err := json.Unmarshal([]byte(out), &got); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	return got.HookSpecificOutput.AdditionalContext, got.SystemMessage
}

func TestASessionInALinkedWorktreeGetsTheIgnoredEnvFiles(t *testing.T) {
	for _, runtime := range []string{"claude-code", "opencode"} {
		for _, source := range []string{"startup", "resume"} {
			t.Run(runtime+" "+source, func(t *testing.T) {
				_, wt, dir := envRepo(t)
				context, notice := startSession(t, runtime, dir, wt, source)
				if got, err := os.ReadFile(filepath.Join(wt, ".env.local")); err != nil || string(got) != "KEY="+envValue+"\n" {
					t.Fatalf(".env.local = %q, %v", got, err)
				}
				for who, said := range map[string]string{"agent": context, "user": notice} {
					if !strings.Contains(said, "Bushi copied .env.local") || strings.Contains(said, envValue) {
						t.Errorf("the %s is told %q", who, said)
					}
				}
				if context, notice := startSession(t, runtime, dir, wt, source); strings.Contains(context+notice, "Bushi copied") {
					t.Errorf("told again with nothing to copy: %q %q", context, notice)
				}
			})
		}
	}
}

func TestASessionCopiesNoFilesWhenItShouldNot(t *testing.T) {
	for _, runtime := range []string{"claude-code", "opencode"} {
		t.Run(runtime, func(t *testing.T) {
			repo, wt, dir := envRepo(t)
			for name, start := range map[string]func() (string, string){
				"main checkout": func() (string, string) { return startSession(t, runtime, dir, repo, "startup") },
				"compaction":    func() (string, string) { return startSession(t, runtime, dir, wt, "compact") },
				"opted out": func() (string, string) {
					for _, d := range []string{dir, os.Getenv("CLAUDE_CONFIG_DIR")} {
						writeFile(t, config.Path(d), jsonOf(t, config.Config{Schema: config.SchemaVersion, OptOuts: []string{config.OptOutWorktreeFiles}}))
					}
					defer func() {
						for _, d := range []string{dir, os.Getenv("CLAUDE_CONFIG_DIR")} {
							os.Remove(config.Path(d))
						}
					}()
					return startSession(t, runtime, dir, wt, "startup")
				},
				// Whether the user opted out cannot be read here.
				"broken config": func() (string, string) {
					for _, d := range []string{dir, os.Getenv("CLAUDE_CONFIG_DIR")} {
						writeFile(t, config.Path(d), `{"schema": 1, "optOuts": ["worktree-files"], "unknown": 1}`)
						defer os.Remove(config.Path(d))
					}
					return startSession(t, runtime, dir, wt, "startup")
				},
			} {
				if context, notice := start(); strings.Contains(context+notice, "Bushi copied") {
					t.Errorf("%s: told %q %q", name, context, notice)
				}
				if _, err := os.Stat(filepath.Join(wt, ".env.local")); !os.IsNotExist(err) {
					t.Fatalf("%s: copied, %v", name, err)
				}
			}
		})
	}
}

func TestASessionSaysWhyNoFilesWereCopied(t *testing.T) {
	repo, wt, dir := envRepo(t)
	for i := range 201 {
		writeFile(t, filepath.Join(repo, ".env.d", strings.Repeat("x", i+1)), "x")
	}
	writeFile(t, filepath.Join(repo, ".worktreeinclude"), ".env*\n")
	for _, runtime := range []string{"claude-code", "opencode"} {
		context, notice := startSession(t, runtime, dir, wt, "startup")
		if !strings.Contains(notice, "copied no local files") || !strings.Contains(notice, ".worktreeinclude") {
			t.Errorf("%s: the user is told %q", runtime, notice)
		}
		if !strings.Contains(context, "copied no local files") || !strings.Contains(context, "tell the user") {
			t.Errorf("%s: the agent is told %q", runtime, context)
		}
	}
}

// afterCommand reports a shell command that ended to the runtime's hook and returns what the agent is told.
func afterCommand(t *testing.T, runtime, dir, cwd, command string) string {
	t.Helper()
	if runtime == "opencode" {
		return sessionAnswer(t, "post-tool-use-bash", map[string]any{"sessionID": "s1", "callID": "c1", "agent": "build", "cwd": cwd, "configDir": dir, "tool": "shell", "input": map[string]any{"command": command}}).Context
	}
	return claudeContext(t, "post-tool-use-bash", map[string]any{"session_id": "s1", "tool_use_id": "t1", "cwd": cwd, "tool_name": "Bash", "tool_input": map[string]any{"command": command}})
}

func claudeContext(t *testing.T, hook string, in map[string]any) string {
	t.Helper()
	var got struct {
		HookSpecificOutput struct{ AdditionalContext string }
	}
	if out := hookOut(t, jsonOf(t, in), hook); out != "" {
		if err := json.Unmarshal([]byte(out), &got); err != nil {
			t.Fatalf("%v: %s", err, out)
		}
	}
	return got.HookSpecificOutput.AdditionalContext
}

func TestAWorktreeACommandAddsGetsTheIgnoredEnvFiles(t *testing.T) {
	for _, runtime := range []string{"claude-code", "opencode"} {
		repo, wt, dir := envRepo(t)
		for _, command := range []string{
			"git worktree add -b feat/z %s", "cd " + repo + " && git worktree add --detach %s HEAD && ls %[1]s", "git -C " + repo + " worktree add -B feat/w %s",
		} {
			added := filepath.Join(t.TempDir(), "added")
			command = fmt.Sprintf(command, added)
			if out, err := exec.Command("bash", "-c", "cd "+repo+" && "+command).CombinedOutput(); err != nil {
				t.Fatalf("%s: %v %s", command, err, out)
			}
			said := afterCommand(t, runtime, dir, repo, command)
			if got, err := os.ReadFile(filepath.Join(added, ".env.local")); err != nil || string(got) != "KEY="+envValue+"\n" {
				t.Errorf("%s, %s: .env.local = %q, %v", runtime, command, got, err)
			}
			if !strings.Contains(said, "Bushi copied .env.local") || !strings.Contains(said, added) || strings.Contains(said, envValue) {
				t.Errorf("%s, %s: the agent is told %q", runtime, command, said)
			}
		}
		for _, command := range []string{"git worktree list", "git status", "echo git worktree add " + wt} {
			if said := afterCommand(t, runtime, dir, repo, command); strings.Contains(said, "Bushi copied") {
				t.Errorf("%s, %s: told %q", runtime, command, said)
			}
		}
		if _, err := os.Stat(filepath.Join(wt, ".env.local")); !os.IsNotExist(err) {
			t.Errorf("%s: a worktree no command added got the file: %v", runtime, err)
		}
	}
}

func TestAWorktreeClaudeCodeEntersGetsTheIgnoredEnvFiles(t *testing.T) {
	_, wt, _ := envRepo(t)
	in := map[string]any{"session_id": "s1", "tool_use_id": "t1", "cwd": wt, "tool_name": "EnterWorktree", "tool_input": map[string]any{"name": "wt"}}
	said := claudeContext(t, "post-tool-use-worktree", in)
	if got, err := os.ReadFile(filepath.Join(wt, ".env.local")); err != nil || string(got) != "KEY="+envValue+"\n" {
		t.Errorf(".env.local = %q, %v", got, err)
	}
	if !strings.Contains(said, "Bushi copied .env.local") || strings.Contains(said, envValue) {
		t.Errorf("the agent is told %q", said)
	}
}
