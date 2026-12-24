package claude

import (
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// folderSession is a folder of two repositories where the session s1 runs, app on feat/x and web on feat/y.
func folderSession(t *testing.T) (parent, app, web string) {
	t.Helper()
	parent, app, web = folderOfRepos(t)
	withDefaultLevels(t)
	roots := scratchRoots
	scratchRoots = nil
	t.Cleanup(func() { scratchRoots = roots })
	for _, repo := range []string{app, web} {
		gitIn(t, repo, "config", "user.email", "t@e")
		gitIn(t, repo, "config", "user.name", "t")
	}
	return parent, app, web
}

func editOutside(t *testing.T, parent, repo, name string) {
	t.Helper()
	writeFile(t, repo, name, "package x\n")
	postToolUse(t, parent, filepath.Join(repo, name))
}

func commitOutside(t *testing.T, parent, repo, name string) {
	t.Helper()
	writeFile(t, repo, name, "package x\n")
	runBash(t, parent, parent, "cd "+filepath.Base(repo)+" && git add -A && git commit -qm 'feat: "+filepath.Base(name)+"'")
}

func declaredAtHead(t *testing.T, repo string) ([]int, bool) {
	t.Helper()
	return loadStored(repo).headDeclared(repo)
}

func TestStopInAFolderChecksTheRiskLineWhereTheSessionWorked(t *testing.T) {
	for name, work := range map[string]func(*testing.T, string, string, string){"uncommitted": editOutside, "committed": commitOutside} {
		t.Run(name, func(t *testing.T) {
			parent, app, web := folderSession(t)
			work(t, parent, web, "internal/auth/a.go")
			writeFile(t, app, "internal/auth/other.go", "package x\n")
			if got := endTurn(t, parent, "s2", "Done."); got.Decision != "" || got.SystemMessage != "" {
				t.Errorf("another session: %+v", got)
			}
			got := endTurn(t, parent, "s1", "Done.")
			if got.Decision != "block" || !strings.Contains(got.Reason, "in "+web+", ") || !strings.Contains(got.Reason, "internal/auth/a.go") || strings.Contains(got.Reason, app) {
				t.Errorf("its own session: %+v, want a block naming only %s", got, web)
			}
			if got := endTurn(t, parent, "s1", "Done."); got.Decision != "" {
				t.Errorf("the next turn: %+v", got)
			}
		})
	}
}

func TestStopInAFolderRemindsOfEachRepository(t *testing.T) {
	parent, app, web := folderSession(t)
	editOutside(t, parent, app, "internal/auth/a.go")
	if got := endTurn(t, parent, "s1", "Done."); got.Decision != "block" || !strings.Contains(got.Reason, app) {
		t.Fatalf("app: %+v", got)
	}
	editOutside(t, parent, web, "internal/auth/b.go")
	if got := endTurn(t, parent, "s1", "Done."); got.Decision != "block" || !strings.Contains(got.Reason, web) || strings.Contains(got.Reason, app) {
		t.Errorf("web, with the same item: %+v", got)
	}
	editOutside(t, parent, app, ".github/workflows/ci.yml")
	editOutside(t, parent, web, ".github/workflows/ci.yml")
	if got := endTurn(t, parent, "s1", "Done."); strings.Count(got.Reason, ".github/workflows/ci.yml") != 2 || !strings.Contains(got.Reason, app) || !strings.Contains(got.Reason, web) {
		t.Errorf("both at once: %+v", got)
	}
	if got := endTurn(t, parent, "s1", "Done.\n\nRisk: security [R2], delivery [R5] (both)"); got.Decision != "" || got.SystemMessage != "" {
		t.Errorf("once declared: %+v", got)
	}
}

func TestAReplyInAFolderDeclaresEachItemWhereItBelongs(t *testing.T) {
	parent, app, web := folderSession(t)
	commitOutside(t, parent, app, "internal/auth/a.go")
	commitOutside(t, parent, web, "b.go")
	gitIn(t, web, "commit", "-q", "--amend", "--no-edit", "--date", "2030-01-01T00:00:00Z")
	runBash(t, parent, parent, "cd web && git commit -q --amend --no-edit")
	endTurn(t, parent, "s1", "Done.\n\nRisk: security [R2], shared contract [R3] (auth, flag)")
	if items, ok := declaredAtHead(t, web); !ok || !slices.Equal(items, []int{3}) {
		t.Errorf("web, the newest commit: %v, %v; want only the item no path raises", items, ok)
	}
	if items, ok := declaredAtHead(t, app); !ok || slices.Contains(items, 3) {
		t.Errorf("app: %v, %v; want it declared without web's item", items, ok)
	}
}

func TestStopInAFolderLeavesScratchRepositoriesAlone(t *testing.T) {
	parent, _, web := folderSession(t)
	scratchRoots = []string{parent}
	editOutside(t, parent, web, "internal/auth/a.go")
	if got := endTurn(t, parent, "s1", "Done."); got.Decision != "" || got.SystemMessage != "" {
		t.Errorf("a scratch repository: %+v", got)
	}
	gitIn(t, web, "remote", "add", "origin", filepath.Join(parent, "none.git"))
	if got := endTurn(t, parent, "s1", "Done."); got.Decision != "block" {
		t.Errorf("one with a remote: %+v", got)
	}
}

func TestStopInARepositoryLeavesTheOtherOnesTheSessionEditedAlone(t *testing.T) {
	_, app, web := folderSession(t)
	runSessionStart(t, map[string]any{"session_id": "s1", "cwd": app, "source": "startup"})
	editOutside(t, app, web, "internal/auth/a.go")
	if got := endTurn(t, app, "s1", "Done."); got.Decision != "" || got.SystemMessage != "" {
		t.Errorf("%+v", got)
	}
}
