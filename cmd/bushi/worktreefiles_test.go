package main

import (
	"encoding/json"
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

// runCommand runs a shell command in cwd between the hooks the runtime runs around it, and returns what the agent is told.
func runCommand(t *testing.T, runtime, dir, cwd, command string) string {
	t.Helper()
	opencode := map[string]any{"sessionID": "s1", "callID": command, "agent": "build", "cwd": cwd, "configDir": dir, "tool": "shell", "input": map[string]any{"command": command}}
	claude := map[string]any{"session_id": "s1", "tool_use_id": command, "cwd": cwd, "tool_name": "Bash", "tool_input": map[string]any{"command": command}}
	if runtime == "opencode" {
		sessionAnswer(t, "pre-tool-use-bash", opencode)
	} else {
		claudeContext(t, "pre-tool-use-bash", claude)
	}
	ended := filepath.Join(t.TempDir(), "ended")
	cmd := exec.Command("bash", "-c", "trap 'pwd > "+ended+"' EXIT\n"+command)
	cmd.Dir = cwd
	err := cmd.Run()
	if runtime == "opencode" {
		return sessionAnswer(t, "post-tool-use-bash", opencode).Context
	}
	// Claude Code names the directory the command ended in, and tells only the batch of one that failed.
	at, readErr := os.ReadFile(ended)
	if readErr != nil {
		t.Fatal(readErr)
	}
	claude["cwd"] = strings.TrimSpace(string(at))
	if err == nil {
		return claudeContext(t, "post-tool-use-bash", claude)
	}
	transcript := filepath.Join(t.TempDir(), "transcript.jsonl")
	writeFile(t, transcript, "")
	return claudeContext(t, "post-tool-batch", map[string]any{"session_id": "s1", "cwd": claude["cwd"], "transcript_path": transcript, "tool_calls": []any{map[string]any{"tool_use_id": command}}})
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
		t.Run(runtime, func(t *testing.T) {
			repo, wt, dir := envRepo(t)
			at := t.TempDir()
			t.Setenv("AT", at)
			writeFile(t, filepath.Join(repo, "sub", "f"), "x")
			for _, c := range []struct {
				from, command string
				added         []string
			}{
				{repo, "git worktree add -b feat/a " + at + "/a", []string{"a"}},
				{at, "git -C " + repo + " worktree add -B feat/b " + at + "/b", []string{"b"}},
				{at, "cd " + repo + " && git worktree add --detach " + at + "/c HEAD && ls " + at + "/c", []string{"c"}},
				{repo, "git worktree add .worktrees/d -b feat/d && ln -s $PWD/.worktrees/d $AT/d && cd .worktrees/d && pwd", []string{"d"}},
				{filepath.Join(repo, "sub"), "cd .. && git worktree add .worktrees/e -b feat/e && ln -s $PWD/.worktrees/e $AT/e", []string{"e"}},
				{repo, `W=$AT/f; git worktree add "$W" -b feat/f`, []string{"f"}},
				{repo, `for b in g h; do git worktree add "$AT/$b" -b feat/$b; done`, []string{"g", "h"}},
				{repo, "git worktree add -b feat/i $AT/i && cd $AT/i && false", []string{"i"}},
				{repo, "git worktree remove --force $AT/a && git worktree add $AT/a feat/a", []string{"a"}},
			} {
				said := runCommand(t, runtime, dir, c.from, c.command)
				for _, name := range c.added {
					if got, err := os.ReadFile(filepath.Join(at, name, ".env.local")); err != nil || string(got) != "KEY="+envValue+"\n" {
						t.Errorf("%s: %s/.env.local = %q, %v", c.command, name, got, err)
					}
				}
				if strings.Count(said, "Bushi copied .env.local") != len(c.added) || strings.Contains(said, envValue) {
					t.Errorf("%s: the agent is told %q", c.command, said)
				}
			}
			for _, command := range []string{"git worktree list", "git status", "echo git worktree add " + wt, "git worktree add -b feat/z " + wt + " || true", "git worktree add -b feat/z " + wt} {
				if said := runCommand(t, runtime, dir, repo, command); strings.Contains(said, "Bushi copied") {
					t.Errorf("%s: told %q", command, said)
				}
			}
			if _, err := os.Stat(filepath.Join(wt, ".env.local")); !os.IsNotExist(err) {
				t.Errorf("a worktree no command added got the file: %v", err)
			}
		})
	}
}

func TestTheAgentHearsOfAWorktreeBushiCannotFind(t *testing.T) {
	for _, runtime := range []string{"claude-code", "opencode"} {
		repo, _, dir := envRepo(t)
		at := t.TempDir()
		said := runCommand(t, runtime, dir, at, "R="+repo+`; git -C "$R" worktree add `+at+"/a -b feat/a; true")
		if !strings.Contains(said, "could not tell which repository") {
			t.Errorf("%s: told %q", runtime, said)
		}
		if said := runCommand(t, runtime, dir, repo, "R="+repo+`; git -C "$R" worktree add `+at+"/b -b feat/b"); strings.Contains(said, "could not tell") || !strings.Contains(said, "Bushi copied .env.local") {
			t.Errorf("%s, in the session's own repository: told %q", runtime, said)
		}
		for _, d := range []string{dir, os.Getenv("CLAUDE_CONFIG_DIR")} {
			writeFile(t, config.Path(d), jsonOf(t, config.Config{Schema: config.SchemaVersion, OptOuts: []string{config.OptOutWorktreeFiles}}))
		}
		if said := runCommand(t, runtime, dir, at, "R="+repo+`; git -C "$R" worktree add `+at+"/c -b feat/c; true"); strings.Contains(said, "could not tell") {
			t.Errorf("%s, opted out: told %q", runtime, said)
		}
	}
}

func TestAFailedCommandsCopyIsToldWithoutATranscript(t *testing.T) {
	repo, _, _ := envRepo(t)
	command := "git worktree add " + filepath.Join(t.TempDir(), "a") + " -b feat/a"
	in := map[string]any{"session_id": "s1", "tool_use_id": "t1", "cwd": repo, "tool_name": "Bash", "tool_input": map[string]any{"command": command}}
	claudeContext(t, "pre-tool-use-bash", in)
	cmd := exec.Command("bash", "-c", command)
	cmd.Dir = repo
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	batch := map[string]any{"session_id": "s1", "cwd": repo, "transcript_path": filepath.Join(repo, "none.jsonl"), "tool_calls": []any{map[string]any{"tool_use_id": "t1"}}}
	if said := claudeContext(t, "post-tool-batch", batch); !strings.Contains(said, "Bushi copied .env.local") {
		t.Errorf("told %q", said)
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
