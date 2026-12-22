package claude

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/pavp/bushi/internal/agents"
	"github.com/pavp/bushi/internal/hooklog"
	"github.com/pavp/bushi/internal/manifest"
)

// otherHost is a runtime other than Claude Code, as its codec would describe it.
var otherHost = &agents.Host{Product: "Other", Install: "bushi install --runtime other", NoVerifier: "Other cannot launch one yet.", RenderVersion: 1}

func TestTheRefusalsNameTheRuntimeOfTheEvent(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat(auth): add tokens\n\nRisk: item 2 (auth)")
	bash := func(command string, background bool) string {
		d, err := GuardBash(agents.Event{Name: agents.PreToolUse, Cwd: repo, SessionID: "s", StateDir: t.TempDir(), Host: otherHost,
			Tool: agents.ToolInput{Command: command, RunInBackground: background}})
		if err != nil {
			t.Fatal(err)
		}
		return d.DenyReason
	}
	if got := bash("git push", false); !strings.Contains(got, "high-risk") || !strings.Contains(got, otherHost.NoVerifier) {
		t.Errorf("the push refusal names no way out on this runtime: %q", got)
	}
	if got := bash("git commit -m 'feat: x' &", false); !strings.Contains(got, "in the background") || strings.Contains(got, "run_in_background") {
		t.Errorf("the background refusal names Claude Code's option: %q", got)
	}
	d, err := AfterBash(agents.Event{Name: agents.PostToolUse, Cwd: repo, SessionID: "s", StateDir: t.TempDir(), Host: otherHost, Tool: agents.ToolInput{Command: "git commit"}})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(d.Context, "bushi-verifier is due") || !strings.Contains(d.Context, otherHost.NoVerifier) {
		t.Errorf("the verifier notice names no way out on this runtime: %q", d.Context)
	}
}

func TestStopTellsTheUserOfUnverifiedCommitsWhereNoVerifierCanRun(t *testing.T) {
	withBushiConfig(t)
	repo, dir := repoOnBranch(t, "feat/x"), t.TempDir()
	verifierReported(t, repo, "agent_1", blockedReport("S1: unmet"))
	verifierReported(t, repo, "agent_2", blockedReport("S1: unmet: still"))
	commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat(auth): add tokens\n\nRisk: item 2 (auth)")
	file, _ := verifierFile(repo)
	before, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	stop := func(session string) agents.Decision {
		t.Helper()
		d, err := OnStop(agents.Event{Name: agents.Stop, Cwd: repo, SessionID: session, StateDir: dir, Host: otherHost})
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	for _, session := range []string{"s1", "s2"} {
		d := stop(session)
		if d.Block || !strings.Contains(d.UserMessage, "feat(auth): add tokens") || !strings.Contains(d.UserMessage, "Other cannot launch a bushi-verifier yet") {
			t.Errorf("%s: %+v", session, d)
		}
		if d := stop(session); d.Block || d.UserMessage != "" {
			t.Errorf("%s told twice: %+v", session, d)
		}
	}
	if after, err := os.ReadFile(file); err != nil || string(after) != string(before) {
		t.Errorf("the state shared with Claude Code changed: %v\n%s", err, after)
	}
	if got := verifierNotice(t, repo); got.Decision != "block" || !strings.Contains(got.Reason, "launch a bushi-verifier") || !strings.Contains(got.SystemMessage, "blocked 2 times in a row") {
		t.Errorf("Claude Code no longer asks: %+v", got)
	}
}

func TestAStopKilledWhileGitRunsUsesUpNoCheck(t *testing.T) {
	stop := func(t *testing.T, repo string) {
		t.Helper()
		git, err := exec.LookPath("git")
		if err != nil {
			t.Fatal(err)
		}
		state, bin, seen := filepath.Join(t.TempDir(), "state"), t.TempDir(), filepath.Join(t.TempDir(), "seen")
		seedFingerprint(repo, state, "s1", nil)
		if err := os.WriteFile(filepath.Join(repo, "b.go"), []byte("package b\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		// Each git call notes what the session remembers by then, which is what a kill during it leaves.
		script := fmt.Sprintf("#!/bin/sh\n(cd '%s/bushi' && find . -type f | sort | xargs cat | cksum) >> '%s'\nexec '%s' \"$@\"\n", state, seen, git)
		if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
		d, err := OnStop(agents.Event{Name: agents.Stop, Cwd: repo, SessionID: "s1", StateDir: state, Host: otherHost})
		if err != nil || !d.Block && d.UserMessage == "" {
			t.Fatalf("nothing was asked or told: %+v, %v", d, err)
		}
		_ = exec.Command("git", "--version").Run()
		data, _ := os.ReadFile(seen)
		lines := strings.Split(strings.TrimSpace(string(data)), "\n")
		during, after := lines[:len(lines)-1], lines[len(lines)-1]
		if len(during) < 2 || len(slices.Compact(during)) != 1 || during[0] == after {
			t.Errorf("the checks were used up while git still ran:\n%s", data)
		}
	}
	t.Run("plan and unverified commit", func(t *testing.T) {
		repo, _ := gateRepo(t, "")
		commitFile(t, repo, "internal/auth/a.go", "package auth\n", "feat(auth): add tokens\n\nRisk: item 2 (auth)")
		stop(t, repo)
	})
	t.Run("finished substack", func(t *testing.T) {
		repo, doc := gateRepo(t, "")
		finishSubstack(t, repo, doc)
		stop(t, repo)
	})
}

func TestSessionStartDescribesTheRuntimeOfTheEvent(t *testing.T) {
	withBushiConfig(t)
	repo, dir := repoOnBranch(t, "feat/x"), t.TempDir()
	m := manifest.New("other")
	m.Artifacts = append(m.Artifacts, manifest.Entry{ID: "extension", Kind: manifest.KindFile, File: dir + "/index.ts"})
	m.Digest = "written-by-another-bushi"
	if err := manifest.Save(dir, m); err != nil {
		t.Fatal(err)
	}
	engramIndex = func(string, int, time.Duration) string { return "index" }
	t.Cleanup(func() { engramIndex = defaultEngramIndex })
	d, err := OnSessionStart(agents.Event{Name: agents.SessionStart, Cwd: repo, SessionID: "s", Source: "startup", StateDir: dir, Host: otherHost})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(d.UserMessage, "run bushi install --runtime other") || strings.Contains(d.UserMessage, "output style") {
		t.Errorf("warnings: %q", d.UserMessage)
	}
	if !strings.Contains(d.Context, "Other config directory is "+dir) || strings.Contains(d.Context, "Claude Code") {
		t.Errorf("context: %q", d.Context)
	}
}

func TestAHandlerLogsInTheStateDirectoryOfTheEvent(t *testing.T) {
	configured, other := t.TempDir(), t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", configured)
	end := begin(agents.Event{StateDir: other})
	logGate("stop", errors.New("broken"))
	end()
	if got, err := os.ReadFile(hooklog.Path(other)); err != nil || !strings.Contains(string(got), "broken") {
		t.Errorf("the event's state directory holds no log: %q, %v", got, err)
	}
	if _, err := os.Stat(hooklog.Path(configured)); !os.IsNotExist(err) {
		t.Errorf("the log reached the environment's config directory: %v", err)
	}
}
