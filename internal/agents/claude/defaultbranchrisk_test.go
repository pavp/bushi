package claude

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

const onDefaultBranch = "on the default branch"

// repoOnMain returns a repository with one commit on main and migrations/ ready for staging.
func repoOnMain(t *testing.T) string {
	t.Helper()
	repo := repoOnBranch(t, "main-setup")
	gitIn(t, repo, "switch", "-q", "main")
	gitIn(t, repo, "branch", "-q", "-D", "main-setup")
	if err := os.MkdirAll(filepath.Join(repo, "migrations"), 0o755); err != nil {
		t.Fatal(err)
	}
	return repo
}

func TestCommitHookRefusesItem1Or2WorkOnTheDefaultBranch(t *testing.T) {
	repo := repoOnMain(t)
	stage(t, repo, "auth.go", "package x\n")
	stage(t, repo, "migrations/1.sql", "create table t;\n")
	got := runPreToolUseBash(t, repo, `echo "Risk: item 1 (migration), item 2 (auth)" && git commit -m "feat: login"`, "")
	for _, want := range []string{onDefaultBranch + " main", "item 1 (migration: migrations/1.sql)", "item 2 (auth: auth.go)", "git switch -c", "or leave the commit to the user"} {
		if !strings.Contains(got, want) {
			t.Errorf("declared item 1 and 2 paths on main lack %q: %q", want, got)
		}
	}
	if got := runPreToolUseBash(t, repo, "git commit -F msg.txt", ""); !strings.Contains(got, onDefaultBranch) {
		t.Errorf("risky paths with an unread message on main: %q", got)
	}
	if got := runPreToolUseBash(t, repo, `echo "Risk: item 1, item 2" && git -C `+repo+` commit -m "feat: login"`, ""); !strings.Contains(got, onDefaultBranch) {
		t.Errorf("git -C commit on main: %q", got)
	}
}

func TestCommitHookRefusesADeclaredItem2OnTheDefaultBranch(t *testing.T) {
	repo := repoOnMain(t)
	stage(t, repo, "session.go", "package x\n")
	got := runPreToolUseBash(t, repo, `echo "Risk: item 2 (token check)" && git commit -m "feat: session"`, "")
	if !strings.Contains(got, onDefaultBranch) || !strings.Contains(got, "item 2") {
		t.Errorf("declared item 2 on main: %q", got)
	}
}

func TestCommitHookRefusesRemovingAMigrationOnTheDefaultBranch(t *testing.T) {
	repo := repoOnMain(t)
	stage(t, repo, "migrations/1.sql", "create table t;\n")
	gitIn(t, repo, "switch", "-q", "-c", "feat/m")
	gitIn(t, repo, "commit", "-q", "-m", "feat: m", "-m", "Risk: item 1 (migration)")
	gitIn(t, repo, "switch", "-q", "main")
	gitIn(t, repo, "merge", "-q", "--ff-only", "feat/m")
	gitIn(t, repo, "rm", "-q", "migrations/1.sql")
	if got := runPreToolUseBash(t, repo, `echo "Risk: item 1 (migration)" && git commit -m "chore: drop m"`, ""); !strings.Contains(got, onDefaultBranch) {
		t.Errorf("removing a migration on main: %q", got)
	}
}

func TestCommitHookLetsOtherWorkOnTheDefaultBranchGo(t *testing.T) {
	repo := repoOnMain(t)
	stage(t, repo, "go.mod", "module x\n")
	if got := runPreToolUseBash(t, repo, `echo "Risk: item 5 (go.mod)" && git commit -m "build: module"`, ""); got != "" {
		t.Errorf("item 5 on main denied: %q", got)
	}
	gitIn(t, repo, "commit", "-q", "-m", "build: module", "-m", "Risk: item 5 (go.mod)")
	stage(t, repo, "README.md", "# x\n")
	if got := runPreToolUseBash(t, repo, `echo "Risk: none" && git commit -m "docs: readme"`, ""); got != "" {
		t.Errorf("Risk: none on main denied: %q", got)
	}
}

func TestCommitHookLetsItem1Or2WorkOffTheDefaultBranchGo(t *testing.T) {
	repo := repoOnMain(t)
	gitIn(t, repo, "switch", "-q", "-c", "feat/login")
	stage(t, repo, "auth.go", "package x\n")
	declared := `echo "Risk: item 2 (auth)" && git commit -m "feat: login"`
	if got := runPreToolUseBash(t, repo, declared, ""); got != "" {
		t.Errorf("item 2 on a feature branch denied: %q", got)
	}
	gitIn(t, repo, "switch", "-q", "--detach")
	if got := runPreToolUseBash(t, repo, declared, ""); got != "" {
		t.Errorf("item 2 on a detached HEAD denied: %q", got)
	}
}

func TestCommitHookKeepsTheRootCommitRuleOnAnUnbornDefaultBranch(t *testing.T) {
	repo := newRepo(t)
	stageRiskyRoot(t, repo)
	if got := runPreToolUseBash(t, repo, `echo "Risk: item 1 (migration), item 2 (auth)" && git commit -m "feat: start"`, ""); got != "" {
		t.Errorf("declared risky root commit on unborn main denied: %q", got)
	}
	if got := runPreToolUseBash(t, repo, `git commit -m "feat: start"`, ""); !strings.Contains(got, "no risk declaration") || strings.Contains(got, onDefaultBranch) {
		t.Errorf("undeclared risky root commit on unborn main: %q", got)
	}
}

func TestCommitHookJudgesAnAmendOnTheDefaultBranchByWhatItAdds(t *testing.T) {
	repo := repoOnMain(t)
	stage(t, repo, "auth.go", "package x\n")
	gitIn(t, repo, "commit", "-q", "-m", "feat: login", "-m", "Risk: item 2 (auth)")
	if got := runPreToolUseBash(t, repo, `echo "Risk: item 2 (auth)" && git commit --amend -m "feat: login page"`, ""); got != "" {
		t.Errorf("message-only amend of an item 2 commit on main denied: %q", got)
	}
	stage(t, repo, "migrations/1.sql", "create table t;\n")
	if got := runPreToolUseBash(t, repo, `echo "Risk: item 1, item 2" && git commit --amend -m "feat: login"`, ""); !strings.Contains(got, "item 1 (migration: migrations/1.sql)") {
		t.Errorf("amend adding a migration on main: %q", got)
	}
}

func TestCommitHookOnTheDefaultBranchLetsAMergeConcludeAndRefusesASquash(t *testing.T) {
	repo := repoOnMain(t)
	stage(t, repo, "README.md", "a\n")
	gitIn(t, repo, "commit", "-q", "-m", "docs: a", "-m", "Risk: none")
	gitIn(t, repo, "switch", "-q", "-c", "feat/login")
	stage(t, repo, "auth.go", "package x\n")
	stage(t, repo, "README.md", "b\n")
	gitIn(t, repo, "commit", "-q", "-m", "feat: login", "-m", "Risk: item 2 (auth)")
	gitIn(t, repo, "switch", "-q", "main")
	stage(t, repo, "README.md", "c\n")
	gitIn(t, repo, "commit", "-q", "-m", "docs: c", "-m", "Risk: none")
	out, err := exec.Command("git", "-C", repo, "-c", "user.email=t@e", "-c", "user.name=t", "merge", "-q", "feat/login").CombinedOutput()
	if err == nil {
		t.Fatalf("merge did not conflict: %s", out)
	}
	if _, verr := gitOutput(repo, "rev-parse", "-q", "--verify", "MERGE_HEAD"); verr != nil {
		t.Fatalf("merge left no MERGE_HEAD: %v %s", err, out)
	}
	stage(t, repo, "README.md", "bc\n")
	if got := runPreToolUseBash(t, repo, `echo "Risk: item 2 (auth)" && git commit -m "chore: merge login"`, ""); got != "" {
		t.Errorf("concluding a merge on main denied: %q", got)
	}
	gitIn(t, repo, "merge", "--abort")
	gitIn(t, repo, "merge", "-q", "--squash", "-X", "theirs", "feat/login")
	if got := runPreToolUseBash(t, repo, `echo "Risk: item 2 (auth)" && git commit -m "feat: login"`, ""); !strings.Contains(got, onDefaultBranch) {
		t.Errorf("squash commit on main: %q", got)
	}
}

func TestCommitHookFindsTheDefaultBranchByMasterAndOriginHEAD(t *testing.T) {
	repo := t.TempDir()
	gitIn(t, repo, "init", "-q", "-b", "master")
	gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "a")
	stage(t, repo, "auth.go", "package x\n")
	declared := `echo "Risk: item 2 (auth)" && git commit -m "feat: login"`
	if got := runPreToolUseBash(t, repo, declared, ""); !strings.Contains(got, onDefaultBranch+" master") {
		t.Errorf("item 2 on master: %q", got)
	}
	gitIn(t, repo, "switch", "-q", "-c", "trunk")
	gitIn(t, repo, "update-ref", "refs/remotes/origin/trunk", "HEAD")
	gitIn(t, repo, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/trunk")
	if got := runPreToolUseBash(t, repo, declared, ""); !strings.Contains(got, onDefaultBranch+" trunk") {
		t.Errorf("item 2 on the branch origin/HEAD names: %q", got)
	}
}

func TestPostCheckReportsItem1Or2WorkLandedOnTheDefaultBranch(t *testing.T) {
	repo := repoOnMain(t)
	stage(t, repo, "auth.go", "package x\n")
	gitIn(t, repo, "commit", "-q", "-m", "feat: login", "-m", "Risk: item 2 (auth)")
	in := map[string]any{"cwd": repo, "tool_input": map[string]any{"command": "git ci"}}
	got := runSizeHook(t, in)
	for _, want := range []string{onDefaultBranch + " main", "item 2 (auth: auth.go)", "bushi-verifier"} {
		if !strings.Contains(got, want) {
			t.Errorf("post-check of item 2 landed on main lacks %q: %q", want, got)
		}
	}
	gitIn(t, repo, "switch", "-q", "-c", "feat/x")
	stage(t, repo, "token.go", "package x\n")
	gitIn(t, repo, "commit", "-q", "-m", "feat: token", "-m", "Risk: item 2 (auth)")
	if got := runSizeHook(t, in); strings.Contains(got, onDefaultBranch) {
		t.Errorf("post-check on a feature branch names the default branch: %q", got)
	}
}

func TestPostCheckReportsAnUnreadDeclaredItem2OnTheDefaultBranch(t *testing.T) {
	repo := repoOnMain(t)
	stage(t, repo, "README.md", "# x\n")
	msg := filepath.Join(t.TempDir(), "msg")
	if err := os.WriteFile(msg, []byte("docs: x\n\nRisk: item 2 (auth)\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// An echoed item 2 is refused on main before the commit runs; a Risk line in an unread message is not seen.
	command := `echo "Risk: none" && git commit -F ` + msg
	if got := runPreToolUseBash(t, repo, command, ""); got != "" {
		t.Fatalf("pre-check of an unreadable message: %q", got)
	}
	gitIn(t, repo, "commit", "-q", "-F", msg)
	parent, _ := gitOutput(repo, "rev-parse", "--short", "HEAD^")
	got := runSizeHook(t, map[string]any{"cwd": repo, "tool_input": map[string]any{"command": command}})
	for _, want := range []string{"item 2 (declared in the Risk trailer) work " + onDefaultBranch + " main", parent + " as baseline"} {
		if !strings.Contains(got, want) {
			t.Errorf("post-check of an unread item 2 commit on main lacks %q: %q", want, got)
		}
	}
}

func TestCommitHookRefusesWrappedAndIndirectCommitsOnTheDefaultBranch(t *testing.T) {
	repo := repoOnMain(t)
	stage(t, repo, "migrations/0.sql", "create table t;\n")
	gitIn(t, repo, "switch", "-q", "-c", "feat/m")
	gitIn(t, repo, "commit", "-q", "-m", "feat: m", "-m", "Risk: item 1 (migration)")
	gitIn(t, repo, "switch", "-q", "main")
	gitIn(t, repo, "merge", "-q", "--ff-only", "feat/m")
	if err := os.WriteFile(filepath.Join(repo, "migrations", "0.sql"), []byte("create table u;\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	trailer := ` -m "fix: m"; echo "Risk: item 1 (migration)"`
	for _, command := range []string{
		"git commit -a" + trailer,
		"git commit migrations/0.sql" + trailer,
		"git -C " + repo + " commit -a" + trailer,
		`echo "Risk: item 1 (migration)" && bash -c 'git commit -a -m "fix: m"'`,
	} {
		cwd := repo
		if strings.Contains(command, "-C ") {
			cwd = t.TempDir()
		}
		if got := runPreToolUseBash(t, cwd, command, ""); !strings.Contains(got, "or leave the commit to the user") {
			t.Errorf("%s on main: %q", command, got)
		}
	}
}

func TestCommitHookLetsAMessageOnlyAmendAndAnAmendDeclaringItem2Go(t *testing.T) {
	repo := repoOnMain(t)
	stage(t, repo, "README.md", "a\n")
	gitIn(t, repo, "commit", "-q", "-m", "docs: a", "-m", "Risk: none")
	if got := runPreToolUseBash(t, repo, `echo "Risk: item 2 (auth)" && git commit --amend -m "docs: a"`, ""); got != "" {
		t.Errorf("amend of a plain commit declaring item 2 denied: %q", got)
	}
	stage(t, repo, "auth.go", "package x\n")
	gitIn(t, repo, "commit", "-q", "-m", "feat: login", "-m", "Risk: item 2 (auth)")
	if got := runPreToolUseBash(t, repo, `echo "Risk: item 2 (auth)" && git commit --amend --no-edit`, ""); got != "" {
		t.Errorf("--no-edit amend of an item 2 commit denied: %q", got)
	}
}

func TestCommitHookLetsANoCommitMergeConcludeOnTheDefaultBranch(t *testing.T) {
	repo := repoOnMain(t)
	gitIn(t, repo, "switch", "-q", "-c", "feat/login")
	stage(t, repo, "auth.go", "package x\n")
	gitIn(t, repo, "commit", "-q", "-m", "feat: login", "-m", "Risk: item 2 (auth)")
	gitIn(t, repo, "switch", "-q", "main")
	stage(t, repo, "README.md", "a\n")
	gitIn(t, repo, "commit", "-q", "-m", "docs: a", "-m", "Risk: none")
	gitIn(t, repo, "merge", "-q", "--no-commit", "--no-ff", "feat/login")
	if got := runPreToolUseBash(t, repo, `echo "Risk: item 2 (auth)" && git commit -m "merge: login"`, ""); got != "" {
		t.Errorf("concluding a --no-commit merge on main denied: %q", got)
	}
}

func TestCommitHookTakesEchoedItemsOnADefaultBranchAmendOnlyForWhatItAdds(t *testing.T) {
	repo := repoOnMain(t)
	stage(t, repo, "auth.go", "package x\n")
	gitIn(t, repo, "commit", "-q", "-m", "feat: login", "-m", "Risk: item 2 (auth)")
	for _, command := range []string{
		`echo "Risk: item 2 (auth)" && git commit --amend --no-edit`,
		`git commit --amend -m "feat: login page"; echo "Risk: item 2 (auth)"`,
	} {
		if got := runPreToolUseBash(t, repo, command, ""); got != "" {
			t.Errorf("%s on main denied: %q", command, got)
		}
	}
	chained := `echo "Risk: item 2 (t)" && git commit --amend -m "docs: b" && git commit --allow-empty -m "feat: s"`
	if got := runPreToolUseBash(t, repo, chained, ""); !strings.Contains(got, "item 2 (declared by its echo line)") {
		t.Errorf("a commit after an amend on main declaring item 2: %q", got)
	}
	stage(t, repo, "migrations/1.sql", "create table t;\n")
	got := runPreToolUseBash(t, repo, `echo "Risk: item 1, item 2" && git commit --amend -m "feat: login"`, "")
	if !strings.Contains(got, "item 1 (migration: migrations/1.sql)") || strings.Contains(got, "item 2 (declared") {
		t.Errorf("amend adding a migration on main under echoed item 1 and 2: %q", got)
	}
}

func TestCommitHookLetsAnAmendOnTheDefaultBranchAddUnclassedPathsUnderAnEchoedItem2(t *testing.T) {
	repo := repoOnMain(t)
	stage(t, repo, "session.go", "package x\n")
	// An amend answers only for the paths it adds, as a Risk trailer did before the echo form.
	if got := runPreToolUseBash(t, repo, `echo "Risk: item 2 (token)" && git commit --amend -m "feat: session"`, ""); got != "" {
		t.Errorf("amend adding unclassed paths under echoed item 2 on main denied: %q", got)
	}
}
