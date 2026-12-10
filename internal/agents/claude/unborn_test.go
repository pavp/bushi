package claude

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func stageRiskyRoot(t *testing.T, repo string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(repo, "migrations"), 0o755); err != nil {
		t.Fatal(err)
	}
	stage(t, repo, "auth.go", "package x\n")
	stage(t, repo, "migrations/1.sql", "create table t;\n")
}

func TestCommitHookAsksARootCommitThatRaisesItem1Or2ForItsTrailer(t *testing.T) {
	repo := newRepo(t)
	stageRiskyRoot(t, repo)
	if got := runPreToolUseBash(t, repo, `git commit -m "feat: start"`, ""); !strings.Contains(got, "no risk declaration") {
		t.Errorf("risky root commit without a trailer: %q", got)
	}
	got := runPreToolUseBash(t, repo, `echo "Risk: none" && git commit -m "feat: start"`, "")
	for _, want := range []string{"Risk: item 1 (migration: migrations/1.sql)", "Risk: item 2 (auth: auth.go)"} {
		if !strings.Contains(got, want) {
			t.Errorf("risky root commit with Risk: none lacks %q: %q", want, got)
		}
	}
	declared := `echo "Risk: item 1 (migration), item 2 (auth)" && git commit -m "feat: start"`
	if got := runPreToolUseBash(t, repo, declared, ""); got != "" {
		t.Errorf("risky root commit declaring items 1 and 2 denied: %q", got)
	}
	gitIn(t, repo, "commit", "-q", "-m", "feat: start", "-m", "Risk: item 1 (migration), item 2 (auth)")
	if got := runPreToolUseBash(t, repo, `git commit --amend -m "feat: start"`, ""); !strings.Contains(got, "no risk declaration") {
		t.Errorf("amend of a risky root commit without a trailer: %q", got)
	}

	gitIn(t, repo, "checkout", "-q", "--orphan", "fresh")
	if got := runPreToolUseBash(t, repo, `git commit -m "feat: fresh"`, ""); !strings.Contains(got, "no risk declaration") {
		t.Errorf("risky first commit of an orphan branch without a trailer: %q", got)
	}
}

func TestPostCheckReportsARiskyRootCommitWithoutATrailer(t *testing.T) {
	repo := newRepo(t)
	stageRiskyRoot(t, repo)
	gitIn(t, repo, "commit", "-q", "-m", "feat: start")
	in := map[string]any{"cwd": repo, "tool_input": map[string]any{"command": "git commit -m x"}}
	if got := runSizeHook(t, in); !strings.Contains(got, "no risk declaration") {
		t.Errorf("post-check of a risky root commit without a trailer: %q", got)
	}
}

func TestStopChecksTheRiskLineBeforeTheFirstCommit(t *testing.T) {
	withBushiConfig(t)
	repo := newRepo(t)
	runSessionStart(t, map[string]any{"session_id": "s1", "cwd": repo, "source": "startup"})
	stageRiskyRoot(t, repo)
	stop := func(msg string) hookOutput {
		return runStop(t, map[string]any{"session_id": "s1", "cwd": repo, "last_assistant_message": msg, "stop_hook_active": false})
	}
	got := stop("Done.")
	if got.Decision != "block" || !strings.Contains(got.Reason, "auth: auth.go") || !strings.Contains(got.Reason, "migration: migrations/1.sql") {
		t.Errorf("Stop on an unborn HEAD with auth and migrations staged: %+v", got)
	}
	stage(t, repo, "README.md", "# demo\n")
	if got := stop("Done.\n\nRisk: irreversible data [R1] (migration), security [R2] (auth)"); got.Decision != "" {
		t.Errorf("Stop with a Risk line declaring the items blocked: %+v", got)
	}
}

func TestCommitHookAsksAnAmendThatAddsAuthToAScaffoldRoot(t *testing.T) {
	repo := newRepo(t)
	stage(t, repo, "go.mod", "module x\n")
	gitIn(t, repo, "commit", "-q", "-m", "chore: start")
	if got := runPreToolUseBash(t, repo, `git commit --amend -m "chore: start"`, ""); got != "" {
		t.Errorf("amend of a scaffold root without a trailer denied: %q", got)
	}
	stage(t, repo, "auth.go", "package x\n")
	if got := runPreToolUseBash(t, repo, `git commit --amend -m "chore: start"`, ""); !strings.Contains(got, "no risk declaration") {
		t.Errorf("amend adding auth to a scaffold root without a trailer: %q", got)
	}
}

func TestPostCheckReportsARiskyRootCreatedByTheSameCommand(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "auth.go"), []byte("package x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	command := `git init -q -b main && git add -A && git commit -q -m "feat: start"`
	if got := runPreToolUseBash(t, dir, command, ""); got != "" {
		t.Errorf("pre-check before the repository exists: %q", got)
	}
	gitIn(t, dir, "init", "-q", "-b", "main")
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "feat: start")
	in := map[string]any{"cwd": dir, "tool_input": map[string]any{"command": command}}
	if got := runSizeHook(t, in); !strings.Contains(got, "no risk declaration") {
		t.Errorf("post-check of a risky root made by the same command: %q", got)
	}
}

func TestPostCheckReportsAnUnreadRootMessage(t *testing.T) {
	repo := newRepo(t)
	stage(t, repo, "auth.go", "package x\n")
	msg := filepath.Join(t.TempDir(), "msg")
	if err := os.WriteFile(msg, []byte("feat: start\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	command := `echo "Risk: none" && git commit -F ` + msg
	if got := runPreToolUseBash(t, repo, command, ""); got != "" {
		t.Errorf("pre-check of an unreadable message: %q", got)
	}
	gitIn(t, repo, "commit", "-q", "-F", msg)
	in := map[string]any{"cwd": repo, "tool_input": map[string]any{"command": command}}
	if got := runSizeHook(t, in); !strings.Contains(got, "risk declaration omits") {
		t.Errorf("post-check of a risky root committed with -F: %q", got)
	}
}

func TestPostCheckKnowsACommitThePreCheckLetRunBeforeTheFirstCommit(t *testing.T) {
	commit := func(repo, command string, args ...string) string {
		t.Helper()
		if got := runPreToolUseBash(t, repo, command, ""); got != "" {
			t.Fatalf("pre-check of %q denied: %q", command, got)
		}
		gitIn(t, repo, append([]string{"commit", "-q"}, args...)...)
		return runSizeHook(t, map[string]any{"cwd": repo, "tool_input": map[string]any{"command": command}})
	}

	repo := newRepo(t)
	stage(t, repo, "go.mod", "module x\n")
	if got := commit(repo, `git commit -m "chore: initial commit"`, "-m", "chore: initial commit"); got != "" {
		t.Errorf("post-check of a pre-checked first commit: %q", got)
	}
	// A message unlike the first keeps the orphan commit's sha apart from it.
	gitIn(t, repo, "checkout", "-q", "--orphan", "fresh")
	if got := commit(repo, `git commit -m "chore: fresh start"`, "-m", "chore: fresh start"); got != "" {
		t.Errorf("post-check of a pre-checked first commit of an orphan branch: %q", got)
	}

	repo = newRepo(t)
	stage(t, repo, "auth.go", "package x\n")
	msg := filepath.Join(t.TempDir(), "msg")
	if err := os.WriteFile(msg, []byte("feat: start\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := commit(repo, `echo "Risk: none" && git commit -F `+msg, "-F", msg)
	if !strings.Contains(got, "risk declaration omits") || !strings.Contains(got, "git commit --amend") {
		t.Errorf("post-check of a pre-checked first commit with an unread message lacks the trailer fix: %q", got)
	}
	if strings.Contains(got, "landed without the commit checks") {
		t.Errorf("post-check of a pre-checked first commit with an unread message calls it unchecked: %q", got)
	}

	repo = newRepo(t)
	stage(t, repo, "go.mod", "module x\n")
	gitIn(t, repo, "commit", "-q", "-m", "chore: initial commit")
	in := map[string]any{"cwd": repo, "tool_input": map[string]any{"command": "git commit -m x"}}
	if got := runSizeHook(t, in); !strings.Contains(got, "landed without the commit checks") {
		t.Errorf("post-check of a first commit no pre-check let run: %q", got)
	}
}

func postCheckAfter(t *testing.T, repo, command string) string {
	t.Helper()
	return runSizeHook(t, map[string]any{"cwd": repo, "tool_input": map[string]any{"command": command}})
}

func TestPostCheckKnowsAPreCheckedFirstCommitOnAFeatureBranch(t *testing.T) {
	repo := newRepo(t)
	gitIn(t, repo, "checkout", "-q", "-b", "feat/x")
	stage(t, repo, "README.md", "# demo\n")
	command := `git commit -m "chore: initial commit"`
	if got := runPreToolUseBash(t, repo, command, ""); got != "" {
		t.Fatalf("pre-check of a first commit on a feature branch denied: %q", got)
	}
	gitIn(t, repo, "commit", "-q", "-m", "chore: initial commit")
	if got := postCheckAfter(t, repo, command); got != "" {
		t.Errorf("post-check of a pre-checked first commit on a feature branch: %q", got)
	}
}

func TestPostCheckReportsAFirstCommitAfterThePreCheckWindow(t *testing.T) {
	repo := newRepo(t)
	stage(t, repo, "go.mod", "module x\n")
	command := `git commit -m "chore: initial commit"`
	if got := runPreToolUseBash(t, repo, command, ""); got != "" {
		t.Fatalf("pre-check of a first commit denied: %q", got)
	}
	file, ok := postCheckFile(repo)
	if !ok {
		t.Fatal("no post-check file for the repository")
	}
	st := loadPostCheck(file)
	if st.PreChecked != unbornHead {
		t.Fatalf("pre-check record before the first commit: %+v", st)
	}
	st.At = time.Now().Add(-11 * time.Minute)
	savePostCheck(file, st)
	gitIn(t, repo, "commit", "-q", "-m", "chore: initial commit")
	if got := postCheckAfter(t, repo, command); !strings.Contains(got, "landed without the commit checks") {
		t.Errorf("post-check of a first commit after a stale pre-check: %q", got)
	}
}

func TestPostCheckIgnoresAnUnbornRecordForACommitWithAParent(t *testing.T) {
	repo := newRepo(t)
	stage(t, repo, "go.mod", "module x\n")
	gitIn(t, repo, "commit", "-q", "-m", "chore: initial commit")
	file, ok := postCheckFile(repo)
	if !ok {
		t.Fatal("no post-check file for the repository")
	}
	savePostCheck(file, postCheckState{PreChecked: unbornHead, At: time.Now()})
	stage(t, repo, "README.md", "# demo\n")
	gitIn(t, repo, "commit", "-q", "-m", "docs: readme")
	if got := postCheckAfter(t, repo, "git commit -m x"); !strings.Contains(got, "landed without the commit checks") {
		t.Errorf("post-check of a commit with a parent under an unborn record: %q", got)
	}
}

func TestPostCheckAsksForAmendOnAnAmendOfARootWithAnUnreadMessage(t *testing.T) {
	repo := newRepo(t)
	stage(t, repo, "go.mod", "module x\n")
	gitIn(t, repo, "commit", "-q", "-m", "chore: start")
	stage(t, repo, "auth.go", "package x\n")
	msg := filepath.Join(t.TempDir(), "msg")
	if err := os.WriteFile(msg, []byte("feat: start\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	command := `echo "Risk: none" && git commit --amend -F ` + msg
	if got := runPreToolUseBash(t, repo, command, ""); got != "" {
		t.Fatalf("pre-check of a root amend with an unreadable message denied: %q", got)
	}
	gitIn(t, repo, "commit", "-q", "--amend", "-F", msg)
	got := postCheckAfter(t, repo, command)
	if !strings.Contains(got, "risk declaration omits") || !strings.Contains(got, "git commit --amend") {
		t.Errorf("post-check of a pre-checked root amend with an unread message lacks the trailer fix: %q", got)
	}
	if strings.Contains(got, "landed without") {
		t.Errorf("post-check of a pre-checked root amend calls it unchecked: %q", got)
	}
}

func TestPostCheckReportsAnUncheckedOrphanAfterAPreCheckedFirstCommit(t *testing.T) {
	repo := newRepo(t)
	stage(t, repo, "go.mod", "module x\n")
	command := `git commit -m "chore: initial commit"`
	if got := runPreToolUseBash(t, repo, command, ""); got != "" {
		t.Fatalf("pre-check of a first commit denied: %q", got)
	}
	gitIn(t, repo, "commit", "-q", "-m", "chore: initial commit")
	if got := postCheckAfter(t, repo, command); got != "" {
		t.Fatalf("post-check of a pre-checked first commit: %q", got)
	}
	// A message unlike the first keeps the orphan commit's sha apart from it.
	gitIn(t, repo, "checkout", "-q", "--orphan", "fresh")
	gitIn(t, repo, "commit", "-q", "-m", "chore: fresh start")
	if got := postCheckAfter(t, repo, "git commit -m x"); !strings.Contains(got, "landed without the commit checks") {
		t.Errorf("post-check of an orphan first commit no pre-check let run: %q", got)
	}
}
