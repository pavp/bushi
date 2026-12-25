package claude

import (
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/pavp/bushi/internal/agents"
	"github.com/pavp/bushi/internal/hooklog"
	"github.com/pavp/bushi/internal/manifest"
)

// otherHost is a runtime other than Claude Code, as its codec would describe it.
var otherHost = &agents.Host{Product: "Other", Install: "install-other", NoVerifier: "Other cannot launch one yet.", RenderVersion: 1}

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
	if !strings.Contains(d.UserMessage, "run install-other") || strings.Contains(d.UserMessage, "output style") {
		t.Errorf("warnings: %q", d.UserMessage)
	}
	if !strings.Contains(d.Context, "Other config directory is "+dir) || strings.Contains(d.Context, "Claude Code") {
		t.Errorf("context: %q", d.Context)
	}
}

func TestSessionStartLeavesMemoryOutOnARuntimeWithoutIt(t *testing.T) {
	withBushiConfig(t)
	engramIndex = func(string, int, time.Duration) string { return "index" }
	t.Cleanup(func() { engramIndex = defaultEngramIndex })
	host := *otherHost
	host.NoMemory = true
	d, err := OnSessionStart(agents.Event{Name: agents.SessionStart, Cwd: repoOnBranch(t, "feat/x"), SessionID: "s", Source: "startup", StateDir: t.TempDir(), Host: &host})
	if err != nil || d.Context != "" {
		t.Errorf("context %q, %v; want none", d.Context, err)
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
