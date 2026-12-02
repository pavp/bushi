package evidence

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func git(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@e", "-c", "user.name=t"}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
}

// pruneRepo returns a repository on feat/cur with these branches: feat/cur, feat/open, feat/x and its
// slice feat/x-2-y unmerged, and feat/done merged into main with a merge commit.
func pruneRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	git(t, dir, "commit", "-q", "--allow-empty", "-m", "base")
	for _, b := range []string{"feat/done", "feat/open", "feat/x", "feat/x-2-y", "feat/cur"} {
		from := "main"
		if b == "feat/x-2-y" {
			from = "feat/x"
		}
		git(t, dir, "checkout", "-q", "-b", b, from)
		git(t, dir, "commit", "-q", "--allow-empty", "-m", b)
	}
	git(t, dir, "checkout", "-q", "main")
	git(t, dir, "merge", "-q", "--no-ff", "-m", "merge feat/done", "feat/done")
	git(t, dir, "checkout", "-q", "feat/cur")
	return dir
}

// pack writes a package with text, media and scratch under the evidence folder of the named branch folder.
func pack(t *testing.T, repo, folder string) string {
	t.Helper()
	dir := filepath.Join(repo, ".git", "bushi", "evidence", folder)
	for name, body := range map[string]string{
		"abc1234/evidence.md": "# evidence\n", "abc1234/pr-block.md": "block\n", "abc1234/notes.txt": "notes\n",
		"abc1234/shot.png": strings.Repeat("x", 2048), "abc1234/walk.WEBM": "v", "abc1234/scratch/build/out.bin": "bin",
	} {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// age sets the modification time of dir and everything under it to days ago.
func age(t *testing.T, dir string, days int) {
	t.Helper()
	when := time.Now().Add(-time.Duration(days) * 24 * time.Hour)
	err := filepath.WalkDir(dir, func(p string, _ os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		return os.Chtimes(p, when, when)
	})
	if err != nil {
		t.Fatal(err)
	}
}

func entry(t *testing.T, r PruneReport, name string) PruneEntry {
	t.Helper()
	for _, e := range r.Entries {
		if e.Name == name {
			return e
		}
	}
	t.Fatalf("no entry %s in %+v", name, r.Entries)
	return PruneEntry{}
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return err == nil
}

func TestPruneRemovesOnlyMergedAndOldGoneFolders(t *testing.T) {
	repo := pruneRepo(t)
	folders := map[string]string{}
	for _, f := range []string{"feat-cur", "feat-open", "feat-x", "feat-x-2-y", "feat-done", "gone-young", "gone-old"} {
		folders[f] = pack(t, repo, f)
	}
	for _, f := range []string{"feat-cur", "feat-open", "feat-x", "feat-x-2-y", "feat-done", "gone-old"} {
		age(t, folders[f], 40)
	}
	age(t, folders["gone-young"], 5)

	r, err := PlanPrune(repo, 30, false, false, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]bool{"feat-done": true, "gone-old": true}
	for f := range folders {
		e := entry(t, r, f)
		if e.Remove != want[f] {
			t.Errorf("%s: remove %v, want %v (%s)", f, e.Remove, want[f], e.Reason)
		}
	}
	if e := entry(t, r, "feat-done"); !strings.Contains(e.Reason, "merged into main") || e.Size < 2048 {
		t.Errorf("feat-done: %+v", e)
	}
	if e := entry(t, r, "feat-cur"); !strings.Contains(e.Reason, "current branch") {
		t.Errorf("feat-cur reason %q", e.Reason)
	}
	if e := entry(t, r, "gone-young"); !strings.Contains(e.Reason, "not older than 30 days") {
		t.Errorf("gone-young reason %q", e.Reason)
	}
	for f, dir := range folders {
		if !exists(dir) {
			t.Errorf("dry run removed %s", f)
		}
	}

	if e := entry(t, r, "feat-done"); e.Media != 2 || e.Scratch != 1 || e.Freed != 2048+1+3 || len(e.Targets) != 3 {
		t.Errorf("feat-done targets: %+v", e)
	}

	if err := r.Delete(); err != nil {
		t.Fatal(err)
	}
	for f, dir := range folders {
		for _, name := range []string{"evidence.md", "pr-block.md", "notes.txt"} {
			if !exists(filepath.Join(dir, "abc1234", name)) {
				t.Errorf("%s lost %s", f, name)
			}
		}
		for _, name := range []string{"shot.png", "walk.WEBM", "scratch"} {
			if exists(filepath.Join(dir, "abc1234", name)) == want[f] {
				t.Errorf("%s: %s exists %v after --yes, want %v", f, name, !want[f], want[f])
			}
		}
	}
	again, err := PlanPrune(repo, 30, false, false, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if e := entry(t, again, "feat-done"); e.Remove || !strings.Contains(e.Reason, "no media or scratch left") {
		t.Errorf("feat-done after prune: %+v", e)
	}
}

func TestPruneAllRemovesWholeFolders(t *testing.T) {
	repo := pruneRepo(t)
	done, open := pack(t, repo, "feat-done"), pack(t, repo, "feat-open")
	r, err := PlanPrune(repo, 30, true, false, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if e := entry(t, r, "feat-done"); !e.Remove || e.Freed != e.Size || len(e.Targets) != 0 {
		t.Errorf("feat-done: %+v", e)
	}
	if err := r.Delete(); err != nil {
		t.Fatal(err)
	}
	if exists(done) || !exists(filepath.Join(open, "abc1234", "shot.png")) {
		t.Errorf("after --all: feat-done exists %v, feat-open media exists %v", exists(done), exists(filepath.Join(open, "abc1234", "shot.png")))
	}
}

func TestPruneKeepsAGoneFolderUntilTheLimit(t *testing.T) {
	repo := pruneRepo(t)
	dir := pack(t, repo, "gone")
	age(t, dir, 10)
	if r, err := PlanPrune(repo, 30, false, false, time.Now()); err != nil || entry(t, r, "gone").Remove {
		t.Fatalf("10 days with a 30-day limit: %+v %v", r, err)
	}
	r, err := PlanPrune(repo, 7, false, false, time.Now())
	if err != nil || !entry(t, r, "gone").Remove {
		t.Fatalf("10 days with a 7-day limit: %+v %v", r, err)
	}
}

func TestPruneKeepsTheDefaultBranchAndBranchesOnlyOnTheRemote(t *testing.T) {
	repo := pruneRepo(t)
	git(t, repo, "update-ref", "refs/remotes/origin/feat/remote", "feat/open")
	git(t, repo, "update-ref", "refs/remotes/origin/feat/done", "feat/open")
	for _, f := range []string{"main", "feat-remote", "feat-done"} {
		age(t, pack(t, repo, f), 400)
	}
	r, err := PlanPrune(repo, 30, false, false, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"main", "feat-remote", "feat-done"} {
		if e := entry(t, r, f); e.Remove {
			t.Errorf("%s removable: %s", f, e.Reason)
		}
	}
}

func TestPruneRefusesSymlinks(t *testing.T) {
	repo := pruneRepo(t)
	outside := t.TempDir()
	if err := os.WriteFile(filepath.Join(outside, "keep.txt"), []byte("keep"), 0o644); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(repo, ".git", "bushi", "evidence")
	inner := pack(t, repo, "feat-done")
	if err := os.Symlink(filepath.Join(outside, "keep.txt"), filepath.Join(inner, "abc1234", "link.txt")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(root, "gone-link")); err != nil {
		t.Fatal(err)
	}
	r, err := PlanPrune(repo, 0, true, false, time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range []string{"feat-done", "gone-link"} {
		if e := entry(t, r, f); e.Remove || !e.Refused || !strings.Contains(e.Reason, "symlink") {
			t.Errorf("%s: %+v", f, e)
		}
	}
	if err := r.Delete(); err != nil {
		t.Fatal(err)
	}
	if !exists(filepath.Join(outside, "keep.txt")) || !exists(inner) || !exists(filepath.Join(root, "gone-link")) {
		t.Error("a symlinked path or its target was removed")
	}
}

func TestPruneRefusesASymlinkedEvidenceRoot(t *testing.T) {
	repo := pruneRepo(t)
	outside := t.TempDir()
	if err := os.MkdirAll(filepath.Join(repo, ".git", "bushi"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(repo, ".git", "bushi", "evidence")); err != nil {
		t.Fatal(err)
	}
	if _, err := PlanPrune(repo, 30, false, false, time.Now()); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Errorf("err %v", err)
	}
}

func TestPruneWithoutAnEvidenceFolderListsNothing(t *testing.T) {
	r, err := PlanPrune(pruneRepo(t), 30, false, false, time.Now())
	if err != nil || len(r.Entries) != 0 {
		t.Errorf("%+v %v", r, err)
	}
}

func TestPruneKeepsABranchWithNoCommitsBehindTheDefaultTip(t *testing.T) {
	repo := t.TempDir()
	git(t, repo, "init", "-q", "-b", "main")
	git(t, repo, "commit", "-q", "--allow-empty", "-m", "base")
	git(t, repo, "branch", "feat/new")
	git(t, repo, "commit", "-q", "--allow-empty", "-m", "main moves on")
	git(t, repo, "checkout", "-q", "-b", "w")
	dir := pack(t, repo, "feat-new")
	r, err := PlanPrune(repo, 30, false, false, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if e := entry(t, r, "feat-new"); e.Remove || !strings.Contains(e.Reason, "no commits beyond main") {
		t.Errorf("feat-new: %+v", e)
	}
	if err := r.Delete(); err != nil {
		t.Fatal(err)
	}
	if !exists(filepath.Join(dir, "abc1234", "shot.png")) {
		t.Error("feat-new lost its media")
	}
}

func TestPruneKeepsAFolderTwoBranchesShareWhileOneIsUnmerged(t *testing.T) {
	repo := t.TempDir()
	git(t, repo, "init", "-q", "-b", "main")
	git(t, repo, "commit", "-q", "--allow-empty", "-m", "base")
	git(t, repo, "checkout", "-q", "-b", "feat/a")
	git(t, repo, "commit", "-q", "--allow-empty", "-m", "a")
	git(t, repo, "checkout", "-q", "main")
	git(t, repo, "merge", "-q", "--no-ff", "-m", "merge feat/a", "feat/a")
	git(t, repo, "checkout", "-q", "-b", "feat-a")
	git(t, repo, "commit", "-q", "--allow-empty", "-m", "own")
	git(t, repo, "checkout", "-q", "main")
	age(t, pack(t, repo, "feat-a"), 40)
	r, err := PlanPrune(repo, 30, false, false, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if e := entry(t, r, "feat-a"); e.Remove {
		t.Errorf("feat-a removable: %s", e.Reason)
	}
}

func TestPruneUnresolvableDefaultKeepsMergedBranch(t *testing.T) {
	repo := t.TempDir()
	git(t, repo, "init", "-q", "-b", "develop")
	git(t, repo, "commit", "-q", "--allow-empty", "-m", "base")
	git(t, repo, "checkout", "-q", "-b", "feat/m")
	git(t, repo, "commit", "-q", "--allow-empty", "-m", "m")
	git(t, repo, "checkout", "-q", "develop")
	git(t, repo, "merge", "-q", "--no-ff", "-m", "merge feat/m", "feat/m")
	age(t, pack(t, repo, "feat-m"), 40)
	r, err := PlanPrune(repo, 30, false, false, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if e := entry(t, r, "feat-m"); e.Remove || !strings.Contains(e.Reason, "merge state unknown") {
		t.Errorf("feat-m: %+v", e)
	}
}

func TestPruneRefusesSymlinkedMediaFile(t *testing.T) {
	repo := pruneRepo(t)
	target := filepath.Join(t.TempDir(), "real.png")
	if err := os.WriteFile(target, []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}
	shot := filepath.Join(pack(t, repo, "feat-done"), "abc1234", "shot.png")
	if err := os.Remove(shot); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, shot); err != nil {
		t.Fatal(err)
	}
	r, err := PlanPrune(repo, 30, true, false, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if e := entry(t, r, "feat-done"); e.Remove || !e.Refused {
		t.Errorf("feat-done: %+v", e)
	}
	if err := r.Delete(); err != nil {
		t.Fatal(err)
	}
	if !exists(target) || !exists(shot) {
		t.Error("the symlinked media or its target was removed")
	}
}

// withForge replaces the forge call for one test.
func withForge(t *testing.T, prs []pullRequest, err error) {
	t.Helper()
	old := forgePRs
	forgePRs = func(string) ([]pullRequest, error) { return prs, err }
	t.Cleanup(func() { forgePRs = old })
}

func sha(t *testing.T, repo, ref string) string {
	t.Helper()
	out, err := gitOut(repo, "rev-parse", ref)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestPruneUsesTheForgeStateOfEachBranch(t *testing.T) {
	repo := pruneRepo(t)
	git(t, repo, "branch", "feat/squash", "feat/open")
	for _, f := range []string{"feat-squash", "feat-x", "feat-done", "feat-open", "feat-x-2-y", "gone-open", "gone-closed"} {
		age(t, pack(t, repo, f), 40)
	}
	prs := []pullRequest{
		{Number: 1, State: "MERGED", HeadRefName: "feat/squash", HeadRefOid: sha(t, repo, "feat/squash")},
		{Number: 2, State: "CLOSED", HeadRefName: "feat/x", HeadRefOid: sha(t, repo, "feat/x")},
		{Number: 3, State: "OPEN", HeadRefName: "feat/done", HeadRefOid: sha(t, repo, "feat/done")},
		{Number: 4, State: "MERGED", HeadRefName: "feat/open", HeadRefOid: sha(t, repo, "main")},
		{Number: 5, State: "MERGED", HeadRefName: "feat/x-2-y", HeadRefOid: sha(t, repo, "feat/x-2-y"), IsCrossRepository: true},
		{Number: 6, State: "OPEN", HeadRefName: "gone-open"},
		{Number: 7, State: "CLOSED", HeadRefName: "gone/closed"},
	}
	withForge(t, prs, nil)
	for _, closed := range []bool{false, true} {
		r, err := PlanPrune(repo, 30, false, closed, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(r.Forge, "7 pull requests") {
			t.Errorf("forge line %q", r.Forge)
		}
		for f, want := range map[string]string{
			"feat-squash": "+PR #1 merged",
			"feat-x":      map[bool]string{false: "-PR #2 closed without merging; --closed removes it", true: "+PR #2 closed without merging"}[closed],
			"feat-done":   "-PR #3 open",
			"feat-open":   "-feat/open is not at the head of PR #4",
			"feat-x-2-y":  "-feat/x-2-y not merged into main",
			"gone-open":   "-PR #6 open",
			"gone-closed": map[bool]string{false: "-PR #7 closed without merging; --closed removes it", true: "+PR #7 closed without merging"}[closed],
		} {
			if e := entry(t, r, f); e.Remove != (want[0] == '+') || e.Reason != want[1:] {
				t.Errorf("closed=%v %s: remove %v, reason %q; want %q", closed, f, e.Remove, e.Reason, want)
			}
		}
	}
}

func TestPruneWithoutTheForgeKeepsTheGitAndAgeTiers(t *testing.T) {
	repo := pruneRepo(t)
	git(t, repo, "branch", "feat/squash", "feat/open")
	for _, f := range []string{"feat-squash", "feat-done", "gone-old"} {
		age(t, pack(t, repo, f), 40)
	}
	withForge(t, nil, errors.New("gh: timed out"))
	r, err := PlanPrune(repo, 30, false, true, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.Forge, "gh: timed out") {
		t.Errorf("forge line %q", r.Forge)
	}
	for f, want := range map[string]bool{"feat-squash": false, "feat-done": true, "gone-old": true} {
		if e := entry(t, r, f); e.Remove != want {
			t.Errorf("%s: remove %v, want %v (%s)", f, e.Remove, want, e.Reason)
		}
	}
}

func TestOfflinePlanNeverAsksTheForge(t *testing.T) {
	repo := pruneRepo(t)
	git(t, repo, "branch", "feat/squash", "feat/open")
	for _, f := range []string{"feat-squash", "feat-done", "gone-old"} {
		age(t, pack(t, repo, f), 40)
	}
	age(t, pack(t, repo, "gone-young"), 5)
	old := forgePRs
	forgePRs = func(string) ([]pullRequest, error) {
		t.Error("the offline plan asked the forge")
		return nil, nil
	}
	t.Cleanup(func() { forgePRs = old })
	r, err := PlanPruneOffline(repo, 30, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.Forge, "offline") || r.All {
		t.Errorf("forge line %q, all %v", r.Forge, r.All)
	}
	for f, want := range map[string]bool{"feat-squash": false, "feat-done": true, "gone-old": true, "gone-young": false} {
		if e := entry(t, r, f); e.Remove != want || want && (e.Targets == nil || e.Freed != 2048+1+3) {
			t.Errorf("%s: remove %v, freed %d, want %v (%s)", f, e.Remove, e.Freed, want, e.Reason)
		}
	}
}

func TestTheForgeIsNotAskedWithoutAGitRemote(t *testing.T) {
	if _, err := ghPRs(pruneRepo(t)); err == nil || !strings.Contains(err.Error(), "no git remote") {
		t.Errorf("err %v", err)
	}
}

func TestPruneKeepsAReusedBranchNameAtTheDefaultTip(t *testing.T) {
	repo := t.TempDir()
	git(t, repo, "init", "-q", "-b", "main")
	git(t, repo, "commit", "-q", "--allow-empty", "-m", "base")
	git(t, repo, "checkout", "-q", "-b", "feat/n")
	git(t, repo, "commit", "-q", "--allow-empty", "-m", "n")
	merged := sha(t, repo, "feat/n")
	git(t, repo, "checkout", "-q", "main")
	git(t, repo, "merge", "-q", "--no-ff", "-m", "merge feat/n", "feat/n")
	git(t, repo, "branch", "-D", "feat/n")
	git(t, repo, "branch", "feat/n", "main")
	git(t, repo, "commit", "-q", "--allow-empty", "-m", "main moves on")
	dir := pack(t, repo, "feat-n")
	withForge(t, []pullRequest{{Number: 1, State: "MERGED", HeadRefName: "feat/n", HeadRefOid: merged}}, nil)
	r, err := PlanPrune(repo, 30, false, false, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if e := entry(t, r, "feat-n"); e.Remove || e.Reason != "feat/n is not at the head of PR #1" {
		t.Errorf("feat-n: %+v", e)
	}
	if err := r.Delete(); err != nil {
		t.Fatal(err)
	}
	if !exists(filepath.Join(dir, "abc1234", "shot.png")) {
		t.Error("feat-n lost its media")
	}
}

func TestPruneKeepsAStaleRemoteTrackingRef(t *testing.T) {
	origin := t.TempDir()
	git(t, origin, "init", "-q", "--bare", "-b", "main")
	repo := t.TempDir()
	git(t, repo, "init", "-q", "-b", "main")
	git(t, repo, "commit", "-q", "--allow-empty", "-m", "base")
	git(t, repo, "remote", "add", "origin", origin)
	git(t, repo, "checkout", "-q", "-b", "feat/t")
	git(t, repo, "commit", "-q", "--allow-empty", "-m", "pushed")
	git(t, repo, "push", "-q", "origin", "main", "feat/t")
	git(t, repo, "commit", "-q", "--allow-empty", "-m", "local only")
	git(t, repo, "checkout", "-q", "main")
	if sha(t, repo, "feat/t") == sha(t, repo, "refs/remotes/origin/feat/t") {
		t.Fatal("origin/feat/t is not stale")
	}
	age(t, pack(t, repo, "feat-t"), 40)
	withForge(t, []pullRequest{{Number: 1, State: "MERGED", HeadRefName: "feat/t", HeadRefOid: sha(t, repo, "feat/t")}}, nil)
	r, err := PlanPrune(repo, 30, false, false, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if e := entry(t, r, "feat-t"); e.Remove || e.Reason != "feat/t is not at the head of PR #1" {
		t.Errorf("feat-t: %+v", e)
	}
}
