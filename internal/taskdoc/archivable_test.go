package taskdoc

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	full := append([]string{"-C", dir, "-c", "user.email=t@example.com", "-c", "user.name=t", "-c", "commit.gpgsign=false"}, args...)
	out, err := exec.Command("git", full...).CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// commitOn adds a commit on a new branch of repo.
func commitOn(t *testing.T, repo, branch, file string) string {
	t.Helper()
	gitIn(t, repo, "switch", "-q", "-c", branch)
	if err := os.WriteFile(filepath.Join(repo, file), []byte(file), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn(t, repo, "add", file)
	gitIn(t, repo, "commit", "-q", "-m", "work "+file)
	return gitIn(t, repo, "rev-parse", "--short", "HEAD")
}

// archiveDoc writes a document whose Tasks section holds the given lines, in no particular grammar.
func archiveDoc(t *testing.T, repo, frontmatter string, tasks ...string) string {
	t.Helper()
	path := filepath.Join(repo, Dir, "x.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	doc := "---\n" + frontmatter + "---\n\n## Tasks\n\n" + strings.Join(tasks, "\n") + "\n"
	if err := os.WriteFile(path, []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

const featFront = "task: x\nbranch: feat/x\nbase: main\n"

func closedTask(sha string) string {
	return "- [x] T1 S1 work: did it. Route: inline. Commit " + sha + "."
}

// fakeGH puts a gh on PATH that records its arguments and prints out; it returns the record's path.
func fakeGH(t *testing.T, out string, exit int) string {
	t.Helper()
	bin, log := t.TempDir(), filepath.Join(t.TempDir(), "gh.log")
	script := "#!/bin/sh\necho \"$@\" >> " + log + "\nprintf '%s' '" + out + "'\nexit " + string(rune('0'+exit)) + "\n"
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return log
}

// withoutGH leaves only git on PATH.
func withoutGH(t *testing.T) {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	if err := os.Symlink(git, filepath.Join(bin, "git")); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin)
}

func decide(t *testing.T, repo, path string, dropped bool) ArchiveDecision {
	t.Helper()
	d, err := CanArchive(repo, path, dropped)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func wantRefusal(t *testing.T, d ArchiveDecision, wants ...string) {
	t.Helper()
	if d.Archivable {
		t.Fatalf("archivable, want a refusal: %+v", d)
	}
	if d.Next == "" {
		t.Errorf("refusal %q names no next step", d.Reason)
	}
	for _, w := range wants {
		if !strings.Contains(d.Reason+" "+d.Next, w) {
			t.Errorf("refusal %q / %q lacks %q", d.Reason, d.Next, w)
		}
	}
}

func TestArchivableWhenEveryCitedCommitIsInTheBase(t *testing.T) {
	repo := committedRepo(t)
	sha := commitOn(t, repo, "feat/x", "a.txt")
	gitIn(t, repo, "switch", "-q", "main")
	gitIn(t, repo, "merge", "-q", "--no-ff", "-m", "merge", "feat/x")
	path := archiveDoc(t, repo, featFront, closedTask(sha))
	d := decide(t, repo, path, false)
	if !d.Archivable || d.Next != "" || !strings.Contains(d.Reason, "main") {
		t.Errorf("decision = %+v", d)
	}
}

func TestDroppedTasksCountAsClosedAndCommitListsAreRead(t *testing.T) {
	repo := committedRepo(t)
	a := commitOn(t, repo, "feat/x", "a.txt")
	gitIn(t, repo, "switch", "-q", "main")
	gitIn(t, repo, "merge", "-q", "--ff-only", "feat/x")
	path := archiveDoc(t, repo, featFront,
		"- [x] T1 S1 work: did it. Route: inline. Commits "+a+", "+a+".",
		"- [-] T2 S1 more: never built. Route: inline.")
	if d := decide(t, repo, path, false); !d.Archivable {
		t.Errorf("decision = %+v", d)
	}
}

func TestOpenAndParkedTasksRefuseByID(t *testing.T) {
	repo := committedRepo(t)
	sha := commitOn(t, repo, "feat/x", "a.txt")
	gitIn(t, repo, "switch", "-q", "main")
	gitIn(t, repo, "merge", "-q", "--ff-only", "feat/x")
	path := archiveDoc(t, repo, featFront, closedTask(sha),
		"- [ ] T2 S1 next: later. Route: inline.",
		"- [?] T3 S1 ask: waits. Route: inline.")
	d := decide(t, repo, path, false)
	wantRefusal(t, d, "T2, T3")
}

func TestNoCitedCommitRefusesEvenWhenTheBranchTipIsInTheBase(t *testing.T) {
	repo := committedRepo(t)
	gitIn(t, repo, "branch", "feat/x")
	path := archiveDoc(t, repo, featFront,
		"- [x] T1 S1 check: only ran it. Route: inline. No commit: evidence L2.")
	wantRefusal(t, decide(t, repo, path, false), "cites a commit")
}

func TestCitedCommitOutsideTheBaseNeedsAMergedPullRequest(t *testing.T) {
	repo := committedRepo(t)
	sha := commitOn(t, repo, "feat/x", "a.txt")
	gitIn(t, repo, "switch", "-q", "main")
	gitIn(t, repo, "merge", "-q", "--squash", "feat/x")
	gitIn(t, repo, "commit", "-q", "-m", "squash")
	path := archiveDoc(t, repo, featFront, closedTask(sha))

	log := fakeGH(t, `[{"number":7,"isCrossRepository":false}]`, 0)
	d := decide(t, repo, path, false)
	if !d.Archivable || !strings.Contains(d.Reason, "#7") || !strings.Contains(d.Reason, sha) {
		t.Errorf("decision = %+v", d)
	}
	if got, _ := os.ReadFile(log); !strings.Contains(string(got), "pr list --head=feat/x --state merged") {
		t.Errorf("gh was run as %q", got)
	}
}

func TestSquashMergeRefusals(t *testing.T) {
	repo := committedRepo(t)
	sha := commitOn(t, repo, "feat/x", "a.txt")
	gitIn(t, repo, "switch", "-q", "main")
	path := archiveDoc(t, repo, featFront, closedTask(sha))

	cases := []struct {
		name, out string
		exit      int
		wants     []string
	}{
		{"no merged pull request", "[]", 0, []string{sha, "no merged pull request", "feat/x"}},
		{"only a fork's", `[{"number":3,"isCrossRepository":true}]`, 0, []string{"no merged pull request"}},
		{"gh fails", "", 1, []string{sha, "no answer", "gh auth login"}},
		{"gh prints garbage", "not json", 0, []string{"no answer"}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			fakeGH(t, c.out, c.exit)
			wantRefusal(t, decide(t, repo, path, false), c.wants...)
		})
	}

	t.Run("gh missing", func(t *testing.T) {
		withoutGH(t)
		wantRefusal(t, decide(t, repo, path, false), sha, "gh is not installed", "main")
	})
}

func TestSlicesBranchesOfTheDocumentAreAskedAbout(t *testing.T) {
	repo := committedRepo(t)
	sha := commitOn(t, repo, "feat/x-2-slice", "a.txt")
	gitIn(t, repo, "switch", "-q", "main")
	gitIn(t, repo, "branch", "feat/xy")
	path := archiveDoc(t, repo, featFront, closedTask(sha))
	log := fakeGH(t, "[]", 0)
	wantRefusal(t, decide(t, repo, path, false), "feat/x, feat/x-2-slice")
	if got, _ := os.ReadFile(log); strings.Contains(string(got), "feat/xy") {
		t.Errorf("gh asked about a branch the document does not own: %q", got)
	}
}

func TestGoneBaseFallsBackToOriginThenTheDefaultBranch(t *testing.T) {
	repo := committedRepo(t)
	sha := commitOn(t, repo, "feat/x", "a.txt")
	gitIn(t, repo, "switch", "-q", "main")
	gitIn(t, repo, "merge", "-q", "--ff-only", "feat/x")

	gone := archiveDoc(t, repo, "task: x\nbranch: feat/x\nbase: release\n", closedTask(sha))
	if d := decide(t, repo, gone, false); !d.Archivable || !strings.Contains(d.Reason, "main") {
		t.Errorf("gone base: %+v", d)
	}

	// origin's copy of the base wins over the default branch when no local branch exists.
	gitIn(t, repo, "update-ref", "refs/remotes/origin/next", "main")
	gitIn(t, repo, "reset", "-q", "--hard", "main~1")
	origin := archiveDoc(t, repo, "task: x\nbranch: feat/x\nbase: next\n", closedTask(sha))
	if d := decide(t, repo, origin, false); !d.Archivable || !strings.Contains(d.Reason, "origin/next") {
		t.Errorf("origin base: %+v", d)
	}
}

func TestOtherWorktreeRefusesButThisOneDoesNot(t *testing.T) {
	repo := committedRepo(t)
	sha := commitOn(t, repo, "feat/x", "a.txt")
	gitIn(t, repo, "switch", "-q", "main")
	gitIn(t, repo, "merge", "-q", "--ff-only", "feat/x")
	path := archiveDoc(t, repo, featFront, closedTask(sha))

	// checked out here: allowed.
	gitIn(t, repo, "switch", "-q", "feat/x")
	if d := decide(t, repo, path, false); !d.Archivable {
		t.Errorf("checked out here: %+v", d)
	}

	gitIn(t, repo, "switch", "-q", "main")
	wt := filepath.Join(t.TempDir(), "other")
	gitIn(t, repo, "worktree", "add", "-q", wt, "feat/x")
	d := decide(t, repo, path, false)
	wantRefusal(t, d, "feat/x", realPath(wt), "git worktree remove")

	// from inside the other worktree the main checkout is the other one, but the branch is here.
	if d := decide(t, wt, path, false); !d.Archivable {
		t.Errorf("checked out in the worktree asked from: %+v", d)
	}
}

func TestOtherWorktreeOnASliceBranchRefusesAndAnUnrelatedBranchDoesNot(t *testing.T) {
	repo := committedRepo(t)
	sha := commitOn(t, repo, "feat/x", "a.txt")
	gitIn(t, repo, "switch", "-q", "main")
	gitIn(t, repo, "merge", "-q", "--ff-only", "feat/x")
	gitIn(t, repo, "branch", "feat/x-2-slice")
	gitIn(t, repo, "branch", "feat/xy")
	path := archiveDoc(t, repo, featFront, closedTask(sha))

	gitIn(t, repo, "worktree", "add", "-q", filepath.Join(t.TempDir(), "unrelated"), "feat/xy")
	if d := decide(t, repo, path, false); !d.Archivable {
		t.Errorf("unrelated worktree: %+v", d)
	}
	wt := filepath.Join(t.TempDir(), "slice")
	gitIn(t, repo, "worktree", "add", "-q", wt, "feat/x-2-slice")
	wantRefusal(t, decide(t, repo, path, false), "feat/x-2-slice")
}

func TestDroppedArchivesUnmergedButNotFromAnotherWorktree(t *testing.T) {
	repo := committedRepo(t)
	sha := commitOn(t, repo, "feat/x", "a.txt")
	gitIn(t, repo, "switch", "-q", "main")
	path := archiveDoc(t, repo, featFront, closedTask(sha), "- [ ] T2 S1 open: never. Route: inline.")
	withoutGH(t)

	d := decide(t, repo, path, true)
	if !d.Archivable || !strings.Contains(d.Reason, "dropped") {
		t.Errorf("dropped: %+v", d)
	}
	wt := filepath.Join(t.TempDir(), "other")
	gitIn(t, repo, "worktree", "add", "-q", wt, "feat/x")
	wantRefusal(t, decide(t, repo, path, true), "feat/x", realPath(wt))
}

func TestAnInvalidOldDocumentIsStillDecided(t *testing.T) {
	repo := committedRepo(t)
	sha := commitOn(t, repo, "feat/x", "a.txt")
	gitIn(t, repo, "switch", "-q", "main")
	gitIn(t, repo, "merge", "-q", "--ff-only", "feat/x")
	path := filepath.Join(repo, Dir, "old.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	doc := "---\nbranch: feat/x\nbase: main\nmilestone: M3\n---\nno sections at all\n- [x] T1 S1 work: done. Route: inline. Commit " + sha + "\n"
	if err := os.WriteFile(path, []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	if d := decide(t, repo, path, false); !d.Archivable {
		t.Errorf("decision = %+v", d)
	}
}

func TestCanArchiveChangesNothing(t *testing.T) {
	repo := committedRepo(t)
	sha := commitOn(t, repo, "feat/x", "a.txt")
	gitIn(t, repo, "switch", "-q", "main")
	gitIn(t, repo, "merge", "-q", "--ff-only", "feat/x")
	path := archiveDoc(t, repo, featFront, closedTask(sha))
	before := gitIn(t, repo, "for-each-ref") + gitIn(t, repo, "status", "--porcelain")
	src, _ := os.ReadFile(path)
	decide(t, repo, path, false)
	after := gitIn(t, repo, "for-each-ref") + gitIn(t, repo, "status", "--porcelain")
	now, _ := os.ReadFile(path)
	if before != after || string(src) != string(now) {
		t.Error("CanArchive changed the repository or the document")
	}
	if _, err := os.Stat(filepath.Join(repo, Dir, "archive")); err == nil {
		t.Error("CanArchive created an archive folder")
	}
}

func TestCanArchiveErrorsOnAnUnreadableDocument(t *testing.T) {
	repo := committedRepo(t)
	if _, err := CanArchive(repo, filepath.Join(repo, "missing.md"), false); err == nil {
		t.Error("no error for a missing document")
	}
}
