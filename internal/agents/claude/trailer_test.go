package claude

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestPreToolUseBashRequiresARiskTrailerNamingTheRaisedItems(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	stage(t, repo, "go.mod", "module x\n")
	stage(t, repo, "a.go", "package x\n")
	heredoc := "git commit -m \"$(cat <<'EOF'\nfeat: add the module\n\nBody.\n\n%s\nEOF\n)\""
	for _, tt := range []struct{ name, cmd, want string }{
		{"no trailer", `git commit -m "feat: add the module"`, "no Risk trailer"},
		{"no trailer names shared code as item 3", `git commit -m "feat: add the module"`, "that is item 3"},
		{"risk in prose", `git commit -m "feat: add the module" -m "Lowers the risk: none of it."`, "no Risk trailer"},
		{"omits a raised item", `git commit -m "feat: add the module" -m "Risk: none"`, "Risk: item 5 (dependency manifest: go.mod)"},
		{"heredoc omits an item", strings.Replace(heredoc, "%s", "Risk: item 2 (auth)", 1), "item 5"},
		{"declares the item", `git commit -m "feat: add the module" -m "Risk: item 5 (go.mod)"`, ""},
		{"heredoc declares it", strings.Replace(heredoc, "%s", "Risk: item 5 (go.mod)", 1), ""},
		{"message from a file", `git commit -F msg.txt`, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			got := runPreToolUseBash(t, repo, tt.cmd, "bushi-writer")
			if tt.want == "" && got != "" || !strings.Contains(got, tt.want) {
				t.Errorf("reason = %q; want %q", got, tt.want)
			}
		})
	}
}

func TestPostCheckReadsTheTrailerOfAMessageItCouldNotReadBefore(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	msg := filepath.Join(t.TempDir(), "msg.txt")
	if err := os.WriteFile(msg, []byte("feat: add the module\n\nRisk: none\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stage(t, repo, "go.mod", "module x\n")
	cmd := "git commit -F " + msg
	if got := runPreToolUseBash(t, repo, cmd, ""); got != "" {
		t.Fatalf("pre-check denied: %q", got)
	}
	gitIn(t, repo, "commit", "-q", "-F", msg)
	got := runSizeHook(t, map[string]any{"cwd": repo, "agent_type": "bushi-writer", "tool_input": map[string]any{"command": cmd}})
	for _, want := range []string{"bushi ", "item 5 (dependency manifest: go.mod)", "git commit --amend"} {
		if !strings.Contains(got, want) {
			t.Errorf("report lacks %q: %q", want, got)
		}
	}
	stage(t, repo, "a.go", "package x\n")
	if got := runPreToolUseBash(t, repo, cmd, ""); got != "" {
		t.Fatalf("pre-check denied: %q", got)
	}
	gitIn(t, repo, "commit", "-q", "-F", msg)
	if got := runSizeHook(t, map[string]any{"cwd": repo, "agent_type": "bushi-writer", "tool_input": map[string]any{"command": cmd}}); got != "" {
		t.Errorf("a file message with a complete trailer: %q", got)
	}
}

func TestCommitHookChecksTheAmendedCommitsPaths(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	if err := os.MkdirAll(filepath.Join(repo, "migrations"), 0o755); err != nil {
		t.Fatal(err)
	}
	stage(t, repo, "migrations/1.sql", "create table t;\n")
	stage(t, repo, "auth.go", "package x\n")
	gitIn(t, repo, "commit", "-q", "-m", "feat: m", "-m", "Risk: item 1, 2 (x)")
	got := runPreToolUseBash(t, repo, `git commit --amend -m "feat: m" -m "Risk: none"`, "")
	if !strings.Contains(got, "Risk: item 1 (migration: migrations/1.sql)") || !strings.Contains(got, "Risk: item 2 (auth: auth.go)") {
		t.Errorf("amend declaring none over raised paths: %q", got)
	}
}

func TestCommitHookCountsADeletedMigration(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	if err := os.MkdirAll(filepath.Join(repo, "migrations"), 0o755); err != nil {
		t.Fatal(err)
	}
	stage(t, repo, "migrations/1.sql", "create table t;\n")
	gitIn(t, repo, "commit", "-q", "-m", "feat: m", "-m", "Risk: item 1 (migration)")
	gitIn(t, repo, "rm", "-q", "migrations/1.sql")
	if got := runPreToolUseBash(t, repo, `git commit -m "fix: drop m" -m "Risk: none"`, ""); !strings.Contains(got, "item 1") {
		t.Errorf("a deleted migration with Risk: none: %q", got)
	}
}

// newRepo is an empty repository on main, without commits.
func newRepo(t *testing.T) string {
	t.Helper()
	repo := t.TempDir()
	gitIn(t, repo, "init", "-q", "-b", "main")
	return repo
}

func TestCommitHookLetsACommitWithoutAParentGoWithoutARiskTrailer(t *testing.T) {
	repo := newRepo(t)
	stage(t, repo, "README.md", "# demo\n")
	// go.mod raises item 5 on purpose: a commit without a parent is exempt whatever it holds.
	stage(t, repo, "go.mod", "module x\n")
	if got := runPreToolUseBash(t, repo, `git commit -m "chore: initial commit"`, ""); got != "" {
		t.Fatalf("root commit without a trailer denied: %q", got)
	}
	gitIn(t, repo, "commit", "-q", "-m", "chore: initial commit")
	if got := runPreToolUseBash(t, repo, `git commit --amend -m "chore: initial commit"`, ""); got != "" {
		t.Errorf("amend of the root commit without a trailer denied: %q", got)
	}
	stage(t, repo, "a.go", "package x\n")
	if got := runPreToolUseBash(t, repo, `git commit -m "feat: add a"`, ""); !strings.Contains(got, "no Risk trailer") {
		t.Errorf("second commit without a trailer: %q", got)
	}
	gitIn(t, repo, "commit", "-q", "-m", "feat: add a", "-m", "Risk: none")
	if got := runPreToolUseBash(t, repo, `git commit --amend -m "feat: add a"`, ""); !strings.Contains(got, "no Risk trailer") {
		t.Errorf("amend of the second commit without a trailer: %q", got)
	}

	gitIn(t, repo, "checkout", "-q", "--orphan", "fresh")
	if got := runPreToolUseBash(t, repo, `git commit -m "chore: start fresh"`, ""); got != "" {
		t.Errorf("first commit of an orphan branch without a trailer denied: %q", got)
	}
	gitIn(t, repo, "commit", "-q", "-m", "chore: start fresh")
	stage(t, repo, "b.go", "package x\n")
	if got := runPreToolUseBash(t, repo, `git commit -m "feat: add b"`, ""); !strings.Contains(got, "no Risk trailer") {
		t.Errorf("second commit of an orphan branch without a trailer: %q", got)
	}
}

func TestCommitHookKeepsItsOtherChecksOnARootCommit(t *testing.T) {
	repo := newRepo(t)
	stage(t, repo, "conf.go", "package conf\n\nconst id = \""+"AKIA"+"ABCDEFGHIJKLMNOP"+"\"\n")
	got := runPreToolUseBash(t, repo, `git commit -m "initial"`, "")
	for _, want := range []string{"Conventional Commit", "conf.go:3"} {
		if !strings.Contains(got, want) {
			t.Errorf("root commit deny lacks %q: %q", want, got)
		}
	}
	if strings.Contains(got, "Risk trailer") {
		t.Errorf("root commit asked for a trailer: %q", got)
	}
}

// The exemption holds because no range Stop or the verifier bound reads can hold a commit without a
// parent; if the base ever became the empty tree, this fails and the exemption must be revisited.
func TestStopNeverReadsARootCommit(t *testing.T) {
	withBushiConfig(t)
	repo := newRepo(t)
	stage(t, repo, "README.md", "# demo\n")
	gitIn(t, repo, "commit", "-q", "-m", "chore: initial commit")
	// Stop checks only work that changed since its seeded fingerprint, so the risky paths join the root
	// commit after SessionStart.
	runSessionStart(t, map[string]any{"session_id": "s1", "cwd": repo, "source": "startup"})
	if err := os.MkdirAll(filepath.Join(repo, "migrations"), 0o755); err != nil {
		t.Fatal(err)
	}
	stage(t, repo, "auth.go", "package x\n")
	stage(t, repo, "migrations/1.sql", "create table t;\n")
	gitIn(t, repo, "commit", "-q", "--amend", "-m", "chore: initial commit")
	got := runStop(t, map[string]any{"session_id": "s1", "cwd": repo, "last_assistant_message": "Done.", "stop_hook_active": false})
	if got.Decision != "" || got.SystemMessage != "" || got.HookSpecificOutput != nil {
		t.Errorf("Stop read the root commit: %+v", got)
	}
}

func TestPostCheckLetsARootCommitGoWithoutARiskTrailer(t *testing.T) {
	repo := newRepo(t)
	stage(t, repo, "go.mod", "module x\n")
	gitIn(t, repo, "commit", "-q", "-m", "chore: initial commit")
	in := map[string]any{"cwd": repo, "tool_input": map[string]any{"command": "git commit -m x"}}
	if got := runSizeHook(t, in); strings.Contains(got, "Risk") {
		t.Errorf("post-check reports the root commit's trailer: %q", got)
	}
	stage(t, repo, "a.go", "package x\n")
	gitIn(t, repo, "commit", "-q", "-m", "feat: add a")
	if got := runSizeHook(t, in); !strings.Contains(got, "no Risk trailer") {
		t.Errorf("post-check of a second commit without a trailer: %q", got)
	}
}
