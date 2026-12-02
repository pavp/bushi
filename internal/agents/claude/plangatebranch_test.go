package claude

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pavp/bushi/internal/zones"
)

const releasePhrase = "bushi release"

func TestAFreelyNamedSliceBranchKeepsThePlanGate(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", "si, stacked")
	gitIn(t, repo, "switch", "-q", "-c", "feat/x-farewell")
	grown := addTask3(withLog("stacked", approval(2, "si, stacked")))
	writeGateDoc(t, repo, doc, strings.Replace(grown, "  - 2 two T2\n", "  - 2 two T2,T3\n", 1))
	if got := refused(t, repo); !strings.Contains(got, "changed since the user approved it") {
		t.Errorf("after adding T3 on a freely named branch: %q", got)
	}
	userSays(t, repo, "si, agrega T3")
	writeGateDoc(t, repo, doc, strings.Replace(grown, "  - 2 two T2\n", "  - 2 two T2,T3\n", 1)+approval(3, "si, agrega T3")+"\n")
	if got := refused(t, repo); got != "" {
		t.Errorf("after the user's yes typed on that branch: %q", got)
	}
}

func TestABranchBornFromTheTaskBranchWaitsWithThePlan(t *testing.T) {
	for _, c := range []struct {
		name  string
		steps [][]string
	}{
		{"switch -c from the task branch", [][]string{{"switch", "-q", "-c", "other"}}},
		{"switch -c with the base as start point", [][]string{{"switch", "-q", "-c", "other", "main"}}},
		{"through the base", [][]string{{"switch", "-q", "main"}, {"switch", "-q", "-c", "other"}}},
		{"git branch from the task branch", [][]string{{"branch", "other"}, {"switch", "-q", "other"}}},
	} {
		t.Run(c.name, func(t *testing.T) {
			repo, _ := gateRepo(t, "")
			for _, s := range c.steps {
				gitIn(t, repo, s...)
			}
			if got := refused(t, repo); !strings.Contains(got, "waits for the user's approval") || !strings.Contains(got, releasePhrase) {
				t.Errorf("refusal %q", got)
			}
		})
	}
}

func TestAnUnrelatedBranchPasses(t *testing.T) {
	for _, c := range []struct {
		name  string
		steps [][]string
	}{
		{"made from the base long before, entered from the task branch", [][]string{{"old", "branch", "fix/y", "main"}, {"switch", "-q", "fix/y"}}},
		{"made in a new worktree from the base", nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			repo, _ := gateRepo(t, "")
			where := repo
			if c.steps == nil {
				where = filepath.Join(t.TempDir(), "wt")
				gitIn(t, repo, "worktree", "add", "-q", "-b", "fix/y", where, "main")
			}
			for _, s := range c.steps {
				if s[0] == "old" {
					// A reflog entry an hour older than the checkout that enters the branch.
					cmd := exec.Command("git", append([]string{"-C", repo}, s[1:]...)...)
					cmd.Env = append(os.Environ(), "GIT_COMMITTER_DATE=@"+strconv.FormatInt(time.Now().Add(-time.Hour).Unix(), 10)+" +0000")
					if out, err := cmd.CombinedOutput(); err != nil {
						t.Fatalf("git %v: %v %s", s, err, out)
					}
					continue
				}
				gitIn(t, repo, s...)
			}
			if got := editRefusal(t, where, "Edit", filepath.Join(where, "a.go")); got != "" {
				t.Errorf("refusal %q", got)
			}
		})
	}
}

func TestTheDefaultBranchAndADetachedHeadAreNeverBound(t *testing.T) {
	repo, doc := gateRepo(t, "")
	gitIn(t, repo, "switch", "-q", "main")
	writeGateDoc(t, repo, doc, withLog(""))
	if got := refused(t, repo); got != "" {
		t.Errorf("on the default branch after a document write: %q", got)
	}
	gitIn(t, repo, "switch", "-q", "--detach", "feat/x")
	writeGateDoc(t, repo, doc, withLog(""))
	if got := refused(t, repo); got != "" {
		t.Errorf("on a detached HEAD after a document write: %q", got)
	}
}

func TestALinkedWorktreeFindsThePlanInTheMainCheckout(t *testing.T) {
	repo, doc := gateRepo(t, "")
	named := filepath.Join(t.TempDir(), "named")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/x-2-two", named, "feat/x")
	if got := editRefusal(t, named, "Edit", filepath.Join(named, "a.go")); !strings.Contains(got, "waits for the user's approval") || !strings.Contains(got, filepath.Join(".bushi", "tasks", "x.md")) {
		t.Errorf("a slice branch named by the convention: %q", got)
	}
	free := filepath.Join(t.TempDir(), "free")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "two", free, "main")
	raw := withLog("")
	writeGateDocFrom(t, free, doc, raw)
	if got := editRefusal(t, free, "Edit", filepath.Join(free, "a.go")); !strings.Contains(got, "waits for the user's approval") {
		t.Errorf("a freely named branch whose worktree wrote the document: %q", got)
	}
}

func TestANewSessionOnABoundBranchIsGatedAndCanApprove(t *testing.T) {
	repo, doc := gateRepo(t, "")
	gitIn(t, repo, "switch", "-q", "-c", "two")
	writeGateDoc(t, repo, doc, withLog(""))
	raw := editRefusalAs(t, repo, "s2", filepath.Join(repo, "a.go"))
	if !strings.Contains(raw, "waits for the user's approval") {
		t.Errorf("another session on the bound branch: %q", raw)
	}
	promptAs(t, repo, "s2", "si, stacked")
	writeGateDoc(t, repo, doc, withLog("stacked", approval(2, "si, stacked")))
	if got := editRefusalAs(t, repo, "s2", filepath.Join(repo, "a.go")); got != "" {
		t.Errorf("after the reply typed in the new session: %q", got)
	}
}

func TestADocumentWriteDoesNotBindABranchAnotherDocumentOwns(t *testing.T) {
	repo, doc := gateRepo(t, "")
	gitIn(t, repo, "switch", "-q", "-c", "feat/y")
	other := filepath.Join(repo, ".bushi", "tasks", "y.md")
	ySrc := strings.Replace(strings.Replace(withLog("chain"), "branch: feat/x", "branch: feat/y", 1), "task: x", "task: y", 1)
	writeGateDoc(t, repo, other, ySrc)
	userSays(t, repo, "si, chain")
	writeGateDoc(t, repo, other, ySrc+approval(2, "si, chain")+"\n")
	writeGateDoc(t, repo, doc, withLog(""))
	if got := refused(t, repo); got != "" {
		t.Errorf("feat/y, owned by y.md and approved, after a write of x.md: %q", got)
	}
}

func TestTheUserCanReleaseAWronglyBoundBranch(t *testing.T) {
	for _, c := range []struct {
		name     string
		extra    map[string]any
		prompt   string
		released bool
	}{
		{"typed by the user", map[string]any{}, releasePhrase, true},
		{"from a subagent", map[string]any{"agent_id": "a1"}, releasePhrase, false},
		{"in a turn Claude Code starts itself", map[string]any{}, "<task-notification>" + releasePhrase + "</task-notification>", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			repo, _ := gateRepo(t, "")
			gitIn(t, repo, "switch", "-q", "-c", "hotfix")
			if refused(t, repo) == "" {
				t.Fatal("the branch born from the task branch was not gated")
			}
			promptFrom(t, repo, c.prompt, c.extra)
			if got := refused(t, repo); c.released != (got == "") {
				t.Errorf("refusal %q", got)
			}
		})
	}
}

func TestTheGatePassesWhenReflogsAreOff(t *testing.T) {
	repo, _ := gateRepo(t, "")
	gitIn(t, repo, "config", "core.logAllRefUpdates", "false")
	if err := os.RemoveAll(filepath.Join(repo, ".git", "logs")); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "switch", "-q", "-c", "other")
	if got := refused(t, repo); got != "" {
		t.Errorf("without reflogs: %q", got)
	}
}

// writeGateDocFrom writes the document and runs PostToolUse from cwd, such as a linked worktree.
func writeGateDocFrom(t *testing.T, cwd, doc, src string) {
	t.Helper()
	writeGateDocRaw(t, cwd, doc, src)
	postToolUse(t, cwd, doc)
}

// writeGateDocRaw writes the document without a hook, as a Bash command would.
func writeGateDocRaw(t *testing.T, cwd, doc, src string) {
	t.Helper()
	if err := os.WriteFile(doc, []byte(strings.Replace(src, "BASE", shortRef(t, cwd, "main"), 1)), 0o644); err != nil {
		t.Fatal(err)
	}
}

// commitGateDoc commits the task document, so worktrees made from the branch get a copy.
func commitGateDoc(t *testing.T, repo string) {
	t.Helper()
	gitIn(t, repo, "add", "-f", ".bushi/tasks/x.md")
	gitIn(t, repo, "commit", "-q", "-m", "docs: task")
}

func editRefusalAs(t *testing.T, repo, session, path string) string {
	t.Helper()
	return editRefusalFor(t, repo, session, "Edit", path)
}

func promptAs(t *testing.T, repo, session, prompt string) {
	t.Helper()
	promptFrom(t, repo, prompt, map[string]any{"session_id": session})
}

func TestAWriterLaunchOnABranchBornFromTheTaskBranchNamesItsDocument(t *testing.T) {
	repo, _ := gateRepo(t, "")
	gitIn(t, repo, "switch", "-q", "-c", "other")
	if got := launchDecision(t, repo, "bushi-writer", "T1\n\n## Edit surfaces\na.go\n"); !strings.Contains(got, "x.md") {
		t.Errorf("a writer launch without the task document: %q", got)
	}
}

// Probes from the independent check of the branch resolver.

func TestALinkedWorktreeWithItsOwnDocumentUsesIt(t *testing.T) {
	repo, doc := gateRepo(t, "")
	commitGateDoc(t, repo)
	approve(t, repo, doc, "stacked", "si, stacked")
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/x-2-two", wt, "feat/x")
	wdoc := filepath.Join(wt, ".bushi", "tasks", "x.md")
	writeGateDocFrom(t, wt, wdoc, addTask3(withLog("stacked", approval(2, "si, stacked"))))
	if got := editRefusal(t, wt, "Edit", filepath.Join(wt, "a.go")); !strings.Contains(got, "changed since the user approved it") {
		t.Errorf("the worktree's own changed copy: %q", got)
	}
	if got := gateDocument(wt); got != realPath(wdoc) {
		t.Errorf("gateDocument = %q, want the worktree's copy", got)
	}
}

func TestALinkedWorktreeCopyOfAnApprovedPlanPasses(t *testing.T) {
	repo, doc := gateRepo(t, "")
	commitGateDoc(t, repo)
	approve(t, repo, doc, "stacked", "si, stacked")
	gitIn(t, repo, "commit", "-q", "-am", "docs: approval")
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/x-2-two", wt, "feat/x")
	if got := editRefusal(t, wt, "Edit", filepath.Join(wt, "a.go")); got != "" {
		t.Errorf("the worktree's unchanged copy of the approved plan: %q", got)
	}
}

func TestASliceCutFromTheBaseByAnyRefNameInherits(t *testing.T) {
	for _, start := range []string{"origin/main", "refs/heads/main", "refs/remotes/origin/main"} {
		t.Run(start, func(t *testing.T) {
			repo, _ := gateRepo(t, "")
			gitIn(t, repo, "update-ref", "refs/remotes/origin/main", "main")
			gitIn(t, repo, "switch", "-q", "-c", "s2", start)
			if got := refused(t, repo); !strings.Contains(got, "waits for the user's approval") {
				t.Errorf("refusal %q", got)
			}
		})
	}
}

func TestAHotfixFromTheBaseLongAfterLeavingTheTaskBranchPasses(t *testing.T) {
	repo, _ := gateRepo(t, "")
	cmd := exec.Command("git", "-C", repo, "switch", "-q", "main")
	cmd.Env = append(os.Environ(), "GIT_COMMITTER_DATE=@"+strconv.FormatInt(time.Now().Add(-5*time.Hour).Unix(), 10)+" +0000")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	gitIn(t, repo, "switch", "-q", "-c", "hotfix")
	if got := refused(t, repo); got != "" {
		t.Errorf("a hotfix made from the base 5 hours after leaving the task branch: %q", got)
	}
}

func TestANullGateStateIsRepaired(t *testing.T) {
	repo, doc := gateRepo(t, "")
	file, _ := planGateFile(repo)
	if err := os.WriteFile(file, []byte("null"), 0o644); err != nil {
		t.Fatal(err)
	}
	writeGateDoc(t, repo, doc, withLog(""))
	if got := refused(t, repo); !strings.Contains(got, "waits for the user's approval") {
		t.Errorf("after a write over a null state: %q", got)
	}
}

func TestAStaleDocumentIsMeasuredInTheWorktreeThatEdits(t *testing.T) {
	repo, doc := gateRepo(t, "")
	dir, _ := configDir()
	if _, err := zones.Record(dir, zones.Observation{Time: time.Now(), Session: "s1", Zone: zones.High}); err != nil {
		t.Fatal(err)
	}
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/x-2-two", wt, "feat/x")
	if err := os.WriteFile(filepath.Join(wt, "a.go"), []byte("package a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// The main checkout's own source edits are older than the document; only the worktree's is newer.
	if err := filepath.WalkDir(repo, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() && (d.Name() == ".git" || d.Name() == ".bushi") {
			return filepath.SkipDir
		}
		if !d.IsDir() {
			touch(t, p, time.Now().Add(-2*time.Hour))
		}
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	touch(t, doc, time.Now().Add(-time.Hour))
	if got := launchDecision(t, wt, "bushi-writer", "Spec: .bushi/tasks/x.md, T1.\n\n## Edit surfaces\na.go\n"); !strings.Contains(got, "zone high") {
		t.Errorf("a document older than the worktree's edit: %q", got)
	}
}

// Probes from the second independent check of the branch resolver.

// approvedReply is the reply the plan in these tests was approved with.
const approvedReply = "si, stacked"

// grownPlan is the approved plan with T3 added to slice 2.
func grownPlan() string {
	return strings.Replace(addTask3(withLog("stacked", approval(2, approvedReply))), "  - 2 two T2\n", "  - 2 two T2,T3\n", 1)
}

// F1 core, change written by Bash (no PostToolUse) on the named slice branch.
func TestALinkedWorktreeCopyChangedByBashOnASliceBranchWaits(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", approvedReply)
	commitGateDoc(t, repo)
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/x-2-two", wt, "feat/x")
	wdoc := filepath.Join(wt, ".bushi", "tasks", "x.md")
	writeGateDocRaw(t, wt, wdoc, grownPlan())
	if got := refused(t, wt); !strings.Contains(got, "changed since the user approved it") {
		t.Errorf("worktree copy changed by Bash: %q", got)
	}
}

// F1 core via Edit, named slice branch; then the user approves in the worktree and it passes.
func TestALinkedWorktreeCopyChangedByEditWaitsForTheUsersYesThere(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", approvedReply)
	commitGateDoc(t, repo)
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/x-2-two", wt, "feat/x")
	wdoc := filepath.Join(wt, ".bushi", "tasks", "x.md")
	if gd := gateDocument(wt); gd != realPath(wdoc) {
		t.Errorf("gate document %q, want the worktree's copy", gd)
	}
	writeGateDocFrom(t, wt, wdoc, grownPlan())
	if got := refused(t, wt); !strings.Contains(got, "changed since the user approved it") || !strings.Contains(got, ".bushi/tasks/x.md") {
		t.Fatalf("worktree copy changed by Edit: %q", got)
	}
	if got := refused(t, repo); got != "" {
		t.Errorf("main checkout's unchanged approved plan: %q", got)
	}
	userSays(t, wt, "si, agrega T3 al plan")
	writeGateDocFrom(t, wt, wdoc, grownPlan()+approval(3, "si, agrega T3 al plan")+"\n")
	if got := refused(t, wt); got != "" {
		t.Errorf("after the user's yes in the worktree: %q", got)
	}
}

// F1 on a freely named branch bound to the main document before the worktree got it;
// the user's yes typed in the worktree approves the copy and leaves the main document and its binding alone.
func TestALinkedWorktreeCopyOnABranchBoundToTheMainDocumentWaitsWhenChanged(t *testing.T) {
	repo, doc, wt, wdoc := boundWorktree(t)
	if _, err := os.Stat(wdoc); err != nil {
		t.Fatal(err)
	}
	if gd := gateDocument(wt); gd != realPath(wdoc) {
		t.Errorf("gate document %q, want the worktree's copy %q", gd, realPath(wdoc))
	}
	before, _ := os.ReadFile(doc)
	writeGateDocFrom(t, wt, wdoc, grownPlan())
	if got := refused(t, wt); !strings.Contains(got, "changed since the user approved it") {
		t.Fatalf("worktree copy on a bound free branch changed by Edit: %q (gate document %q)", got, gateDocument(wt))
	}
	if got := refused(t, repo); got != "" {
		t.Errorf("main checkout's unchanged approved plan: %q", got)
	}
	userSays(t, wt, "si, agrega T3 al plan")
	writeGateDocFrom(t, wt, wdoc, grownPlan()+approval(3, "si, agrega T3 al plan")+"\n")
	if got := refused(t, wt); got != "" {
		t.Errorf("after the user's yes in the worktree: %q", got)
	}
	if after, _ := os.ReadFile(doc); string(before) != string(after) {
		t.Errorf("the main document changed")
	}
	st := gateState(t, repo)
	if b := st[realPath(wdoc)].Branches; len(b) != 0 {
		t.Errorf("the copy took a binding: %v", b)
	}
	if !strings.Contains(strings.Join(st[realPath(doc)].Branches, ","), "free") {
		t.Errorf("the main document lost its binding: %+v", st[realPath(doc)])
	}
}

func TestAnUnchangedLinkedWorktreeCopyOnABoundBranchPasses(t *testing.T) {
	repo, doc, wt, _ := boundWorktree(t)
	if st := gateState(t, repo); !strings.Contains(strings.Join(st[realPath(doc)].Branches, ","), "free") {
		t.Fatalf("free is not bound to the main document: %+v", st)
	}
	if got := refused(t, wt); got != "" {
		t.Errorf("unchanged copy on a bound branch: %q", got)
	}
}

func TestALinkedWorktreeCopyOnABoundBranchChangedByBashWaits(t *testing.T) {
	_, _, wt, wdoc := boundWorktree(t)
	writeGateDocRaw(t, wt, wdoc, grownPlan())
	if got := refused(t, wt); !strings.Contains(got, "changed since the user approved it") {
		t.Errorf("worktree copy on a bound branch changed by Bash: %q", got)
	}
}

func TestALinkedWorktreeCopyOnABoundBranchWithAnUnquotedApprovalWaits(t *testing.T) {
	_, _, wt, wdoc := boundWorktree(t)
	writeGateDocFrom(t, wt, wdoc, grownPlan()+approval(3, "si, agrega T3 al plan")+"\n")
	if got := refused(t, wt); !strings.Contains(got, "changed since the user approved it") {
		t.Errorf("an approval entry quoting nothing the user typed: %q", got)
	}
}

func TestABoundBranchInTheMainCheckoutReadsTheMainDocument(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", approvedReply)
	gitIn(t, repo, "switch", "-q", "-c", "free")
	writeGateDoc(t, repo, doc, withLog("stacked", approval(2, approvedReply)))
	if gd := gateDocument(repo); gd != realPath(doc) {
		t.Errorf("gate document %q, want %q", gd, realPath(doc))
	}
	writeGateDoc(t, repo, doc, grownPlan())
	if got := refused(t, repo); !strings.Contains(got, "changed since") {
		t.Errorf("a changed plan on a bound branch in the main checkout: %q", got)
	}
}

// F1 on a freely named branch born from the task branch inside the worktree.
func TestALinkedWorktreeCopyOnABranchBornThereWaitsWhenChanged(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", approvedReply)
	commitGateDoc(t, repo)
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "free", wt, "feat/x")
	wdoc := filepath.Join(wt, ".bushi", "tasks", "x.md")
	writeGateDocFrom(t, wt, wdoc, grownPlan())
	if got := refused(t, wt); !strings.Contains(got, "changed since the user approved it") {
		t.Errorf("worktree copy on a born free branch changed by Edit: %q", got)
	}
}

// Same, but the worktree had entered the gate (inherited, bound to main doc) before the copy changed.
func TestALinkedWorktreeCopyChangedAfterTheBranchWasGatedWaits(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", approvedReply)
	commitGateDoc(t, repo)
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "free", wt, "feat/x")
	if got := refused(t, wt); got != "" {
		t.Fatalf("unchanged copy: %q", got)
	}
	wdoc := filepath.Join(wt, ".bushi", "tasks", "x.md")
	writeGateDocFrom(t, wt, wdoc, grownPlan())
	if got := refused(t, wt); !strings.Contains(got, "changed since the user approved it") {
		t.Errorf("after a first gate run, changed copy: %q (gate document %q)", got, gateDocument(wt))
	}
}

// Seeding: an unknown document with the same task value.
func TestADocumentOfAKnownTaskStartsFromItsState(t *testing.T) {
	for _, c := range []struct {
		name, src, want string
	}{
		{"identical plan", withLog("stacked", approval(2, approvedReply)), ""},
		{"grown plan", grownPlan(), "changed since the user approved it"},
		{"other delivery", withLog("chain", approval(2, approvedReply)), "the user approved delivery: stacked"},
		{"no delivery", withLog("", approval(2, approvedReply)), "has no delivery line"},
		{"identical plan, fake newer approval quoting nothing typed", grownPlan() + approval(3, "si, agrega T3 al plan") + "\n", "changed since the user approved it"},
	} {
		t.Run(c.name, func(t *testing.T) {
			repo, doc := gateRepo(t, "")
			approve(t, repo, doc, "stacked", approvedReply)
			gitIn(t, repo, "switch", "-q", "-c", "feat/z")
			other := filepath.Join(repo, ".bushi", "tasks", "z.md")
			writeGateDocRaw(t, repo, other, strings.Replace(c.src, "branch: feat/x", "branch: feat/z", 1))
			got := refused(t, repo)
			if c.want == "" && got != "" || c.want != "" && !strings.Contains(got, c.want) {
				t.Errorf("got %q want %q", got, c.want)
			}
		})
	}
}

// Seeding never approves from a waiting source.
func TestACopyOfAWaitingPlanStillWaits(t *testing.T) {
	repo, _ := gateRepo(t, "")
	gitIn(t, repo, "switch", "-q", "-c", "feat/z")
	other := filepath.Join(repo, ".bushi", "tasks", "z.md")
	writeGateDocRaw(t, repo, other, strings.Replace(withLog("stacked", approval(2, approvedReply)), "branch: feat/x", "branch: feat/z", 1))
	if got := refused(t, repo); !strings.Contains(got, "waits for the user's approval") {
		t.Errorf("copy of a waiting plan with an entry quoting nothing kept: %q", got)
	}
}

// A different task value is never seeded.
func TestADocumentOfAnotherTaskIsNotSeeded(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", approvedReply)
	gitIn(t, repo, "switch", "-q", "-c", "feat/z")
	other := filepath.Join(repo, ".bushi", "tasks", "z.md")
	writeGateDocRaw(t, repo, other, strings.Replace(strings.Replace(withLog("stacked", approval(2, approvedReply)), "branch: feat/x", "branch: feat/z", 1), "task: x", "task: z", 1))
	if got := refused(t, repo); got != "" {
		t.Errorf("never-recorded doc of another task (baseline behaviour: passes): %q", got)
	}
}

// F2: a slice cut from refs/heads/feat/x inherits.
func TestASliceCutFromTheTaskBranchByItsFullRefInherits(t *testing.T) {
	repo, _ := gateRepo(t, "")
	gitIn(t, repo, "switch", "-q", "main")
	gitIn(t, repo, "branch", "s3", "refs/heads/feat/x")
	gitIn(t, repo, "switch", "-q", "s3")
	if got := refused(t, repo); !strings.Contains(got, "waits for the user's approval") {
		t.Errorf("refusal %q", got)
	}
}

// F3: base checkout, a commit on the base (a pull), then switch -c within 600 s still inherits.
func TestAChainThroughTheBaseWithACommitThereInherits(t *testing.T) {
	repo, _ := gateRepo(t, "")
	gitIn(t, repo, "switch", "-q", "main")
	gitIn(t, repo, "commit", "-q", "--allow-empty", "-m", "chore: pulled")
	gitIn(t, repo, "switch", "-q", "-c", "s2")
	if got := refused(t, repo); !strings.Contains(got, "waits for the user's approval") {
		t.Errorf("refusal %q", got)
	}
}

// F3: an unrelated branch between the task branch and the base breaks the chain.
func TestAnUnrelatedBranchBetweenTheTaskBranchAndTheBaseBreaksTheChain(t *testing.T) {
	repo, _ := gateRepo(t, "")
	gitIn(t, repo, "branch", "fix/y", "main")
	gitIn(t, repo, "switch", "-q", "fix/y")
	gitIn(t, repo, "switch", "-q", "main")
	gitIn(t, repo, "switch", "-q", "-c", "s2")
	if got := refused(t, repo); got != "" {
		t.Errorf("refusal %q", got)
	}
}

// boundWorktree is a linked worktree on the branch free, bound to the main checkout's approved document
// before the worktree got its own copy; it returns the main checkout, its document, the worktree and the copy.
func boundWorktree(t *testing.T) (repo, doc, wt, wdoc string) {
	t.Helper()
	repo, doc = gateRepo(t, "")
	approve(t, repo, doc, "stacked", approvedReply)
	commitGateDoc(t, repo)
	gitIn(t, repo, "switch", "-q", "-c", "free")
	writeGateDoc(t, repo, doc, withLog("stacked", approval(2, approvedReply))) // binds free to the main doc
	gitIn(t, repo, "switch", "-q", "feat/x")
	wt = filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", wt, "free")
	return repo, doc, wt, filepath.Join(wt, ".bushi", "tasks", "x.md")
}

// gateState reads the plan gate state shared by every worktree of cwd's repository.
func gateState(t *testing.T, cwd string) map[string]planApproval {
	t.Helper()
	file, _ := planGateFile(cwd)
	st, err := loadPlanGate(file)
	if err != nil {
		t.Fatal(err)
	}
	return st
}

func TestReleasingABoundBranchWithAWorktreeCopyLeavesTheCopyUnrecorded(t *testing.T) {
	_, _, wt, wdoc := boundWorktree(t)
	writeGateDocRaw(t, wt, wdoc, grownPlan())
	promptFrom(t, wt, releasePhrase, map[string]any{})
	if got := refused(t, wt); got != "" {
		t.Errorf("after the release: %q", got)
	}
	if a, ok := gateState(t, wt)[realPath(wdoc)]; ok && a.Fingerprint == "" {
		t.Errorf("the release recorded the copy without a plan: %+v", a)
	}
}

func TestReleasingABoundBranchAfterAnEditedCopyLastsPastLaterWrites(t *testing.T) {
	repo, doc, wt, wdoc := boundWorktree(t)
	writeGateDocFrom(t, wt, wdoc, grownPlan())
	if got := refused(t, wt); !strings.Contains(got, releasePhrase) {
		t.Logf("the refusal does not name the release phrase: %q", got)
	}
	promptFrom(t, wt, releasePhrase, map[string]any{})
	if got := refused(t, wt); got != "" {
		t.Errorf("after the release: %q", got)
	}
	if st := gateState(t, repo); !strings.Contains(strings.Join(st[realPath(doc)].Released, ","), "free") {
		t.Errorf("the main document does not record the release: %+v", st[realPath(doc)])
	}
	writeGateDocFrom(t, wt, wdoc, grownPlan()+"\n")
	if got := refused(t, wt); got != "" {
		t.Errorf("a document write after the release gated the branch again: %q", got)
	}
	if got := refused(t, repo); got != "" {
		t.Errorf("main checkout after the release: %q", got)
	}
}

func TestReleaseDoesNotFreeABranchItsDocumentNames(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", approvedReply)
	writeGateDoc(t, repo, doc, grownPlan())
	promptFrom(t, repo, releasePhrase, map[string]any{})
	if got := refused(t, repo); !strings.Contains(got, "changed since the user approved it") {
		t.Errorf("the release freed the branch its document names: %q", got)
	}
}
