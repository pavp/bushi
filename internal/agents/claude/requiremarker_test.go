package claude

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const (
	noDeclaration     = "no risk declaration"
	riskLineInMessage = "message carries a Risk line"
	echoForm          = `echo "Risk: none"`
)

func TestACommitWithoutAnEchoDeclarationIsRefused(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	stage(t, repo, "a.go", "package x\n")
	msg := filepath.Join(t.TempDir(), "msg.txt")
	if err := os.WriteFile(msg, []byte("feat: a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, cmd := range []string{
		`git commit -m "feat: a"`,
		`git commit -m "feat: a" -m "Lowers the risk: none of it."`,
		"git commit -F " + msg,
		"git commit",
		"cat <<EOF\nRisk: none\nEOF\ngit commit -m \"feat: a\"",
	} {
		got := runPreToolUseBash(t, repo, cmd, "bushi-writer")
		if !strings.Contains(got, noDeclaration) || !strings.Contains(got, echoForm) || !strings.Contains(got, "that is item 3") {
			t.Errorf("%s: %q", cmd, got)
		}
	}
	for _, cmd := range []string{
		`echo "Risk: none" && git commit -m "feat: a"`,
		`git commit -m "feat: a" -m "Lowers the risk: none of it."; echo "Risk: none"`,
		`echo "Risk: none" && git commit -F ` + msg,
	} {
		if got := runPreToolUseBash(t, repo, cmd, "bushi-writer"); got != "" {
			t.Errorf("%s: %q", cmd, got)
		}
	}
}

func TestAMessageRiskLineOrRiskTrailerOptionIsRefused(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	stage(t, repo, "a.go", "package x\n")
	heredoc := "echo \"Risk: item 2 (guard)\" && git commit -m \"$(cat <<'EOF'\nfeat: a\n\nRisk: item 2 (guard)\nEOF\n)\""
	for _, cmd := range []string{
		`echo "Risk: none" && git commit -m "feat: a" -m "Risk: none"`,
		`git commit -m "feat: a" -m "Risk: item 2 (guard)"`,
		heredoc,
		`echo "Risk: none" && git commit -m "feat: a" --trailer "Risk: none"`,
		`echo "Risk: none" && git commit -m "feat: a" --trailer="risk: item 2"`,
		`echo "Risk: none" && git commit -m "feat: a" --trailer "Risk=none"`,
		`echo "Risk: none" && git commit -m "feat: a" --trail "Risk: none"`,
	} {
		got := runPreToolUseBash(t, repo, cmd, "")
		if !strings.Contains(got, riskLineInMessage) || !strings.Contains(got, echoForm) || strings.Contains(got, noDeclaration) {
			t.Errorf("%s: %q", cmd, got)
		}
	}
	if got := runPreToolUseBash(t, repo, `echo "Risk: none" && git commit -m "feat: a" --trailer "Signed-off-by: t <t@e>"`, ""); got != "" {
		t.Errorf("another trailer: %q", got)
	}
	root := newRepo(t)
	stage(t, root, "README.md", "# demo\n")
	if got := runPreToolUseBash(t, root, `git commit -m "chore: initial commit" -m "Risk: none"`, ""); !strings.Contains(got, riskLineInMessage) {
		t.Errorf("a root commit with a Risk line: %q", got)
	}
}

func TestACommitConcludingAMergeNeedsNoDeclaration(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	gitIn(t, repo, "switch", "-q", "-c", "side")
	stage(t, repo, "b.go", "package x\n")
	gitIn(t, repo, "commit", "-q", "-m", "feat: b")
	gitIn(t, repo, "switch", "-q", "feat/demo")
	stage(t, repo, "a.go", "package x\n")
	gitIn(t, repo, "commit", "-q", "-m", "feat: a")
	gitIn(t, repo, "merge", "-q", "--no-ff", "--no-commit", "side")
	cmd := `git commit -m "chore: merge side"`
	if got := runPreToolUseBash(t, repo, cmd, ""); got != "" {
		t.Fatalf("merge conclusion: %q", got)
	}
	gitIn(t, repo, "commit", "-q", "-m", "chore: merge side")
	if got := runSizeHook(t, map[string]any{"cwd": repo, "tool_input": map[string]any{"command": cmd}}); strings.Contains(got, "Risk") || strings.Contains(got, "risk declaration") {
		t.Errorf("post-check of a merge conclusion: %q", got)
	}
}

func TestAPostCheckReportsAnUnreadRiskLineOnceWithTheAmendThatRemovesIt(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	msg := filepath.Join(t.TempDir(), "msg.txt")
	if err := os.WriteFile(msg, []byte("feat: add the module\n\nBody.\n\nRisk: none\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stage(t, repo, "go.mod", "module x\n")
	cmd := `echo "Risk: none" && git commit -F ` + msg
	if decision, reason := preBash(t, repo, cmd, "toolu_f", nil); decision != "" {
		t.Fatalf("pre-check denied: %q", reason)
	}
	gitIn(t, repo, "commit", "-q", "-F", msg)
	post := map[string]any{"cwd": repo, "tool_use_id": "toolu_f", "tool_name": "Bash", "tool_input": map[string]any{"command": cmd}}
	got := runSizeHook(t, post)
	amend := `echo "Risk: item 5" && git log -1 --format=%B | grep -iv '^[[:space:]]*risk:' | git commit --amend -F -`
	if !strings.Contains(got, riskLineInMessage) || !strings.Contains(got, amend) {
		t.Fatalf("report: %q", got)
	}
	if again := runSizeHook(t, post); again != "" {
		t.Errorf("reported twice: %q", again)
	}
	if decision, reason := preBash(t, repo, amend, "toolu_a", nil); decision != "" {
		t.Fatalf("the amend the report names is refused: %q", reason)
	}
	run := exec.Command("sh", "-c", amend)
	run.Dir = repo
	if out, err := run.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v %s", amend, err, out)
	}
	if message, _ := gitOutput(repo, "log", "-1", "--format=%B"); strings.Contains(message, "Risk") || !strings.Contains(message, "Body.") {
		t.Errorf("amended message: %q", message)
	}
	if got := runSizeHook(t, map[string]any{"cwd": repo, "tool_use_id": "toolu_a", "tool_name": "Bash", "tool_input": map[string]any{"command": amend}}); got != "" {
		t.Errorf("after the amend: %q", got)
	}
}

func TestAPostCheckReportsACommitThatLandedWithoutADeclaration(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	stage(t, repo, "a.go", "package x\n")
	gitIn(t, repo, "commit", "-q", "-m", "feat: a")
	got := runSizeHook(t, map[string]any{"cwd": repo, "tool_input": map[string]any{"command": "git ci -m x"}})
	if !strings.Contains(got, noDeclaration) || !strings.Contains(got, `echo "Risk: ..." && git commit --amend --no-edit`) {
		t.Errorf("report: %q", got)
	}
}
