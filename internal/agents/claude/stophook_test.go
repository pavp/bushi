package claude

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/risk"
)

// ownWork marks every commit and uncommitted file of cwd's repository as work of session.
func ownWork(t *testing.T, cwd, session string) {
	t.Helper()
	dir, err := configDir()
	root, gitErr := gitOutput(cwd, "rev-parse", "--show-toplevel")
	if err != nil || gitErr != nil {
		return
	}
	commits, _ := gitOutput(root, "log", "--all", "--format=%ae %at")
	addSessionLines(dir, sessionCommits, session, strings.Split(commits, "\n")...)
	files, _ := risk.ChangedPaths(root, headOrEmpty(root))
	for _, f := range files {
		addSessionLines(dir, sessionEdits, session, filepath.Join(root, f))
	}
}

// runStop runs Stop in a session that did all the work of the repository.
func runStop(t *testing.T, input map[string]any) hookOutput {
	t.Helper()
	cwd, _ := input["cwd"].(string)
	session, _ := input["session_id"].(string)
	ownWork(t, cwd, session)
	return runStopAlone(t, input)
}

// runStopAlone runs Stop with only the work the session's own hooks kept.
func runStopAlone(t *testing.T, input map[string]any) hookOutput {
	t.Helper()
	raw, _ := json.Marshal(input)
	var out bytes.Buffer
	if err := Stop(bytes.NewReader(raw), &out); err != nil {
		t.Fatal(err)
	}
	var got hookOutput
	if out.Len() > 0 {
		dec := json.NewDecoder(&out)
		if err := dec.Decode(&got); err != nil || dec.More() {
			t.Fatalf("output is not one JSON object: %v", err)
		}
	}
	return got
}

func TestStopChecksTheRiskLineOncePerChange(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	write := func(name, body string) {
		if err := os.WriteFile(filepath.Join(repo, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	stop := func(msg string, extra map[string]any) hookOutput {
		in := map[string]any{"session_id": "s1", "cwd": repo, "last_assistant_message": msg, "stop_hook_active": false}
		for k, v := range extra {
			in[k] = v
		}
		return runStop(t, in)
	}
	runSessionStart(t, map[string]any{"session_id": "s1", "cwd": repo, "source": "startup"})
	if got := stop("Hi.", nil); got.Decision != "" || got.HookSpecificOutput != nil || got.SystemMessage != "" {
		t.Errorf("no change since SessionStart: %+v", got)
	}

	write("a.go", "package a\n")
	got := stop("Fixed it.", nil)
	if got.Decision != "" || got.HookSpecificOutput != nil || !strings.HasPrefix(got.SystemMessage, "bushi dev: the branch has 1 uncommitted paths") || !strings.Contains(got.SystemMessage, "no Risk line") {
		t.Errorf("changed code without a Risk line: want a user-only systemMessage, got %+v", got)
	}
	write("b.go", "package a\n")
	if got := stop("Fixed it; Risk: none, nothing shared.", nil); got.Decision != "" || got.HookSpecificOutput != nil || got.SystemMessage != "" {
		t.Errorf("an inline Risk line: %+v", got)
	}
	if got := stop("Fixed it.", nil); got.Decision != "" || got.HookSpecificOutput != nil || got.SystemMessage != "" {
		t.Errorf("nagged twice for the same change: %+v", got)
	}

	write("go.mod", "module x\n")
	got = stop("Added the module.\n\nRisk: none", nil)
	if got.Decision != "block" || !strings.HasPrefix(got.Reason, "bushi dev: ") || !strings.Contains(got.Reason, "delivery [R5]") || !strings.Contains(got.Reason, "user's language") || !strings.Contains(got.Reason, "go.mod") {
		t.Errorf("a raised item missing from the Risk line: %+v", got)
	}
	if err := os.MkdirAll(filepath.Join(repo, "internal", "auth"), 0o755); err != nil {
		t.Fatal(err)
	}
	write("internal/auth/a.go", "package auth\n")
	if got := stop("Risk: item 5 (dependency manifest go.mod)", nil); got.Decision != "block" || !strings.Contains(got.Reason, "[R5]") {
		t.Errorf("the old item form declares nothing in a reply: %+v", got)
	}
	write("go.mod", "module x\n\ngo 1.26\n")
	if got := stop("Riesgo: entrega [R5] (manifiesto go.mod)", nil); got.Decision != "" || got.HookSpecificOutput != nil || got.SystemMessage != "" {
		t.Errorf("a translated Risk line naming the raised item: %+v", got)
	}

	for name, extra := range map[string]map[string]any{
		"stop_hook_active": {"stop_hook_active": true},
		"subagent":         {"agent_type": "bushi-writer"},
	} {
		write("go.mod", "module x // "+name+"\n")
		if got := stop("Risk: none", extra); got.Decision != "" || got.HookSpecificOutput != nil || got.SystemMessage != "" {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestStopChecksTheRiskLineWithBackgroundTasksPending(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	runSessionStart(t, map[string]any{"session_id": "s1", "cwd": repo, "source": "startup"})
	if err := os.WriteFile(filepath.Join(repo, "go.mod"), []byte("module x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	got := runStop(t, map[string]any{"session_id": "s1", "cwd": repo, "last_assistant_message": "Risk: none", "background_tasks": []any{map[string]any{"id": "b1"}}})
	if got.Decision != "block" || !strings.Contains(got.Reason, "[R5]") {
		t.Errorf("a raised item missing from the Risk line while a background task runs: %+v", got)
	}
}

func TestStopAcceptsTheBranchRiskTrailers(t *testing.T) {
	stop := func(repo, msg string) hookOutput {
		return runStop(t, map[string]any{"session_id": "s1", "cwd": repo, "last_assistant_message": msg})
	}
	t.Run("a trailer naming the raised item", func(t *testing.T) {
		withBushiConfig(t)
		repo := repoOnBranch(t, "feat/x")
		runSessionStart(t, map[string]any{"session_id": "s1", "cwd": repo, "source": "startup"})
		commitFile(t, repo, "go.mod", "module x\n", "feat: add the module\n\nRisk: item 5 (go.mod)")
		if got := stop(repo, "Committed the module."); got.Decision != "" || got.SystemMessage != "" {
			t.Errorf("the commit trailer declares item 5: %+v", got)
		}
	})
	t.Run("a Risk: none trailer", func(t *testing.T) {
		withBushiConfig(t)
		repo := repoOnBranch(t, "feat/x")
		runSessionStart(t, map[string]any{"session_id": "s1", "cwd": repo, "source": "startup"})
		commitFile(t, repo, "a.go", "package a\n", "feat: add a\n\nRisk: none")
		if got := stop(repo, "Committed a."); got.Decision != "" || got.SystemMessage != "" {
			t.Errorf("the commit trailer is a declaration: %+v", got)
		}
	})
	t.Run("a trailer does not cover uncommitted work", func(t *testing.T) {
		withBushiConfig(t)
		repo := repoOnBranch(t, "feat/x")
		runSessionStart(t, map[string]any{"session_id": "s1", "cwd": repo, "source": "startup"})
		commitFile(t, repo, "go.mod", "module x\n", "feat: add the module\n\nRisk: item 5 (go.mod)")
		if err := os.WriteFile(filepath.Join(repo, "go.sum"), []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		got := stop(repo, "Added the sums.")
		if got.Decision != "block" || !strings.Contains(got.Reason, "uncommitted") || !strings.Contains(got.Reason, "go.sum") || strings.Contains(got.Reason, "go.mod") {
			t.Errorf("an old trailer covered an uncommitted go.sum: %+v", got)
		}
	})
	t.Run("uncommitted work after a commit needs the reply's Risk line", func(t *testing.T) {
		withBushiConfig(t)
		repo := repoOnBranch(t, "feat/x")
		runSessionStart(t, map[string]any{"session_id": "s1", "cwd": repo, "source": "startup"})
		commitFile(t, repo, "a.go", "package a\n", "feat: add a\n\nRisk: none")
		if err := os.WriteFile(filepath.Join(repo, "b.go"), []byte("package a\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		got := stop(repo, "Started b.")
		if got.Decision != "" || !strings.Contains(got.SystemMessage, "the branch has 1 uncommitted paths") || !strings.Contains(got.SystemMessage, "no Risk line") {
			t.Errorf("a committed trailer silenced the notice for uncommitted work: %+v", got)
		}
	})
	t.Run("a trailer not naming the raised item", func(t *testing.T) {
		withBushiConfig(t)
		repo := repoOnBranch(t, "feat/x")
		runSessionStart(t, map[string]any{"session_id": "s1", "cwd": repo, "source": "startup"})
		commitFile(t, repo, "go.mod", "module x\n", "feat: add the module\n\nRisk: none")
		if got := stop(repo, "Committed the module."); got.Decision != "block" || !strings.Contains(got.Reason, "[R5]") {
			t.Errorf("item 5 declared nowhere: %+v", got)
		}
	})
}

func TestStopOutsideARepositoryIsSilent(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	if got := runStop(t, map[string]any{"session_id": "s1", "cwd": t.TempDir(), "last_assistant_message": "x"}); got.Decision != "" || got.HookSpecificOutput != nil || got.SystemMessage != "" {
		t.Errorf("outside a repository: %+v", got)
	}
}

// trackerWithSlice builds a chain tracker branch that holds a slice's commits only through a merge commit.
func trackerWithSlice(t *testing.T, commits ...[2]string) string {
	t.Helper()
	repo := repoOnBranch(t, "feat/tracker")
	gitIn(t, repo, "switch", "-q", "-c", "feat/tracker-1-slice")
	for _, c := range commits {
		commitFile(t, repo, c[0], "x\n", c[1])
	}
	gitIn(t, repo, "switch", "-q", "feat/tracker")
	gitIn(t, repo, "merge", "-q", "--no-ff", "-m", "Merge slice 1", "feat/tracker-1-slice")
	return repo
}

func TestStopReadsTheTrailersOfCommitsMergedIntoATracker(t *testing.T) {
	withBushiConfig(t)
	repo := trackerWithSlice(t)
	runSessionStart(t, map[string]any{"session_id": "s1", "cwd": repo, "source": "startup"})
	gitIn(t, repo, "switch", "-q", "-c", "feat/tracker-2-slice")
	commitFile(t, repo, "go.mod", "module x\n", "feat: add the module\n\nRisk: item 5 (go.mod)")
	gitIn(t, repo, "switch", "-q", "feat/tracker")
	gitIn(t, repo, "merge", "-q", "--no-ff", "-m", "Merge slice 2", "feat/tracker-2-slice")
	if got := runStop(t, map[string]any{"session_id": "s1", "cwd": repo, "last_assistant_message": "Merged the slice."}); got.Decision != "" || got.SystemMessage != "" {
		t.Errorf("the merged slice's trailer declares item 5: %+v", got)
	}
}

const wantSubstackAsk = "Substack 1-1 is finished: run its evidence pass, then ask the user in one line whether to deliver it now or later, and stop."

func TestStopAsksOncePerSessionWhenASubstackFinishes(t *testing.T) {
	repo, doc := gateRepo(t, "")
	finishSubstack(t, repo, doc)
	stop := func(session string, extra map[string]any) hookOutput {
		in := map[string]any{"session_id": session, "cwd": repo, "last_assistant_message": "Done."}
		for k, v := range extra {
			in[k] = v
		}
		return runStop(t, in)
	}
	for name, extra := range map[string]map[string]any{
		"stop_hook_active": {"stop_hook_active": true},
		"subagent":         {"agent_type": "bushi-writer"},
	} {
		if got := stop("s1", extra); got.Decision != "" || got.SystemMessage != "" {
			t.Errorf("%s: %+v", name, got)
		}
	}
	if got := stop("s1", nil); got.Decision != "block" || !strings.HasPrefix(got.Reason, "bushi dev: ") || !strings.HasSuffix(got.Reason, wantSubstackAsk) {
		t.Errorf("first stop once substack 1-1 is finished: %+v", got)
	}
	if got := stop("s1", nil); got.Decision != "" {
		t.Errorf("second stop in the same session: %+v", got)
	}
	if got := stop("s2", nil); got.Decision != "block" || !strings.HasSuffix(got.Reason, wantSubstackAsk) {
		t.Errorf("first stop in another session: %+v", got)
	}
}

func TestStopAsksForTheLastSubstack(t *testing.T) {
	repo, doc := gateRepo(t, "")
	lines := finishSubstack(t, repo, doc)
	stop := func() hookOutput {
		return runStop(t, map[string]any{"session_id": "s1", "cwd": repo, "last_assistant_message": "Done."})
	}
	stop()
	userSays(t, repo, "later")
	lines = append(lines, substackAnswer(4, "1-1", "later"))
	writeGateDoc(t, repo, doc, substackGateDoc(true, lines...))
	if got := stop(); got.Decision != "" {
		t.Errorf("stop after 1-1 was answered: %+v", got)
	}
	writeGateDoc(t, repo, doc, strings.Replace(substackGateDoc(true, lines...), "- [ ] T2 ", "- [x] T2 ", 1))
	want := strings.ReplaceAll(wantSubstackAsk, "1-1", "2-2")
	if got := stop(); got.Decision != "block" || !strings.HasSuffix(got.Reason, want) {
		t.Errorf("stop once every task is done: %+v", got)
	}
}

func TestStopNeverAsksWithoutPublishBySubstackOrWithThePlanGateOptedOut(t *testing.T) {
	done := func(src string) string { return strings.Replace(src, "- [ ] T1 ", "- [x] T1 ", 1) }
	for name, src := range map[string]string{
		"publish: end":      strings.Replace(substackGateDoc(true, approval(2, "si, stacked")), "slices:\n", "publish: end\nslices:\n", 1),
		"publish: slice":    strings.Replace(substackGateDoc(true, approval(2, "si, stacked")), "slices:\n", "publish: slice\nslices:\n", 1),
		"without substacks": done(withLog("stacked", approval(2, "si, stacked"))),
		"opted out":         substackGateDoc(true, approval(2, "si, stacked")),
	} {
		t.Run(name, func(t *testing.T) {
			repo, doc := gateRepo(t, "")
			userSays(t, repo, "si, stacked")
			writeGateDoc(t, repo, doc, src)
			if name == "opted out" {
				optOutOfThePlanGate(t)
			}
			if got := runStop(t, map[string]any{"session_id": "s1", "cwd": repo, "last_assistant_message": "Done."}); got.Decision != "" {
				t.Errorf("stop with T1 done: %+v", got)
			}
		})
	}
}

// A slice branch started at the default branch's tip answers only for its own commits: what the default
// branch already holds (a squash-merged earlier slice, a bot's bump) raises nothing the reply must declare.
func TestStopIgnoresRaisedPathsTheDefaultBranchAlreadyHolds(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", approvedReply)
	gitIn(t, repo, "switch", "-q", "main")
	commitAuthoredBy(t, repo, dependabot, "package.json", "{}\n", "chore(deps): bump left-pad")
	commitFile(t, repo, ".github/workflows/deploy.yml", "on: push\n", "feat: slice 3 (#21)")
	gitIn(t, repo, "switch", "-q", "-c", "feat/x-4-next")
	runSessionStart(t, map[string]any{"session_id": "s1", "cwd": repo, "source": "startup"})
	if err := os.WriteFile(filepath.Join(repo, "a.go"), []byte("package a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := runStop(t, map[string]any{"session_id": "s1", "cwd": repo, "last_assistant_message": "Started slice 4.\n\nRisk: none"}); got.Decision != "" || got.SystemMessage != "" {
		t.Errorf("commits the default branch holds raised items: %+v", got)
	}
	commitFile(t, repo, "go.mod", "module x\n", "feat: add the module")
	if got := runStop(t, map[string]any{"session_id": "s1", "cwd": repo, "last_assistant_message": "Added the module.\n\nRisk: none"}); got.Decision != "block" || !strings.Contains(got.Reason, "[R5]") || !strings.Contains(got.Reason, "go.mod") || strings.Contains(got.Reason, "package.json") || strings.Contains(got.Reason, "deploy.yml") {
		t.Errorf("the branch's own go.mod commit must raise item 5, alone: %+v", got)
	}
}

// Own high-risk work made only inside a merge commit still raises its item.
func TestStopRaisesPathsAnOwnMergeCommitChanges(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", approvedReply)
	commitFile(t, repo, "a.go", "package a\n", "feat: a")
	gitIn(t, repo, "switch", "-q", "-c", "side", "main")
	commitFile(t, repo, "b.go", "package a\n", "feat: b")
	gitIn(t, repo, "switch", "-q", "feat/x")
	runSessionStart(t, map[string]any{"session_id": "s1", "cwd": repo, "source": "startup"})
	gitIn(t, repo, "merge", "-q", "--no-ff", "--no-commit", "side")
	if err := os.WriteFile(filepath.Join(repo, "go.mod"), []byte("module x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "add", "go.mod")
	gitIn(t, repo, "commit", "-q", "-m", "Merge branch side")
	if got := runStop(t, map[string]any{"session_id": "s1", "cwd": repo, "last_assistant_message": "Merged.\n\nRisk: none"}); got.Decision != "block" || !strings.Contains(got.Reason, "[R5]") || !strings.Contains(got.Reason, "go.mod") {
		t.Errorf("a merge commit's own go.mod escaped: %+v", got)
	}
}

// Merging the default branch in brings its raised paths without raising them on the branch.
func TestStopIgnoresRaisedPathsAMergeOfTheDefaultBranchBringsIn(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", approvedReply)
	commitFile(t, repo, "a.go", "package a\n", "feat: a")
	gitIn(t, repo, "switch", "-q", "main")
	commitAuthoredBy(t, repo, dependabot, "package.json", "{}\n", "chore(deps): bump left-pad")
	gitIn(t, repo, "switch", "-q", "feat/x")
	runSessionStart(t, map[string]any{"session_id": "s1", "cwd": repo, "source": "startup"})
	gitIn(t, repo, "merge", "-q", "--no-ff", "-m", "Merge branch main", "main")
	if got := runStop(t, map[string]any{"session_id": "s1", "cwd": repo, "last_assistant_message": "Merged main.\n\nRisk: none"}); got.Decision != "" || got.SystemMessage != "" {
		t.Errorf("the default branch's bump raised items through the merge: %+v", got)
	}
}

// The default branch held only by origin (local main stale) raises nothing on a slice branch at its tip.
func TestStopIgnoresPathsOnlyOriginsDefaultBranchHolds(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", approvedReply)
	gitIn(t, repo, "switch", "-q", "main")
	old := shortRef(t, repo, "HEAD")
	commitAuthoredBy(t, repo, dependabot, "package.json", "{}\n", "chore(deps): bump left-pad")
	commitFile(t, repo, ".github/workflows/deploy.yml", "on: push\n", "feat: slice 3 (#21)")
	gitIn(t, repo, "update-ref", "refs/remotes/origin/main", "HEAD")
	gitIn(t, repo, "symbolic-ref", "refs/remotes/origin/HEAD", "refs/remotes/origin/main")
	gitIn(t, repo, "switch", "-q", "-c", "feat/x-4-next")
	gitIn(t, repo, "branch", "-f", "main", old)
	runSessionStart(t, map[string]any{"session_id": "s1", "cwd": repo, "source": "startup"})
	if err := os.WriteFile(filepath.Join(repo, "a.go"), []byte("package a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := runStop(t, map[string]any{"session_id": "s1", "cwd": repo, "last_assistant_message": "Started.\n\nRisk: none"}); got.Decision != "" || got.SystemMessage != "" {
		t.Errorf("origin's default branch commits raised items: %+v", got)
	}
}

// Merging the default branch in with go.mod added in the merge itself raises go.mod alone, not what main brought.
func TestStopRaisesAnOwnMergeOfTheDefaultBranchOnlyForWhatTheMergeAdds(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", approvedReply)
	commitFile(t, repo, "a.go", "package a\n", "feat: a")
	gitIn(t, repo, "switch", "-q", "main")
	commitAuthoredBy(t, repo, dependabot, "package.json", "{}\n", "chore(deps): bump left-pad")
	gitIn(t, repo, "switch", "-q", "feat/x")
	runSessionStart(t, map[string]any{"session_id": "s1", "cwd": repo, "source": "startup"})
	gitIn(t, repo, "merge", "-q", "--no-ff", "--no-commit", "main")
	if err := os.WriteFile(filepath.Join(repo, "go.mod"), []byte("module x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "add", "go.mod")
	gitIn(t, repo, "commit", "-q", "-m", "Merge branch main")
	got := runStop(t, map[string]any{"session_id": "s1", "cwd": repo, "last_assistant_message": "Merged.\n\nRisk: none"})
	if got.Decision != "block" || !strings.Contains(got.Reason, "[R5]") || !strings.Contains(got.Reason, "go.mod") || strings.Contains(got.Reason, "package.json") {
		t.Errorf("want an R5 block naming go.mod only: %+v", got)
	}
}

// A file both sides changed and merged cleanly answers to the branch's own declaration.
func TestStopAcceptsAMergedFileTheBranchsDeclarationCovers(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", approvedReply)
	pkg := func(a, b int) string {
		return fmt.Sprintf("{\n\"a\": %d,\n\"x\": 0,\n\"y\": 0,\n\"z\": 0,\n\"b\": %d\n}\n", a, b)
	}
	gitIn(t, repo, "switch", "-q", "main")
	commitFile(t, repo, "package.json", pkg(1, 1), "chore: pkg")
	gitIn(t, repo, "switch", "-q", "feat/x")
	gitIn(t, repo, "merge", "-q", "--ff-only", "main")
	runSessionStart(t, map[string]any{"session_id": "s1", "cwd": repo, "source": "startup"})
	gitIn(t, repo, "switch", "-q", "main")
	commitAuthoredBy(t, repo, dependabot, "package.json", pkg(2, 1), "chore(deps): bump a")
	gitIn(t, repo, "switch", "-q", "feat/x")
	commitFile(t, repo, "package.json", pkg(1, 2), "feat: bump b\n\nRisk: item 5 (dependency bump)")
	gitIn(t, repo, "merge", "-q", "--no-ff", "-m", "Merge branch main", "main")
	if got := runStop(t, map[string]any{"session_id": "s1", "cwd": repo, "last_assistant_message": "Merged main.\n\nRisk: none"}); got.Decision != "" {
		t.Errorf("the branch's trailer declares the merged package.json: %+v", got)
	}
}
