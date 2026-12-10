package claude

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// stateRepo is a repository on feat/demo with a linked worktree on feat/wt, the config directory, and the
// absolute git directories of the main checkout and the worktree.
func stateRepo(t *testing.T) (repo, wt, config, common, wtGit string) {
	t.Helper()
	config = withBushiConfig(t)
	repo = repoOnBranch(t, "feat/demo")
	wt = filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/wt", wt)
	common = filepath.Join(repo, ".git")
	if err := os.MkdirAll(filepath.Join(common, "bushi", "evidence"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(common, "bushi", "verifier.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	wtGit, err := gitOutput(wt, "rev-parse", "--absolute-git-dir")
	if err != nil {
		t.Fatal(err)
	}
	return repo, wt, config, common, wtGit
}

func editDecision(t *testing.T, cwd, path string) string {
	t.Helper()
	return hookText(t, PreToolUseEdit, map[string]any{"cwd": cwd, "session_id": "s1", "tool_name": "Edit", "tool_input": map[string]any{"file_path": path}})
}

func bashDecision(t *testing.T, cwd, command string) string {
	t.Helper()
	return hookText(t, PreToolUseBash, map[string]any{"cwd": cwd, "session_id": "s1", "tool_name": "Bash", "tool_input": map[string]any{"command": command}})
}

func wantStateRefusal(t *testing.T, what, out string) {
	t.Helper()
	if !strings.Contains(out, "\"deny\"") || !strings.Contains(out, "is Bushi's state") || !strings.Contains(out, "bushi release") || !strings.Contains(out, "bushi skip plan") {
		t.Errorf("%s: want a refusal naming Bushi's state and the next step; got %s", what, out)
	}
}

func TestAnEditOfBushisStateIsRefused(t *testing.T) {
	repo, wt, config, common, wtGit := stateRepo(t)
	link := filepath.Join(t.TempDir(), "state")
	if err := os.Symlink(filepath.Join(common, "bushi"), link); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, cwd, path string }{
		{"plan gate state from the main checkout", repo, filepath.Join(common, "bushi", "plan-gate.json")},
		{"a relative path", repo, ".git/bushi/verifier.json"},
		{"a new file in a missing directory", repo, filepath.Join(common, "bushi", "zones", "new.json")},
		{"through a symlink", repo, filepath.Join(link, "verifier.json")},
		{"the common directory from a linked worktree", wt, filepath.Join(common, "bushi", "plan-gate.json")},
		{"the worktree's own git directory", wt, filepath.Join(wtGit, "bushi", "commit-check.json")},
		{"the config directory", repo, filepath.Join(config, "bushi", "denials.log")},
	} {
		wantStateRefusal(t, tc.name, editDecision(t, tc.cwd, tc.path))
	}
}

func TestEditsBesideBushisStatePass(t *testing.T) {
	repo, wt, config, common, _ := stateRepo(t)
	for _, tc := range []struct{ name, cwd, path string }{
		{"evidence", repo, filepath.Join(common, "bushi", "evidence", "T1.md")},
		{"evidence from a linked worktree", wt, filepath.Join(common, "bushi", "evidence", "T1.md")},
		{"config.json", repo, filepath.Join(config, "bushi", "config.json")},
		{"a source file", repo, filepath.Join(repo, "a.go")},
		{"a task document", repo, filepath.Join(repo, ".bushi", "tasks", "x.md")},
		{"Claude Code's settings", repo, filepath.Join(config, "settings.json")},
		{"a file outside the repository", repo, filepath.Join(t.TempDir(), "x.json")},
	} {
		if out := editDecision(t, tc.cwd, tc.path); out != "" {
			t.Errorf("%s: refused: %s", tc.name, out)
		}
	}
}

func TestABashWriteToBushisStateIsRefused(t *testing.T) {
	repo, wt, config, common, wtGit := stateRepo(t)
	for _, tc := range []struct{ cwd, command string }{
		{repo, "echo {} > .git/bushi/verifier.json"},
		{repo, "echo {} >> .git/bushi/verifier.json"},
		{repo, "echo {} &>.git/bushi/verifier.json"},
		{repo, "rm -f .git/bushi/plan-gate.json"},
		{repo, "git status && rm -f .git/bushi/plan-gate.json"},
		{repo, "cd .git && rm -rf bushi"},
		{repo, "env -C .git/bushi rm plan-gate.json"},
		{repo, "bash -c 'rm .git/bushi/plan-gate.json'"},
		{repo, "mv .git/bushi/verifier.json old.json"},
		{repo, "cp new.json .git/bushi/verifier.json"},
		{repo, "cp new.json .git/bushi/"},
		{repo, "cp -t .git/bushi new.json"},
		{repo, "jq . new.json | tee .git/bushi/verifier.json"},
		{repo, "sed -i '' 's/a/b/' .git/bushi/verifier.json"},
		{repo, "sed -i.bak -e s/a/b/ .git/bushi/verifier.json"},
		{repo, "truncate -s 0 .git/bushi/verifier.json"},
		{repo, "/bin/rm " + filepath.Join(common, "bushi", "verifier.json")},
		{repo, "rm " + filepath.Join(config, "bushi", "denials.log")},
		{wt, "rm " + filepath.Join(common, "bushi", "plan-gate.json")},
		{wt, "echo {} > " + filepath.Join(wtGit, "bushi", "commit-check.json")},
		{repo, "echo x 1>>.git/bushi/v"},
		{repo, "echo x>.git/bushi/v"},
		{repo, "echo x > .git/bushi/evidence/../v"},
		{repo, "mv .git/bushi/verifier.json /tmp/v"},
		{repo, "cp -t .git/bushi a.go"},
		{repo, "/bin/rm .git/bushi/verifier.json"},
	} {
		wantStateRefusal(t, tc.command, bashDecision(t, tc.cwd, tc.command))
	}
}

func TestBashCommandsThatDoNotWriteBushisStatePass(t *testing.T) {
	repo, _, config, common, _ := stateRepo(t)
	stage(t, repo, "a.txt", "a\n")
	scratch := filepath.Join(t.TempDir(), "x")
	for _, command := range []string{
		`echo "a > .git/bushi/x"`,
		"echo x > .git/bushi-other",
		"sed -n p .git/bushi/verifier.json > " + scratch,
		"echo x >&2",
		"cat .git/bushi/plan-gate.json",
		"rg passed .git/bushi",
		"jq . .git/bushi/verifier.json > verifier-copy.json",
		"cp .git/bushi/verifier.json saved.json",
		"sed -n 1p .git/bushi/verifier.json",
		"cat .git/bushi/verifier.json 2>&1 | tee out.log",
		`echo "Risk: none" && git commit -m "fix: stop writing .git/bushi/plan-gate.json"`,
		"bushi release",
		"bushi task status > status.txt",
		"cp report.md .git/bushi/evidence/T1.md",
		"rm -rf .git/bushi/evidence",
		"echo {} > " + filepath.Join(config, "bushi", "config.json"),
		`rm "$STATE"/plan-gate.json`,
		"rm $(git rev-parse --git-dir)/bushi/plan-gate.json",
		"sed -i '' 's/a/b/' a.txt",
	} {
		if out := bashDecision(t, repo, command); out != "" {
			t.Errorf("%s: refused: %s", command, out)
		}
	}
	if _, err := os.Stat(filepath.Join(common, "bushi", "verifier.json")); err != nil {
		t.Fatal(err)
	}
}

// The commit hook runs on every Bash call, so a bare write reaches it and a plain command stays silent.
func TestABareStateWriteIsRefusedAndAPlainCommandIsSilent(t *testing.T) {
	repo, _, _, _, _ := stateRepo(t)
	for _, command := range []string{"rm -f .git/bushi/plan-gate.json", "echo {} > .git/bushi/verifier.json"} {
		wantStateRefusal(t, command, bashDecision(t, repo, command))
	}
	scratch := filepath.Join(t.TempDir(), "x")
	for _, command := range []string{"ls", "go test ./...", "echo hi > " + scratch, "npm run build"} {
		if out := bashDecision(t, repo, command); out != "" {
			t.Errorf("%s: %s", command, out)
		}
	}
}

func TestACommitWithARedirectStillHasItsMessageChecked(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/demo")
	stage(t, repo, "a.txt", "a\n")
	if out := bashDecision(t, repo, `echo "Risk: none" && git commit -m "Update stuff" > commit.log 2>&1`); !strings.Contains(out, "Conventional Commit") {
		t.Errorf("a redirected commit lost its subject check: %s", out)
	}
	if out := bashDecision(t, repo, `echo "Risk: none" && git commit -m "feat: add a" > commit.log 2>&1`); out != "" {
		t.Errorf("a redirected valid commit was refused: %s", out)
	}
}
