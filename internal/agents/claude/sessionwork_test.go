package claude

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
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
