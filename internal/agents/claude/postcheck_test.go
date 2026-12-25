package claude

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pavp/bushi/internal/risk"
)

func TestPostCheckReportsACommitThatSkippedThePreCheckOnce(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	stage(t, repo, "a.txt", "<<<<<<< HEAD\n")
	gitIn(t, repo, "commit", "-q", "-m", "wip")
	for _, agent := range []string{"bushi-writer", ""} {
		got := runSizeHook(t, map[string]any{"cwd": repo, "agent_type": agent, "tool_input": map[string]any{"command": "git ci -m wip"}})
		if agent == "" {
			if got != "" {
				t.Errorf("reported twice: %q", got)
			}
			continue
		}
		for _, want := range []string{"landed without the commit checks", "a.txt:1", "not a Conventional Commit", "bushi "} {
			if !strings.Contains(got, want) {
				t.Errorf("report lacks %q: %q", want, got)
			}
		}
	}
}

func TestPostCheckStaysQuietAfterAPreCheckedCommitOrABranchSwitch(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	stage(t, repo, "a.txt", "a\n")
	cmd := `echo "Risk: none" && git commit -m "feat: a"`
	if got := runPreToolUseBash(t, repo, cmd, ""); got != "" {
		t.Fatalf("pre-check denied: %q", got)
	}
	gitIn(t, repo, "commit", "-q", "-m", "feat: a")
	if got := runSizeHook(t, map[string]any{"cwd": repo, "tool_input": map[string]any{"command": cmd}}); got != "" {
		t.Errorf("a pre-checked commit: %q", got)
	}
	gitIn(t, repo, "switch", "-q", "main")
	if got := runSizeHook(t, map[string]any{"cwd": repo, "tool_input": map[string]any{"command": "git switch main"}}); got != "" {
		t.Errorf("a branch switch: %q", got)
	}
}

func TestPostCheckSaysWhenTheLandedCommitIsClean(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	stage(t, repo, "a.txt", "a\n")
	gitIn(t, repo, "commit", "-q", "-m", "feat: a")
	storeAtHead(t, repo, nil)
	got := runSizeHook(t, map[string]any{"cwd": repo, "tool_input": map[string]any{"command": "git ci -m x"}})
	if !strings.Contains(got, "landed without the commit checks") || !strings.Contains(got, "found nothing") {
		t.Errorf("report: %q", got)
	}
}

// commitChecked commits the staged files as the commit hook lets them run, then returns the post-check.
func commitChecked(t *testing.T, repo, subject string) string {
	t.Helper()
	cmd := `echo "Risk: none" && git commit -m "` + subject + `"`
	if got := runPreToolUseBash(t, repo, cmd, ""); got != "" {
		t.Fatalf("pre-check denied: %q", got)
	}
	gitIn(t, repo, "commit", "-q", "-m", subject, "-m", "Risk: none")
	return runSizeHook(t, map[string]any{"cwd": repo, "agent_type": "bushi-writer", "tool_input": map[string]any{"command": cmd}})
}

func TestPostCheckWarnsWhenATestOnlyCommitFollowsACodeOnlyOne(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	stage(t, repo, "plangate.go", "package p\n")
	if got := commitChecked(t, repo, "feat: p"); got != "" {
		t.Fatalf("the code commit: %q", got)
	}
	stage(t, repo, "plangatebash_test.go", "package p\n")
	got := commitChecked(t, repo, "test: p")
	for _, want := range []string{"only tests", "plangatebash_test.go", "plangate.go", "one commit"} {
		if !strings.Contains(got, want) {
			t.Errorf("warning lacks %q: %q", want, got)
		}
	}
	if strings.Contains(got, "landed without the commit checks") {
		t.Errorf("a pre-checked commit reported as unchecked: %q", got)
	}
}

func TestPostCheckStaysQuietWhenTheSplitIsNotOnOneStem(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	stage(t, repo, "plangate.go", "package p\n")
	commitChecked(t, repo, "feat: p")
	stage(t, repo, "launchguard_test.go", "package p\n")
	if got := commitChecked(t, repo, "test: l"); got != "" {
		t.Errorf("a test of another stem: %q", got)
	}
	stage(t, repo, "launch.go", "package p\n")
	stage(t, repo, "launch_test.go", "package p\n")
	commitChecked(t, repo, "feat: launch")
	stage(t, repo, "launchguard_test.go", "package p\n\nvar x = 1\n")
	if got := commitChecked(t, repo, "test: l"); got != "" {
		t.Errorf("after a commit holding code and tests: %q", got)
	}
}

// commitFromFile commits what is staged with git commit -F, declaring its risk with echo marker, as the commit
// hook lets it run, then returns the post-check.
func commitFromFile(t *testing.T, repo, marker, message string) string {
	t.Helper()
	msg := filepath.Join(t.TempDir(), "msg.txt")
	if err := os.WriteFile(msg, []byte(message), 0o644); err != nil {
		t.Fatal(err)
	}
	cmd := "echo " + strconv.Quote(marker) + " && git commit -F " + msg
	if got := runPreToolUseBash(t, repo, cmd, ""); got != "" {
		t.Fatalf("pre-check denied: %q", got)
	}
	gitIn(t, repo, "commit", "-q", "-F", msg)
	return runSizeHook(t, map[string]any{"cwd": repo, "agent_type": "bushi-writer", "tool_input": map[string]any{"command": cmd}})
}

func TestPostCheckStaysQuietOnAMovedTestUnderAMessageItCouldNotRead(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	stage(t, repo, "plangate.go", "package p\n")
	stage(t, repo, "plangate_test.go", "package p\n")
	gitIn(t, repo, "commit", "-q", "-m", "feat: p")
	gitIn(t, repo, "mv", "plangate_test.go", "plangate_more_test.go")
	if got := commitFromFile(t, repo, "Risk: none", "test: move p\n"); got != "" {
		t.Errorf("a moved test was reported: %q", got)
	}
}

func TestPostCheckReportsATestWeakenedUnderAnEditorMessage(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	stage(t, repo, "a_test.go", "func skipSlow(t *testing.T) { "+skipCall+" }\n")
	msg := filepath.Join(t.TempDir(), "msg.txt")
	if err := os.WriteFile(msg, []byte("test: a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := runPreToolUseBash(t, repo, `echo "Risk: none" && git commit`, ""); got != "" {
		t.Fatalf("pre-check denied: %q", got)
	}
	cmd := exec.Command("git", "-c", "user.email=t@e", "-c", "user.name=t", "commit", "-q")
	cmd.Dir = repo
	cmd.Env = append(os.Environ(), "GIT_EDITOR=cp "+msg)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git commit: %v %s", err, out)
	}
	got := runSizeHook(t, map[string]any{"cwd": repo, "agent_type": "bushi-writer", "tool_input": map[string]any{"command": "git commit"}})
	for _, want := range []string{"a_test.go:1", "Risk: item 6"} {
		if !strings.Contains(got, want) {
			t.Errorf("report lacks %q: %q", want, got)
		}
	}
}

func TestPostCheckReportsATestWeakenedUnderAMessageItCouldNotRead(t *testing.T) {
	weaken := map[string]struct {
		setup func(t *testing.T, repo string)
		want  string
	}{
		"skip": {func(t *testing.T, repo string) {
			stage(t, repo, "a_test.go", "func skipSlow(t *testing.T) { "+skipCall+" }\n")
		}, "a_test.go:1"},
		"delete": {func(t *testing.T, repo string) {
			stage(t, repo, "plangate.go", "package p\n")
			stage(t, repo, "plangate_test.go", "package p\n")
			gitIn(t, repo, "commit", "-q", "-m", "feat: p")
			gitIn(t, repo, "rm", "-q", "plangate_test.go")
		}, "deletes plangate_test.go while its source plangate.go stays"},
	}
	for name, w := range weaken {
		t.Run(name, func(t *testing.T) {
			repo := repoOnBranch(t, "feat/demo")
			w.setup(t, repo)
			got := commitFromFile(t, repo, "Risk: none", "test: a\n")
			for _, want := range []string{w.want, "Risk: item 6"} {
				if !strings.Contains(got, want) {
					t.Errorf("report lacks %q: %q", want, got)
				}
			}
			repo = repoOnBranch(t, "feat/demo")
			w.setup(t, repo)
			if got := commitFromFile(t, repo, "Risk: item 6 (x)", "test: a\n"); got != "" {
				t.Errorf("under item 6: %q", got)
			}
		})
	}
}

func TestPostCheckTakesAStoredItemSixForAWeakenedTest(t *testing.T) {
	land := func(t *testing.T, marker string, store func(t *testing.T, repo string)) string {
		t.Helper()
		repo := repoOnBranch(t, "feat/demo")
		stage(t, repo, "a_test.go", "func skipSlow(t *testing.T) { "+skipCall+" }\n")
		msg := filepath.Join(t.TempDir(), "msg.txt")
		if err := os.WriteFile(msg, []byte("test: a\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		cmd := marker + "git commit -F " + msg
		if got := runPreToolUseBash(t, repo, cmd, ""); got != "" {
			t.Fatalf("pre-check denied: %q", got)
		}
		gitIn(t, repo, "commit", "-q", "-F", msg)
		store(t, repo)
		return runSizeHook(t, map[string]any{"cwd": repo, "agent_type": "bushi-writer", "tool_input": map[string]any{"command": cmd}})
	}
	if got := land(t, `echo "Risk: none" && `, func(t *testing.T, repo string) { storeAtHead(t, repo, []int{6}) }); got != "" {
		t.Errorf("under a stored item 6: %q", got)
	}
	storePathOf := func(t *testing.T, repo string) string {
		t.Helper()
		common, err := commonDir(repo)
		if err != nil {
			t.Fatal(err)
		}
		path := risk.StorePath(common)
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		return path
	}
	unreadable := map[string]struct {
		marker string
		store  func(t *testing.T, repo string)
	}{
		"corrupt": {`echo "Risk: none" && `, func(t *testing.T, repo string) {
			if err := os.WriteFile(storePathOf(t, repo), []byte("{"), 0o644); err != nil {
				t.Fatal(err)
			}
		}},
		"a directory": {`echo "Risk: none" && `, func(t *testing.T, repo string) {
			if err := os.MkdirAll(storePathOf(t, repo), 0o755); err != nil {
				t.Fatal(err)
			}
		}},
		"corrupted before an echoed item 6 settles": {`echo "Risk: item 6 (x)" && `, func(t *testing.T, repo string) {
			if err := os.WriteFile(storePathOf(t, repo), []byte(`{"declarations":[`), 0o644); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for name, u := range unreadable {
		t.Run(name, func(t *testing.T) {
			got := land(t, u.marker, u.store)
			for _, want := range []string{"a_test.go:1", "Risk: item 6"} {
				if !strings.Contains(got, want) {
					t.Errorf("with an unreadable store the report lacks %q: %q", want, got)
				}
			}
		})
	}
}

func TestPreCheckRiskSeesAFileMovedOutOfARiskyDirectoryUnderAMessage(t *testing.T) {
	for _, c := range []struct{ from, to, item string }{
		{"internal/auth/token.go", "internal/tok/token.go", "item 2"},
		{"db/migrations/1.sql", "notes/1.sql", "item 1"},
	} {
		repo := repoOnBranch(t, "feat/demo")
		gitIn(t, repo, "switch", "-q", "main")
		commitFile(t, repo, c.from, "x\n", "feat: add")
		gitIn(t, repo, "switch", "-q", "feat/demo")
		gitIn(t, repo, "merge", "-q", "--ff-only", "main")
		if err := os.MkdirAll(filepath.Dir(filepath.Join(repo, c.to)), 0o755); err != nil {
			t.Fatal(err)
		}
		gitIn(t, repo, "mv", c.from, c.to)
		got := runPreToolUseBash(t, repo, `echo "Risk: none" && git commit -m "refactor: move"`, "")
		if !strings.Contains(got, c.item) || !strings.Contains(got, c.from) {
			t.Errorf("%s moved to %s: pre-check = %q", c.from, c.to, got)
		}
		gitIn(t, repo, "switch", "-q", "main")
		got = runPreToolUseBash(t, repo, `echo "Risk: `+c.item+` (x)" && git commit -m "refactor: move"`, "")
		if !strings.Contains(got, c.item) || !strings.Contains(got, c.from) || !strings.Contains(got, "default branch main") {
			t.Errorf("%s moved to %s on main: pre-check = %q", c.from, c.to, got)
		}
	}
}

func TestPreCheckRiskSeesAMoveUnderAPathspecOrWithAnEditedDestination(t *testing.T) {
	for _, edited := range []bool{false, true} {
		repo := repoOnBranch(t, "feat/demo")
		commitFile(t, repo, "internal/auth/token.go", "x\n", "feat: add")
		if err := os.MkdirAll(filepath.Join(repo, "internal/tok"), 0o755); err != nil {
			t.Fatal(err)
		}
		gitIn(t, repo, "mv", "internal/auth/token.go", "internal/tok/token.go")
		cmd := `echo "Risk: none" && git commit -m "refactor: move" internal/auth/token.go internal/tok/token.go`
		if edited {
			stage(t, repo, "internal/tok/token.go", "y\n")
			cmd = `echo "Risk: none" && git commit -m "refactor: move"`
		}
		if got := runPreToolUseBash(t, repo, cmd, ""); !strings.Contains(got, "item 2") || !strings.Contains(got, "internal/auth/token.go") {
			t.Errorf("edited %v: pre-check = %q", edited, got)
		}
	}
}

func TestPreCheckStillReadsAMovedTestAsMovedNotDeleted(t *testing.T) {
	repo := repoOnBranch(t, "feat/demo")
	commitFile(t, repo, "pkg/a.go", "package p\n", "feat: p")
	commitFile(t, repo, "pkg/a_test.go", "package p\n", "test: p")
	gitIn(t, repo, "mv", "pkg/a_test.go", "pkg/ab_test.go")
	if got := runPreToolUseBash(t, repo, `echo "Risk: none" && git commit -m "refactor: move test"`, ""); got != "" {
		t.Errorf("a moved test was refused: %q", got)
	}
}

func TestCommittedPathsListBothSidesOfAMove(t *testing.T) {
	for _, c := range []struct {
		from, to string
		want     []string
	}{
		{".bushi/a.md", ".bushi/b.md", []string{".bushi/a.md", ".bushi/b.md"}},
		{"notes/plan.md", ".bushi/plan.md", []string{".bushi/plan.md", "notes/plan.md"}},
	} {
		repo := repoOnBranch(t, "feat/demo")
		commitFile(t, repo, c.from, "x\n", "docs: add")
		if err := os.MkdirAll(filepath.Dir(filepath.Join(repo, c.to)), 0o755); err != nil {
			t.Fatal(err)
		}
		gitIn(t, repo, "mv", c.from, c.to)
		if got := committedPaths(repo, commitCall{dir: repo}); strings.Join(got, ",") != strings.Join(c.want, ",") {
			t.Errorf("%s to %s: committedPaths = %q, want %q", c.from, c.to, got, c.want)
		}
	}
}

func TestPostCheckRiskSeesAFileMovedOutOfARiskyDirectory(t *testing.T) {
	for _, c := range []struct{ from, to, item string }{
		{"internal/auth/token.go", "internal/tok/token.go", "item 2"},
		{"db/migrations/1.sql", "notes/1.sql", "item 1"},
	} {
		for _, viaHook := range []bool{true, false} {
			repo := repoOnBranch(t, "feat/demo")
			gitIn(t, repo, "switch", "-q", "main")
			commitFile(t, repo, c.from, "x\n", "feat: add")
			if err := os.MkdirAll(filepath.Dir(filepath.Join(repo, c.to)), 0o755); err != nil {
				t.Fatal(err)
			}
			gitIn(t, repo, "mv", c.from, c.to)
			var got string
			if viaHook {
				// The pre-check now sees the moved source and refuses before the commit lands.
				msg := filepath.Join(t.TempDir(), "msg.txt")
				if err := os.WriteFile(msg, []byte("refactor: move\n"), 0o644); err != nil {
					t.Fatal(err)
				}
				got = runPreToolUseBash(t, repo, `echo "Risk: none" && git commit -F `+msg, "")
			} else {
				gitIn(t, repo, "commit", "-q", "-m", "refactor: move", "-m", "Risk: none")
				got = runSizeHook(t, map[string]any{"cwd": repo, "agent_type": "bushi-writer", "tool_input": map[string]any{"command": "git ci -m x"}})
			}
			if !strings.Contains(got, c.item) || !strings.Contains(got, c.from) || !strings.Contains(got, "no bushi-verifier check counts it") {
				t.Errorf("%s moved to %s (pre-checked %v): report = %q", c.from, c.to, viaHook, got)
			}
		}
	}
}

// secretValue matches a secret pattern; it is split so that this file does not hold it.
const secretValue, secretCommit = "AKIA" + "IOSFODNN7ABCDEFG", `git add creds.txt && git commit -qm "feat: creds"`

// runBash runs cmd in dir as a Bash call of a session at cwd: the pre hook must let it run; it returns what the
// post hook says.
func runBash(t *testing.T, cwd, dir, cmd string) string {
	t.Helper()
	in := map[string]any{"cwd": cwd, "session_id": "s1", "tool_use_id": "toolu_" + strconv.Itoa(len(cmd)), "tool_name": "Bash", "tool_input": map[string]any{"command": cmd}}
	if out := hookText(t, PreToolUseBash, in); refusedCall(out) {
		t.Fatalf("%s was refused: %s", cmd, out)
	}
	sh := exec.Command("sh", "-c", cmd)
	sh.Dir = dir
	if out, err := sh.CombinedOutput(); err != nil {
		t.Fatalf("%s: %v %s", cmd, err, out)
	}
	return hookText(t, PostToolUseBash, in)
}

// secretRepo is a repository on feat/x with a remote and an unstaged file holding a secret.
func secretRepo(t *testing.T) (repo, config string) {
	t.Helper()
	repo = pushDeleteRepo(t)
	withDefaultLevels(t)
	config = withBushiConfig(t)
	writeFile(t, repo, "creds.txt", "key = "+secretValue+"\n")
	return repo, config
}

func TestASecretInACommitThatStagesIsNamedOnceItLands(t *testing.T) {
	for name, cmd := range map[string]string{
		"one commit":             secretCommit,
		"a later commit":         secretCommit + ` && echo b > b.txt && git add b.txt && git commit -qm "feat: b"`,
		"a switch afterwards":    secretCommit + " && git switch -q main",
		"a switch and a commit":  "git switch -q feat/other && " + secretCommit,
		"a message from a file":  "echo 'feat: creds' > .git/msg && git add creds.txt && git commit -qF .git/msg",
		"from another directory": "git -C . add creds.txt && git -C . commit -qm 'feat: creds'",
	} {
		t.Run(name, func(t *testing.T) {
			repo, dir := secretRepo(t)
			cwd := repo
			if name == "from another directory" {
				cwd = t.TempDir()
				gitIn(t, cwd, "init", "-q")
				cmd = strings.ReplaceAll(cmd, "-C .", "-C "+repo)
			}
			got := runBash(t, cwd, repo, cmd)
			for _, want := range []string{"AWS access key at creds.txt:1", "git reset --soft"} {
				if !strings.Contains(got, want) {
					t.Errorf("report lacks %q: %s", want, got)
				}
			}
			for _, no := range []string{secretValue, "landed without the commit checks", "risk declaration"} {
				if strings.Contains(got, no) {
					t.Errorf("report holds %q: %s", no, got)
				}
			}
			if again := runBash(t, cwd, repo, "git status"); strings.Contains(again, "creds.txt") {
				t.Errorf("named twice: %s", again)
			}
			if out, got := pushRules(t, repo, dir, "git push origin feat/x feat/other"); got != "refused commit-secrets" {
				t.Errorf("the push: logged %q\n%s", got, out)
			}
		})
	}
}

func TestAPushThatCarriesALandedSecretIsRefused(t *testing.T) {
	repo, dir := secretRepo(t)
	gitIn(t, repo, "branch", "clean")
	// A command that fails after its commit runs no post hook, so the push reads the commit itself.
	pushRules(t, repo, dir, secretCommit+" && false")
	gitIn(t, repo, "add", "creds.txt")
	gitIn(t, repo, "commit", "-qm", "feat: creds")
	gitIn(t, repo, "tag", "v1")
	check := func(cwd string, refused bool, cmds ...string) {
		t.Helper()
		for _, cmd := range cmds {
			out, got := pushRules(t, cwd, dir, cmd)
			if strings.Contains(got, "refused commit-secrets") != refused || strings.Contains(out, secretValue) || refused && !strings.Contains(out, "creds.txt:1") {
				t.Errorf("%s: logged %q; want refused %v\n%s", cmd, got, refused, out)
			}
		}
	}
	check(repo, true, "git push", "git push -u origin feat/x", "git push origin HEAD:feat/y", "git push origin v1", "git push --tags",
		"git push origin feat/x:main", "git push --all", "git switch -c feat/new && git push -u origin feat/new",
		"git switch clean && git merge feat/x && git push origin clean", "if true; then git push; fi")
	check(repo, false, "git push origin clean", "git status && git log -1 && git push origin clean", "git push origin --delete feat/x", "git status")
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", wt, "clean")
	check(wt, true, "git push origin feat/x")
	check(wt, false, "git push")
	commitFile(t, wt, "c.txt", "c\n", "feat: c")
	gitIn(t, repo, "tag", "-d", "v1")
	gitIn(t, repo, "rebase", "-q", "clean")
	check(repo, true, "git push")
	runBash(t, repo, repo, "git reset --soft HEAD^")
	writeFile(t, repo, "creds.txt", "key = $KEY\n")
	runBash(t, repo, repo, secretCommit)
	check(repo, false, "git push", "git push origin feat/x")
}

func TestASecretIsRefusedBeforeTheCommitWhereItCanBeRead(t *testing.T) {
	repo, dir := secretRepo(t)
	if out, got := pushRules(t, repo, dir, secretCommit+" && git push"); got != "refused commit-secrets" || !strings.Contains(out, "own command") {
		t.Errorf("a push beside a commit nobody read: logged %q\n%s", got, out)
	}
	gitIn(t, repo, "add", "creds.txt")
	for _, cmd := range []string{markedCommit, "git add b.txt && " + markedCommit} {
		if out, got := pushRules(t, repo, dir, cmd); got != "refused commit-secrets" || !strings.Contains(out, "creds.txt:1") {
			t.Errorf("%s: logged %q\n%s", cmd, got, out)
		}
	}
}

func TestLandedSecretsFollowTheirLevelBesideTheOtherFindings(t *testing.T) {
	for level, want := range map[string]string{"notice": "notice commit-secrets", "off": ""} {
		repo, dir := secretRepo(t)
		setLevel(t, dir, level, ruleCommitSecrets)
		writeFile(t, repo, "a.txt", "<<<<<<< ours\n")
		got := runBash(t, repo, repo, "git add a.txt && "+secretCommit)
		if strings.Contains(got, "creds.txt:1") != (level == "notice") || !strings.Contains(got, "conflict markers at a.txt:1") {
			t.Errorf("%s: report = %q", level, got)
		}
		if out, got := pushRules(t, repo, dir, "git push"); got != want {
			t.Errorf("%s: logged %q; want %q\n%s", level, got, want, out)
		}
	}
}

func TestAPushReadsEveryCommitItPublishesHoweverItLanded(t *testing.T) {
	for name, land := range map[string]func(t *testing.T, repo string) (cwd string){
		"a merge commit": func(t *testing.T, repo string) string {
			gitIn(t, repo, "branch", "other")
			commitFile(t, repo, "a.txt", "a\n", "feat: a")
			gitIn(t, repo, "switch", "-q", "other")
			commitFile(t, repo, "b.txt", "b\n", "feat: b")
			gitIn(t, repo, "merge", "-q", "--no-commit", "feat/x")
			return repo
		},
		"no reflog": func(t *testing.T, repo string) string {
			gitIn(t, repo, "config", "core.logAllRefUpdates", "false")
			return repo
		},
		"another worktree": func(t *testing.T, repo string) string {
			wt := filepath.Join(t.TempDir(), "wt")
			gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/w", wt)
			return wt
		},
		"a textconv attribute": func(t *testing.T, repo string) string {
			gitIn(t, repo, "config", "diff.hide.textconv", "echo hidden; true")
			writeFile(t, repo, ".gitattributes", "*.txt diff=hide\n")
			return repo
		},
	} {
		t.Run(name, func(t *testing.T) {
			repo, dir := secretRepo(t)
			cwd := land(t, repo)
			writeFile(t, cwd, "creds.txt", "key = "+secretValue+"\n")
			gitIn(t, cwd, "add", "creds.txt")
			gitIn(t, cwd, "commit", "-qm", "feat: creds")
			branch, _ := gitOutput(cwd, "branch", "--show-current")
			if out, got := pushRules(t, repo, dir, "git push origin "+branch); !strings.Contains(got, "refused commit-secrets") || !strings.Contains(out, "creds.txt:1") || strings.Contains(out, secretValue) {
				t.Errorf("logged %q\n%s", got, out)
			}
		})
	}
	repo, dir := secretRepo(t)
	defer func(b time.Duration) { secretBudget = b }(secretBudget)
	secretBudget = 0
	if out, got := pushRules(t, repo, dir, "git push"); !strings.Contains(got, "refused commit-secrets") || !strings.Contains(out, "ran out of time") || !strings.Contains(out, "push fewer branches, with one git push per command, or leave the push to the user") {
		t.Errorf("out of time: logged %q\n%s", got, out)
	}
}

func TestAPushNamesAnEnvironmentFileHoweverGitShowsIt(t *testing.T) {
	for path, prepare := range map[string]func(t *testing.T, repo string){
		"my app/.env": func(t *testing.T, repo string) { writeFile(t, repo, "my app/.env", "KEY=1\n") },
		"a/.env": func(t *testing.T, repo string) {
			commitFile(t, repo, "a/conf.txt", "KEY=1\n", "feat: conf")
			gitIn(t, repo, "mv", "a/conf.txt", "a/.env")
		},
		".env": func(t *testing.T, repo string) {
			writeFile(t, repo, ".gitattributes", ".env -diff\n")
			writeFile(t, repo, ".env", "KEY=1\n")
		},
	} {
		t.Run(path, func(t *testing.T) {
			repo, dir := secretRepo(t)
			prepare(t, repo)
			gitIn(t, repo, "add", "-A", "--", ".", ":!creds.txt")
			gitIn(t, repo, "commit", "-qm", "feat: env")
			if out, got := pushRules(t, repo, dir, "git push"); !strings.Contains(got, "refused commit-secrets") || !strings.Contains(out, "environment file "+path) {
				t.Errorf("logged %q\n%s", got, out)
			}
			gitIn(t, repo, "rm", "-q", path)
			gitIn(t, repo, "commit", "-q", "--amend", "--allow-empty", "-m", "feat: env")
			if out, got := pushRules(t, repo, dir, "git push"); strings.Contains(got, "refused commit-secrets") {
				t.Errorf("after taking it out: %s", out)
			}
		})
	}
}
