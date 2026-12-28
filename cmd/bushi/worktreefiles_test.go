package main

import (
	"encoding/json"
	"os"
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
		if _, notice := startSession(t, runtime, dir, wt, "startup"); !strings.Contains(notice, "copied no local files") || !strings.Contains(notice, ".worktreeinclude") {
			t.Errorf("%s: the user is told %q", runtime, notice)
		}
	}
}
