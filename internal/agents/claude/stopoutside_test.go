package claude

import (
	"os"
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

const riskLineOf = "Done.\n\nRisk: security [R2] (auth)"

func TestStopInAFolderRemindsOfAVerifierOnceInEachRepository(t *testing.T) {
	parent, app, web := folderSession(t)
	commitOutside(t, parent, app, "internal/auth/a.go")
	commitOutside(t, parent, web, "internal/auth/b.go")
	got := endTurn(t, parent, "s1", riskLineOf)
	for _, repo := range []string{app, web} {
		if got.Decision != "block" || !strings.Contains(got.Reason, "in "+repo+", 1 high-risk work-unit commit") || !strings.Contains(got.Reason, "Name "+repo+" in its prompt") {
			t.Errorf("%s: %+v", repo, got)
		}
	}
	if got := endTurn(t, parent, "s1", riskLineOf); got.Decision != "" {
		t.Errorf("the next turn: %+v", got)
	}
}

func TestStopInAFolderWaitsForTheVerifierRunningOnThatRepository(t *testing.T) {
	parent, app, web := folderSession(t)
	commitOutside(t, parent, app, "internal/auth/a.go")
	commitOutside(t, parent, web, "internal/auth/b.go")
	verifierLaunchedIn(t, parent, "Verify the change in "+app+" from baseline main.")
	verifierStartedInSession(t, parent, "agent_1")
	got := runStopAlone(t, map[string]any{"session_id": "s1", "cwd": parent, "last_assistant_message": riskLineOf, "background_tasks": []any{map[string]any{"id": "agent_1"}}})
	if got.Decision != "block" || strings.Contains(got.Reason, app) || !strings.Contains(got.Reason, web) {
		t.Errorf("while app's runs: %+v, want only web's reminder", got)
	}
	verifierStoppedIn(t, parent, "agent_1", "Verified: "+shortHead(t, app)+"\nVerdict: pass")
	if got := endTurn(t, parent, "s1", riskLineOf); got.Decision != "" {
		t.Errorf("after it passed: %+v", got)
	}
}

func TestStopInAFolderTellsOfEachWaitingPlanOnce(t *testing.T) {
	parent, app, web := folderSession(t)
	writePlanFrom(t, parent, app, filepath.Join(app, ".bushi", "tasks", "x.md"))
	doc := filepath.Join(web, ".bushi", "tasks", "y.md")
	src := strings.NewReplacer("task: x", "task: y", "feat/x", "feat/y", "DELIVERY", "", "BASE", shortRef(t, web, "main")).Replace(gateDoc)
	putDoc(t, web, "y", src)
	postToolUse(t, parent, doc)
	got := endTurn(t, parent, "s1", "Done.")
	for repo, name := range map[string]string{app: "x", web: "y"} {
		if want := "in " + repo + ", the plan in .bushi/tasks/" + name + ".md waits for your approval"; got.Decision != "" || !strings.Contains(got.SystemMessage, want) {
			t.Errorf("%+v, want it to hold %q", got, want)
		}
	}
	for range 2 {
		if got := endTurn(t, parent, "s1", "Done."); strings.Contains(got.SystemMessage, "waits for your approval") {
			t.Errorf("a later turn: %+v", got)
		}
	}
}

func TestStopInAFolderAsksAboutAFinishedSubstackOnce(t *testing.T) {
	parent, app, _ := folderSession(t)
	doc := filepath.Join(app, ".bushi", "tasks", "x.md")
	writePlanFrom(t, parent, app, doc)
	finishSubstack(t, app, doc)
	if got := endTurn(t, parent, "s1", "Done."); got.Decision != "block" || !strings.Contains(got.Reason, "in "+app+", Substack 1-1 is finished") {
		t.Errorf("first turn: %+v", got)
	}
	if got := endTurn(t, parent, "s1", "Done."); got.Decision != "" {
		t.Errorf("the next turn: %+v", got)
	}
}

func TestAnItemDeclaredInOneRepositoryIsNotGivenToAnother(t *testing.T) {
	parent, app, _ := folderSession(t)
	commitOutside(t, parent, app, "internal/auth/a.go")
	endTurn(t, parent, "s1", riskLineOf)
	for _, repo := range moreRepos(t, parent, folderReposChecked) {
		commitOutside(t, parent, repo, "docs/"+filepath.Base(repo)+".txt")
		if got := endTurn(t, parent, "s1", riskLineOf); got.Decision != "" {
			t.Errorf("%s: %+v", repo, got)
		}
		if items, ok := declaredAtHead(t, repo); !ok || len(items) != 0 {
			t.Errorf("%s: %v, %v; want it declared without app's item", repo, items, ok)
		}
	}
}

func TestAnItemNoPathRaisesIsDeclaredAgainForAnotherRepository(t *testing.T) {
	parent, app, web := folderSession(t)
	for _, repo := range []string{app, web} {
		commitOutside(t, parent, repo, filepath.Base(repo)+".go")
		endTurn(t, parent, "s1", "Done.\n\nRisk: data [R1] (schema)")
		if items, ok := declaredAtHead(t, repo); !ok || !slices.Equal(items, []int{1}) {
			t.Errorf("%s: %v, %v; want [1]", repo, items, ok)
		}
	}
}

func TestStopInAFolderRemindsOfVerifiersOnTheSameBranchAndSecond(t *testing.T) {
	parent, app, web := folderSession(t)
	gitIn(t, web, "branch", "-m", "feat/x")
	t.Setenv("GIT_AUTHOR_DATE", "2026-12-24T10:00:00Z")
	commitOutside(t, parent, app, "internal/auth/a.go")
	commitOutside(t, parent, web, "internal/auth/a.go")
	if got := endTurn(t, parent, "s1", riskLineOf); !strings.Contains(got.Reason, "in "+app+", 1 high-risk") || !strings.Contains(got.Reason, "in "+web+", 1 high-risk") {
		t.Errorf("%+v, want both repositories", got)
	}
}

// moreRepos adds n repositories to parent and returns them in name order.
func moreRepos(t *testing.T, parent string, n int) []string {
	t.Helper()
	var repos []string
	for i := range n {
		repo := filepath.Join(parent, "r"+string(rune('0'+i)))
		if err := os.Rename(repoOnBranch(t, "feat/x"), repo); err != nil {
			t.Fatal(err)
		}
		repos = append(repos, repo)
	}
	return repos
}

func TestStopInAFolderChecksTheRestOfALongTurnInTheNextOne(t *testing.T) {
	parent, _, _ := folderSession(t)
	repos := moreRepos(t, parent, folderReposChecked+2)
	for _, repo := range repos {
		commitOutside(t, parent, repo, "docs/"+filepath.Base(repo)+".txt")
	}
	for range 2 {
		endTurn(t, parent, "s1", "Risk: none")
	}
	// The first two were checked before, and their new work is the oldest of the turn.
	for i, repo := range repos {
		editOutside(t, parent, repo, map[bool]string{true: "internal/auth/a.go", false: "docs/b.txt"}[i < 2])
	}
	if got := endTurn(t, parent, "s1", "Risk: none"); got.Decision != "" {
		t.Fatalf("the first five: %+v", got)
	}
	got := endTurn(t, parent, "s1", "Risk: none")
	for _, repo := range repos[:2] {
		if !strings.Contains(got.Reason, "in "+repo+", ") {
			t.Errorf("the next turn: %+v, want %s", got, repo)
		}
	}
	for _, repo := range repos[:2] {
		runBash(t, parent, parent, "cd "+filepath.Base(repo)+" && git add -A && git commit -qm 'feat: auth'")
	}
	for _, repo := range repos[2:] {
		editOutside(t, parent, repo, "docs/c.txt")
	}
	endTurn(t, parent, "s1", "Risk: none")
	endTurn(t, parent, "s1", "Done.")
	runStopAlone(t, map[string]any{"session_id": "s1", "cwd": parent, "stop_hook_active": true, "last_assistant_message": riskLineOf})
	for _, repo := range repos[:2] {
		if _, ok := declaredAtHead(t, repo); !ok {
			t.Errorf("%s: the reply Stop asked for did not declare its commit", repo)
		}
	}
}

func TestStopInAFolderLeavesForTheNextTurnWhatTheTimeDoesNotReach(t *testing.T) {
	parent, app, web := folderSession(t)
	editOutside(t, parent, app, "internal/auth/a.go")
	editOutside(t, parent, web, "internal/auth/a.go")
	budget := hookBudget
	t.Cleanup(func() { hookBudget = budget })
	hookBudget = 0
	if got := endTurn(t, parent, "s1", "Done."); !strings.Contains(got.Reason, web) || strings.Contains(got.Reason, app) {
		t.Errorf("without time: %+v, want only the last one worked in", got)
	}
	hookBudget = budget
	if got := endTurn(t, parent, "s1", "Done."); !strings.Contains(got.Reason, app) || strings.Contains(got.Reason, web) {
		t.Errorf("the next turn: %+v, want the one left", got)
	}
}

func TestStopInAFolderNamesEveryRepositoryInALongMessage(t *testing.T) {
	parent, _, _ := folderSession(t)
	repos := moreRepos(t, parent, folderReposChecked)
	for _, repo := range repos {
		for i := range 40 {
			editOutside(t, parent, repo, "internal/auth/"+strings.Repeat("long", 20)+string(rune('a'+i%26))+strings.Repeat("x", i/26)+".go")
		}
	}
	got := endTurn(t, parent, "s1", "Done.")
	for _, repo := range repos {
		if !strings.Contains(got.Reason, "in "+repo+", ") {
			t.Errorf("%s is missing from %d characters", repo, len(got.Reason))
		}
	}
	if len(got.Reason) > fieldLimit || strings.Contains(got.Reason, "bushi task check") {
		t.Errorf("%d characters: %s", len(got.Reason), got.Reason)
	}
}

func TestStopInAFolderDeclaresAnItemWhereItBelongsHoweverManyWereWorkedIn(t *testing.T) {
	parent, app, web := folderSession(t)
	commitOutside(t, parent, app, "internal/auth/a.go")
	commitOutside(t, parent, web, "schema.txt")
	repos := moreRepos(t, parent, folderReposChecked)
	for _, repo := range repos {
		editOutside(t, parent, repo, "docs/a.txt")
	}
	endTurn(t, parent, "s1", "Done.\n\nRisk: security [R2] (app auth), data [R1] (web schema)")
	for repo, want := range map[string][]int{app: {}, web: {1}} {
		if items, ok := declaredAtHead(t, repo); !ok || !slices.Equal(items, want) {
			t.Errorf("%s: %v, %v; want %v", repo, items, ok, want)
		}
	}
}

func TestTheReplyStopAskedForDeclaresWorkDoneAfterTheBlock(t *testing.T) {
	parent, app, web := folderSession(t)
	commitOutside(t, parent, app, "internal/auth/a.go")
	if got := endTurn(t, parent, "s1", "Done."); got.Decision != "block" {
		t.Fatalf("app: %+v", got)
	}
	commitOutside(t, parent, web, "schema.txt")
	runStopAlone(t, map[string]any{"session_id": "s1", "cwd": parent, "stop_hook_active": true, "last_assistant_message": "Risk: security [R2] (app auth), data [R1] (web schema)"})
	for repo, want := range map[string][]int{app: {}, web: {1}} {
		if items, ok := declaredAtHead(t, repo); !ok || !slices.Equal(items, want) {
			t.Errorf("%s: %v, %v; want %v", repo, items, ok, want)
		}
	}
	if got := endTurn(t, parent, "s1", "Done."); got.Decision != "block" || !strings.Contains(got.Reason, "in "+web+", 1 high-risk") {
		t.Errorf("the next turn: %+v, want web's verifier", got)
	}
}

func TestStopInAFolderRemindsAfterAnIncompleteReportHoweverManyWereWorkedInSince(t *testing.T) {
	parent, app, _ := folderSession(t)
	commitOutside(t, parent, app, "internal/auth/a.go")
	verifierLaunchedIn(t, parent, "Verify the change in "+app+" from baseline main.")
	verifierStartedInSession(t, parent, "agent_1")
	stop := func() hookOutput {
		return runStopAlone(t, map[string]any{"session_id": "s1", "cwd": parent, "last_assistant_message": riskLineOf, "background_tasks": []any{map[string]any{"id": "agent_1"}}})
	}
	stop()
	for _, repo := range moreRepos(t, parent, folderReposChecked) {
		editOutside(t, parent, repo, "docs/a.txt")
		if got := stop(); got.Decision != "" {
			t.Errorf("while it runs: %+v", got)
		}
	}
	verifierStoppedIn(t, parent, "agent_1", "Verified: "+shortHead(t, app)+"\nVerdict: incomplete")
	if got := endTurn(t, parent, "s1", riskLineOf); got.Decision != "block" || !strings.Contains(got.Reason, "in "+app+", 1 high-risk") {
		t.Errorf("after the incomplete report: %+v, want app's reminder", got)
	}
}

func TestAnItemDeclaredLateAsksForItsVerifierHoweverManyWereWorkedInSince(t *testing.T) {
	parent, app, _ := folderSession(t)
	commitOutside(t, parent, app, "schema.txt")
	endTurn(t, parent, "s1", "Done.")
	for _, repo := range moreRepos(t, parent, folderReposChecked) {
		editOutside(t, parent, repo, "docs/a.txt")
		endTurn(t, parent, "s1", "Done.")
	}
	const line = "Risk: data [R1] (app schema)"
	if got := endTurn(t, parent, "s1", line); got.Decision != "block" || !strings.Contains(got.Reason, "in "+app+", 1 high-risk") {
		t.Errorf("%+v, want app's verifier", got)
	}
	if got := endTurn(t, parent, "s1", line); got.Decision != "" {
		t.Errorf("the next turn: %+v", got)
	}
}
