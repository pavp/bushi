package claude

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/risk"
)

// sessionRepo is a repository on feat/x where the sessions s1 and s2 started.
func sessionRepo(t *testing.T) string {
	t.Helper()
	withBushiConfig(t)
	withDefaultLevels(t)
	repo := repoOnBranch(t, "feat/x")
	gitIn(t, repo, "config", "user.email", "t@e")
	gitIn(t, repo, "config", "user.name", "t")
	for _, s := range []string{"s1", "s2"} {
		runSessionStart(t, map[string]any{"session_id": s, "cwd": repo, "source": "startup"})
	}
	return repo
}

func endTurn(t *testing.T, repo, session, reply string) hookOutput {
	t.Helper()
	return runStopAlone(t, map[string]any{"session_id": session, "cwd": repo, "last_assistant_message": reply})
}

func editedFile(t *testing.T, repo, name string) {
	t.Helper()
	writeFile(t, repo, name, "package x\n")
	postToolUse(t, repo, filepath.Join(repo, name))
}

const commitAuth = "git add -A && git commit -qm 'feat(auth): a'"

func TestStopRemindsASessionOnlyOfItsOwnWork(t *testing.T) {
	for name, work := range map[string]func(t *testing.T, repo string){
		"uncommitted": func(t *testing.T, repo string) { editedFile(t, repo, "internal/auth/a.go") },
		"committed": func(t *testing.T, repo string) {
			writeFile(t, repo, "internal/auth/a.go", "package x\n")
			runBash(t, repo, repo, commitAuth)
		},
	} {
		t.Run(name, func(t *testing.T) {
			repo := sessionRepo(t)
			work(t, repo)
			if got := endTurn(t, repo, "s2", "Done."); got.Decision != "" || got.SystemMessage != "" {
				t.Errorf("another session: %+v", got)
			}
			if got := endTurn(t, repo, "s1", "Done."); got.Decision != "block" || !strings.Contains(got.Reason, "internal/auth/a.go") {
				t.Errorf("its own session: %+v", got)
			}
		})
	}
}

func TestStopRemindsOnce(t *testing.T) {
	repo := sessionRepo(t)
	writeFile(t, repo, "internal/auth/a.go", "package x\n")
	runBash(t, repo, repo, commitAuth)
	if got := endTurn(t, repo, "s1", "Done."); got.Decision != "block" {
		t.Fatalf("first turn: %+v", got)
	}
	writeFile(t, repo, "internal/auth/b.go", "package x\n")
	runBash(t, repo, repo, "git add -A && git commit -qm 'feat(auth): b'")
	if got := endTurn(t, repo, "s1", "Done."); got.Decision != "" || got.SystemMessage != "" {
		t.Errorf("the next turn: %+v", got)
	}
}

func TestStopDoesNotBringUpMergedOrReplayedWork(t *testing.T) {
	for _, bring := range []string{"git merge -q --no-ff -m 'chore: commit of a merge' other", "git cherry-pick other # commit"} {
		t.Run(bring, func(t *testing.T) {
			repo := sessionRepo(t)
			gitIn(t, repo, "switch", "-q", "-c", "other")
			commitFile(t, repo, "internal/auth/a.go", "package x\n", "feat(auth): a")
			gitIn(t, repo, "switch", "-q", "feat/x")
			runBash(t, repo, repo, bring)
			if got := endTurn(t, repo, "s1", "Done."); got.Decision != "" || got.SystemMessage != "" {
				t.Errorf("%+v", got)
			}
		})
	}
}

func TestTheReplysRiskLineDeclaresTheSessionsCommits(t *testing.T) {
	repo := sessionRepo(t)
	commitFile(t, repo, "other.go", "package x\n", "feat: other")
	gitIn(t, repo, "commit", "-q", "--amend", "--no-edit", "--date", "2026-01-01T00:00:00Z")
	other := shortRef(t, repo, "HEAD")
	writeFile(t, repo, "a.go", "package x\n")
	runBash(t, repo, repo, "git add -A && git commit -qm 'feat: a'")
	endTurn(t, repo, "s1", "Done.\n\nRiesgo: contrato compartido [R3] (flag)")
	stored := loadStored(repo)
	if items, ok := stored.headDeclared(repo); !ok || !slices.Equal(items, []int{3}) {
		t.Errorf("the session's commit: %v, %v; want [3]", items, ok)
	}
	d, err := landedDeclaration(repo, other)
	if err != nil {
		t.Fatal(err)
	}
	if items, ok := stored.of(d.SHA, d.Email, d.Time); ok {
		t.Errorf("a commit no session made is declared: %v", items)
	}
	writeFile(t, repo, "b.go", "package x\n")
	runBash(t, repo, repo, "git add -A && git commit -qm 'feat: b'")
	endTurn(t, repo, "s1", "Done.\n\nRisk: none")
	if items, _ := loadStored(repo).of(d.SHA, d.Email, d.Time); len(items) != 0 {
		t.Errorf("other: %v", items)
	}
	first, _ := landedDeclaration(repo, "HEAD^")
	if items, _ := loadStored(repo).of(first.SHA, first.Email, first.Time); !slices.Equal(items, []int{3}) {
		t.Errorf("a later reply changed the first commit's items: %v", items)
	}
}

func TestStopRemindsOfEveryWayASessionCommits(t *testing.T) {
	for name, work := range map[string]func(t *testing.T, repo string){
		"a conflict closed with merge --continue": func(t *testing.T, repo string) {
			gitIn(t, repo, "switch", "-q", "-c", "other")
			commitFile(t, repo, "internal/auth/a.go", "package x\n", "feat(auth): a")
			gitIn(t, repo, "switch", "-q", "feat/x")
			commitFile(t, repo, "internal/auth/a.go", "package y\n", "feat(auth): b")
			_, _ = gitOutput(repo, "merge", "-q", "other")
			writeFile(t, repo, "internal/auth/a.go", "package z\n")
			runBash(t, repo, repo, "git add -A && GIT_EDITOR=true git merge --continue")
		},
		"a revert": func(t *testing.T, repo string) {
			gitIn(t, repo, "switch", "-q", "main")
			commitFile(t, repo, "internal/auth/a.go", "package x\n", "feat(auth): a")
			gitIn(t, repo, "switch", "-q", "-C", "feat/x")
			runBash(t, repo, repo, "git revert --no-edit HEAD")
		},
		"a name outside ASCII": func(t *testing.T, repo string) { editedFile(t, repo, "internal/auth/sesión.go") },
		"an unreadable store": func(t *testing.T, repo string) {
			writeFile(t, repo, "internal/auth/a.go", "package x\n")
			runBash(t, repo, repo, commitAuth)
			writeFile(t, repo, ".git/bushi/risk.json", "{bad")
		},
	} {
		t.Run(name, func(t *testing.T) {
			repo := sessionRepo(t)
			work(t, repo)
			if got := endTurn(t, repo, "s1", "Done.\n\nRisk: none"); got.Decision != "block" {
				t.Errorf("%+v", got)
			}
		})
	}
}

func TestACommitBelongsToTheSessionWhoseCommandMadeIt(t *testing.T) {
	repo := sessionRepo(t)
	writeFile(t, repo, "internal/auth/a.go", "package x\n")
	call := func(session string) map[string]any {
		return map[string]any{"cwd": repo, "session_id": session, "tool_use_id": "toolu_" + session, "tool_name": "Bash", "tool_input": map[string]any{"command": "make && git commit -qm 'feat: a'"}}
	}
	hookText(t, PreToolUseBash, call("s1"))
	hookText(t, PreToolUseBash, call("s2"))
	gitIn(t, repo, "add", "-A")
	gitIn(t, repo, "commit", "-qm", "feat(auth): a")
	hookText(t, PostToolUseBash, call("s2"))
	hookText(t, PostToolUseBash, call("s1"))
	if got := endTurn(t, repo, "s1", "Done."); got.Decision != "" || got.SystemMessage != "" {
		t.Errorf("the session whose command was only running: %+v", got)
	}
	if got := endTurn(t, repo, "s2", "Done."); got.Decision != "block" {
		t.Errorf("the session that committed: %+v", got)
	}
}

func TestARebaseDoesNotRemindAgain(t *testing.T) {
	repo := sessionRepo(t)
	writeFile(t, repo, "internal/auth/a.go", "package x\n")
	runBash(t, repo, repo, commitAuth)
	if got := endTurn(t, repo, "s1", "Done.\n\nRisk: security [R2] (auth)"); got.Decision != "block" {
		t.Fatalf("first turn: %+v", got)
	}
	gitIn(t, repo, "switch", "-q", "main")
	commitFile(t, repo, "m.go", "package x\n", "feat: m")
	gitIn(t, repo, "switch", "-q", "feat/x")
	gitIn(t, repo, "rebase", "-q", "main")
	if got := endTurn(t, repo, "s1", "Done.\n\nRisk: security [R2] (auth)"); got.Decision != "" || got.SystemMessage != "" {
		t.Errorf("after the rebase: %+v", got)
	}
}

func TestALateRiskLineStillDeclaresTheCommits(t *testing.T) {
	for name, active := range map[string]bool{"the reply Stop asked for": true, "a later turn": false} {
		t.Run(name, func(t *testing.T) {
			repo := sessionRepo(t)
			writeFile(t, repo, "a.go", "package x\n")
			runBash(t, repo, repo, "git add -A && git commit -qm 'feat: a'")
			endTurn(t, repo, "s1", "Done.")
			runStopAlone(t, map[string]any{"session_id": "s1", "cwd": repo, "stop_hook_active": active, "last_assistant_message": "Risk: data [R1] (rows)"})
			if items, ok := loadStored(repo).headDeclared(repo); !ok || !slices.Equal(items, []int{1}) {
				t.Errorf("declared %v, %v; want [1]", items, ok)
			}
		})
	}
}

func TestOnlyTheNewestCommitTakesAnItemNoPathRaises(t *testing.T) {
	repo := sessionRepo(t)
	for i := range 3 {
		name := fmt.Sprintf("f%d.go", i)
		if err := os.WriteFile(filepath.Join(repo, name), []byte("package x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		runBash(t, repo, repo, "git add -A && git commit -qm 'feat: "+strings.Repeat("a", i+1)+"'")
	}
	endTurn(t, repo, "s1", "Risk: contract [R3] (flag)")
	stored := loadStored(repo)
	for i, want := range [][]int{{3}, nil, nil} {
		sha, err := gitOutput(repo, "rev-parse", fmt.Sprintf("HEAD~%d", i))
		if err != nil {
			t.Fatal(err)
		}
		at := slices.IndexFunc(stored.decls, func(o risk.Declaration) bool { return o.SHA == sha })
		if at < 0 || !slices.Equal(stored.decls[at].Items, want) {
			t.Errorf("HEAD~%d is not declared %v: %+v", i, want, stored.decls)
		}
	}
}

func TestAnEarlierEditDoesNotHideADeclaredItem(t *testing.T) {
	repo := sessionRepo(t)
	editedFile(t, repo, "internal/auth/a.go")
	runBash(t, repo, repo, commitAuth)
	gitIn(t, repo, "branch", "-f", "main", "HEAD")
	writeFile(t, repo, "bf.go", "package x\n")
	runBash(t, repo, repo, "git add -A && git commit -qm 'feat: bf'")
	endTurn(t, repo, "s1", "Done.\n\nRisk: security [R2] (tokens)")
	if items, ok := loadStored(repo).headDeclared(repo); !ok || !slices.Contains(items, 2) {
		t.Errorf("declared %v, %v; want item 2", items, ok)
	}
}

func TestACommandThatCannotCommitTakesNoCommit(t *testing.T) {
	repo := sessionRepo(t)
	call := func(session, cmd string) map[string]any {
		return map[string]any{"cwd": repo, "session_id": session, "tool_use_id": "toolu_" + session, "tool_name": "Bash", "tool_input": map[string]any{"command": cmd}}
	}
	commit, status := call("s1", "git add -A && git commit -qm 'feat(auth): a' && make test"), call("s2", "git status && make")
	hookText(t, PreToolUseBash, commit)
	hookText(t, PreToolUseBash, status)
	commitFile(t, repo, "internal/auth/a.go", "package x\n", "feat(auth): a")
	hookText(t, PostToolUseBash, status)
	hookText(t, PostToolUseBash, commit)
	if got := endTurn(t, repo, "s2", "Done."); got.Decision != "" || got.SystemMessage != "" {
		t.Errorf("the session that only read the status: %+v", got)
	}
	if got := endTurn(t, repo, "s1", "Done."); got.Decision != "block" {
		t.Errorf("the session that committed: %+v", got)
	}
}
