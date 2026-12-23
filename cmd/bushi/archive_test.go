package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pavp/bushi/internal/agents/claude"
)

// archiveRepo is a repository on feat/x whose work commit is already in main.
type archiveRepo struct {
	dir, sha string
	git      func(args ...string) string
}

func newArchiveRepo(t *testing.T) archiveRepo {
	t.Helper()
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	git := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@e", "-c", "user.name=t", "-c", "commit.gpgsign=false"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q", "-b", "main")
	git("commit", "-q", "--allow-empty", "-m", "base")
	git("commit", "-q", "--allow-empty", "-m", "work")
	sha := git("rev-parse", "--short", "HEAD")
	git("switch", "-q", "-c", "feat/x")
	t.Chdir(dir)
	r := archiveRepo{dir: dir, sha: sha, git: git}
	r.writeDoc(t, "x", "feat/x", "- [x] T1 S1 work: did it. Route: inline. Commit "+sha+".")
	return r
}

func (r archiveRepo) path(parts ...string) string {
	return filepath.Join(append([]string{r.dir, ".bushi", "tasks"}, parts...)...)
}

func (r archiveRepo) writeDoc(t *testing.T, name, branch, task string) {
	t.Helper()
	doc := "---\ntask: " + name + "\nbranch: " + branch + "\nbase: main\n---\n\n## Tasks\n\n" + task + "\n\n## Log\n\n- L1 2026-12-07 user: \"go\"\n"
	r.write(t, r.path(name+".md"), doc)
}

func (r archiveRepo) read(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func (r archiveRepo) write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (r archiveRepo) exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// seedState gives name.md a plan-gate key and a backup copy, and returns the gate file and the copy.
func (r archiveRepo) seedState(t *testing.T, name string) (gate, backup string) {
	t.Helper()
	common := filepath.Join(r.dir, ".git", "bushi")
	gate = filepath.Join(common, "plan-gate.json")
	r.write(t, gate, "{\""+r.path(name+".md")+"\":{\"fingerprint\":\"f\",\"approved\":true}}")
	backup = filepath.Join(common, "tasks", name+".md")
	r.write(t, backup, r.read(t, r.path(name+".md")))
	return gate, backup
}

func runArchive(args ...string) (int, string, string) {
	var stdout, stderr bytes.Buffer
	code := run(append([]string{"task", "archive"}, args...), &stdout, &stderr)
	return code, stdout.String(), stderr.String()
}

func TestTaskArchiveWithoutYesListsWhatItWouldMoveAndChangesNothing(t *testing.T) {
	r := newArchiveRepo(t)
	gate, backup := r.seedState(t, "x")
	flat := r.path("archive", "x.md")
	r.write(t, flat, "old log\n")
	before := r.read(t, gate)
	code, stdout, stderr := runArchive("x")
	for _, want := range []string{"would archive x", "every cited commit is in main", ".bushi/tasks/archive/x/task.md", ".bushi/tasks/archive/x/log.md", "1 plan-gate key", "--yes"} {
		if !strings.Contains(stdout, want) {
			t.Errorf("stdout lacks %q: %q", want, stdout)
		}
	}
	if code != 0 || stderr != "" {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
	if !r.exists(r.path("x.md")) || !r.exists(flat) || r.exists(r.path("archive", "x")) || r.read(t, gate) != before || !r.exists(backup) {
		t.Error("a dry run changed the document, the flat archive, the gate state or the backup")
	}
}

func TestTaskArchiveYesMovesTheDocumentItsFlatLogItsGateKeyAndItsBackup(t *testing.T) {
	r := newArchiveRepo(t)
	gate, backup := r.seedState(t, "x")
	flat := r.path("archive", "x.md")
	r.write(t, flat, "old log\n")
	doc := r.read(t, r.path("x.md"))
	code, stdout, stderr := runArchive("x", "--yes")
	if code != 0 || stderr != "" || !strings.Contains(stdout, "archived x") || !strings.Contains(stdout, ".bushi/tasks/archive/x/task.md") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if r.exists(r.path("x.md")) || r.read(t, r.path("archive", "x", "task.md")) != doc {
		t.Error("the document did not move to archive/x/task.md unchanged")
	}
	if r.exists(flat) || r.read(t, r.path("archive", "x", "log.md")) != "old log\n" {
		t.Error("the flat Log archive did not move to archive/x/log.md")
	}
	if got := r.read(t, gate); strings.Contains(got, "x.md") {
		t.Errorf("gate state keeps the key: %s", got)
	}
	if r.exists(backup) || !r.exists(filepath.Join(filepath.Dir(backup), "archive", "x", "task.md")) {
		t.Error("the backup copy did not move to the archive folder")
	}
}

func TestTaskArchiveRefusesAnOpenTaskWithItsNextStep(t *testing.T) {
	r := newArchiveRepo(t)
	r.writeDoc(t, "x", "feat/x", "- [ ] T1 S1 work: later. Route: inline.")
	code, stdout, stderr := runArchive("x", "--yes")
	if code != 1 || stdout != "" || !strings.Contains(stderr, "T1 still open") || !strings.Contains(stderr, "finish them") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if !r.exists(r.path("x.md")) || r.exists(r.path("archive", "x")) {
		t.Error("a refused document moved")
	}
}

func TestTaskArchiveWithoutANameMovesOnlyTheArchivableDocuments(t *testing.T) {
	r := newArchiveRepo(t)
	r.writeDoc(t, "y", "feat/y", "- [ ] T1 S1 work: later. Route: inline.")
	code, stdout, stderr := runArchive("--yes")
	if code != 0 || stderr != "" || !strings.Contains(stdout, "archived x") || !strings.Contains(stdout, "keeps y") || !strings.Contains(stdout, "T1 still open") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	if r.exists(r.path("x.md")) || !r.exists(r.path("y.md")) {
		t.Error("x.md should have moved and y.md stayed")
	}
}

func TestTaskArchiveDroppedNeedsAName(t *testing.T) {
	r := newArchiveRepo(t)
	code, _, stderr := runArchive("--dropped", "--yes")
	if code != 2 || !strings.Contains(stderr, "--dropped needs a name") {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
	if !r.exists(r.path("x.md")) {
		t.Error("the document moved")
	}
}

func TestTaskArchiveDroppedLogsTheDecisionBeforeMoving(t *testing.T) {
	r := newArchiveRepo(t)
	r.writeDoc(t, "x", "feat/x", "- [ ] T1 S1 work: later. Route: inline.")
	if code, stdout, _ := runArchive("x", "--dropped"); code != 0 || !strings.Contains(stdout, "would archive x") || strings.Contains(r.read(t, r.path("x.md")), "L2") {
		t.Errorf("dry run: exit %d, stdout %q", code, stdout)
	}
	_, backup := r.seedState(t, "x")
	code, stdout, stderr := runArchive("x", "--dropped", "--yes")
	if code != 0 || !strings.Contains(stdout, "archived x") {
		t.Fatalf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
	want := "\n- L2 " + time.Now().Format(time.DateOnly) + " decision: archived unmerged with bushi task archive --dropped\n"
	got := r.read(t, r.path("archive", "x", "task.md"))
	if !strings.HasSuffix(got, want) {
		t.Errorf("the archived document lacks the decision line at its end: %q", got)
	}
	if b := r.read(t, filepath.Join(filepath.Dir(backup), "archive", "x", "task.md")); b != got {
		t.Errorf("the backup copy differs from the archived document: %q", b)
	}
}

func TestTaskArchiveDroppedSkipsTheLineWhenTheLogCannotBeNumbered(t *testing.T) {
	r := newArchiveRepo(t)
	doc := "---\ntask: x\nbranch: feat/x\nbase: main\n---\n\n## Tasks\n\n- [ ] T1 S1 work: later. Route: inline.\n"
	r.write(t, r.path("x.md"), doc)
	if code, _, stderr := runArchive("x", "--dropped", "--yes"); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	if got := r.read(t, r.path("archive", "x", "task.md")); got != doc {
		t.Errorf("the document changed: %q", got)
	}
}

func TestTaskArchiveReportsACorruptGateStateInsteadOfResettingIt(t *testing.T) {
	r := newArchiveRepo(t)
	gate, backup := r.seedState(t, "x")
	r.write(t, gate, "{broken")
	code, _, stderr := runArchive("x", "--yes")
	if code != 1 || !strings.Contains(stderr, "plan-gate") || !strings.Contains(stderr, ".bushi/tasks/archive/x/task.md") {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
	if r.exists(r.path("x.md")) || !r.exists(r.path("archive", "x", "task.md")) {
		t.Error("the moved document must stay moved")
	}
	if r.read(t, gate) != "{broken" {
		t.Error("the corrupt gate state was rewritten")
	}
	if r.exists(backup) {
		t.Error("the backup copy was not handled after the gate failure")
	}
}

func TestUsageDocumentsTaskArchive(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	var stdout, stderr bytes.Buffer
	if code := run([]string{"help"}, &stdout, &stderr); code != 0 {
		t.Fatalf("help: exit %d", code)
	}
	for _, want := range []string{"task archive [<name>] [--yes] [--dropped]", ".bushi/tasks/archive/<name>/task.md", "--dropped (a name"} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("usage lacks %q", want)
		}
	}
}

func TestTaskArchiveRejectsUnknownArguments(t *testing.T) {
	newArchiveRepo(t)
	for _, args := range [][]string{{"--force"}, {"x", "y"}, {"x.md"}, {"../x"}} {
		if code, _, stderr := runArchive(args...); code != 2 || !strings.Contains(stderr, "usage: bushi task archive") {
			t.Errorf("%v: exit %d, stderr %q", args, code, stderr)
		}
	}
}

func TestTaskArchiveOfAMissingDocumentFails(t *testing.T) {
	newArchiveRepo(t)
	if code, _, stderr := runArchive("nope", "--yes"); code != 2 || !strings.Contains(stderr, "nope.md") {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
}

func TestTaskArchiveRefusesAnExistingArchiveFolderWithoutChangingAnything(t *testing.T) {
	r := newArchiveRepo(t)
	r.write(t, r.path("archive", "x", "task.md"), "earlier\n")
	code, _, stderr := runArchive("x", "--yes")
	if code != 1 || !strings.Contains(stderr, "already exists") || !r.exists(r.path("x.md")) || r.read(t, r.path("archive", "x", "task.md")) != "earlier\n" {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
}

func TestTaskCompactSaysWhenItOnlyMovedAFlatArchive(t *testing.T) {
	r := newArchiveRepo(t)
	if err := os.Remove(r.path("x.md")); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"task", "new", "z"}, &stdout, &stderr); code != 0 {
		t.Fatalf("task new: exit %d, stderr %q", code, stderr.String())
	}
	flat := r.path("archive", "z.md")
	r.write(t, flat, "old log\n")
	stdout.Reset()
	code := run([]string{"task", "compact", "z"}, &stdout, &stderr)
	if code != 0 || !strings.Contains(stdout.String(), "moved the flat Log archive to") || !strings.Contains(stdout.String(), "archive/z/log.md") || strings.Contains(stdout.String(), "nothing to compact") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
	if r.exists(flat) || !r.exists(r.path("archive", "z", "log.md")) {
		t.Error("the flat archive did not move")
	}
}

func TestTaskCheckNamesTaskArchiveForTwoDocumentsOnOneBranch(t *testing.T) {
	r := newArchiveRepo(t)
	r.writeDoc(t, "y", "feat/x", "- [x] T1 S1 work: did it. Route: inline. Commit "+r.sha+".")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"task", "check"}, &stdout, &stderr); code != 1 || !strings.Contains(stderr.String(), "bushi task archive <name> (x, y)") {
		t.Errorf("exit %d, stderr %q", code, stderr.String())
	}
}

func TestTheDefaultBranchCommitRefusalOffersTheArchive(t *testing.T) {
	r := newArchiveRepo(t)
	r.writeDoc(t, "x", "feat/x", "- [ ] T1 S1 work: later. Route: inline.")
	r.git("switch", "-q", "main")
	r.write(t, filepath.Join(r.dir, "a.txt"), "a\n")
	r.git("add", "a.txt")
	raw, _ := json.Marshal(map[string]any{"cwd": r.dir, "tool_name": "Bash", "tool_input": map[string]any{"command": "echo \"Risk: none\" && git commit -m \"feat: a\""}})
	var out bytes.Buffer
	if err := claude.PreToolUseBash(bytes.NewReader(raw), &out); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"git switch feat/x", "bushi task archive x --yes"} {
		if !strings.Contains(out.String(), want) {
			t.Errorf("refusal lacks %q: %s", want, out.String())
		}
	}
}

func TestTaskArchiveRewritesTheFlatArchiveMarker(t *testing.T) {
	r := newArchiveRepo(t)
	doc := strings.Replace(r.read(t, r.path("x.md")), "\"go\"\n", "\"go\"\n  L2-L5 are archived in .bushi/tasks/archive/x.md\n", 1)
	r.write(t, r.path("x.md"), doc)
	r.write(t, r.path("archive", "x.md"), "old log\n")
	if code, _, stderr := runArchive("x", "--yes"); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	if got, want := r.read(t, r.path("archive", "x", "task.md")), strings.Replace(doc, "archive/x.md", "archive/x/log.md", 1); got != want {
		t.Errorf("the archived document is %q, want %q", got, want)
	}
}

func TestTaskArchiveKeepsLiveKeysOfOtherDocumentsAndWorktrees(t *testing.T) {
	r := newArchiveRepo(t)
	gate, _ := r.seedState(t, "x")
	r.writeDoc(t, "y", "feat/y", "- [ ] T1 S1 work: later. Route: inline.")
	wt, _ := filepath.EvalSymlinks(t.TempDir())
	r.git("worktree", "add", "-q", "-b", "feat/w", wt)
	other := filepath.Join(wt, ".bushi", "tasks", "w.md")
	r.write(t, other, "w\n")
	keys := []string{r.path("x.md"), r.path("y.md"), other, r.path("gone.md")}
	var entries []string
	for i, k := range keys {
		entries = append(entries, fmt.Sprintf("%q:{\"fingerprint\":\"f%d\",\"approved\":true}", k, i))
	}
	r.write(t, gate, "{"+strings.Join(entries, ",")+"}")
	if code, _, stderr := runArchive("x", "--yes"); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	var st map[string]struct {
		Fingerprint string `json:"fingerprint"`
		Approved    bool   `json:"approved"`
	}
	if err := json.Unmarshal([]byte(r.read(t, gate)), &st); err != nil {
		t.Fatal(err)
	}
	for i, k := range keys {
		e, kept := st[k]
		if kept != (i == 1 || i == 2) || kept && (e.Fingerprint != fmt.Sprintf("f%d", i) || !e.Approved) {
			t.Errorf("key %s kept: %v, entry %+v", k, kept, e)
		}
	}
}

func tree(t *testing.T, dirs ...string) string {
	out, err := exec.Command("sh", append([]string{"-c", `find "$@" -type f -exec cksum {} + | sort`, "sh"}, dirs...)...).Output()
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestTaskArchiveDryRunLeavesGateStateAndBackupsByteIdentical(t *testing.T) {
	r := newArchiveRepo(t)
	r.seedState(t, "x")
	r.write(t, r.path("archive", "x.md"), "old log\n")
	before := tree(t, r.path(), filepath.Join(r.dir, ".git", "bushi"))
	for _, args := range [][]string{{}, {"x", "--dropped"}} {
		if code, _, stderr := runArchive(args...); code != 0 {
			t.Fatalf("%v: exit %d, stderr %q", args, code, stderr)
		}
		if before != tree(t, r.path(), filepath.Join(r.dir, ".git", "bushi")) {
			t.Fatalf("%v changed the files under .bushi or the git common dir", args)
		}
	}
}

func TestTaskArchiveDroppedStillRefusesABranchInAnotherWorktree(t *testing.T) {
	r := newArchiveRepo(t)
	r.writeDoc(t, "x", "feat/x", "- [ ] T1 S1 work: later. Route: inline.")
	wt, _ := filepath.EvalSymlinks(t.TempDir())
	r.git("switch", "-q", "main")
	r.git("worktree", "add", "-q", wt, "feat/x")
	code, stdout, stderr := runArchive("x", "--dropped", "--yes")
	if code != 1 || stdout != "" || !strings.Contains(stderr, "git worktree remove "+wt) || !r.exists(r.path("x.md")) || r.exists(r.path("archive", "x")) {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestTaskArchiveFallsBackToOriginBaseAndDefaultBranch(t *testing.T) {
	r := newArchiveRepo(t)
	doc := r.read(t, r.path("x.md"))
	r.git("update-ref", "refs/remotes/origin/dev", "HEAD")
	for base, want := range map[string]string{"dev": "every cited commit is in origin/dev", "gone": "every cited commit is in main"} {
		r.write(t, r.path("x.md"), strings.Replace(doc, "base: main", "base: "+base, 1))
		if code, stdout, stderr := runArchive("x"); code != 0 || !strings.Contains(stdout, want) {
			t.Errorf("base %s: exit %d, stdout %q, stderr %q, want %q", base, code, stdout, stderr, want)
		}
	}
}

func TestTaskArchiveOfTheOnlyDocumentRefusedWithoutANameListsItAndExitsZero(t *testing.T) {
	r := newArchiveRepo(t)
	r.writeDoc(t, "x", "feat/x", "- [ ] T1 S1 work: later. Route: inline.")
	if code, stdout, stderr := runArchive("--yes"); code != 0 || stderr != "" || !strings.Contains(stdout, "keeps x") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout, stderr)
	}
}

func TestTaskArchiveRepointLeavesOtherFlatPathMentions(t *testing.T) {
	r := newArchiveRepo(t)
	r.writeDoc(t, "x", "feat/x", "- [x] T1 S1 work: see .bushi/tasks/archive/x.md. Route: inline. Commit "+r.sha+".")
	doc := strings.Replace(r.read(t, r.path("x.md")), "\"go\"\n", "\"go\"\n  L2-L5 are archived in .bushi/tasks/archive/x.md\n", 1)
	r.write(t, r.path("x.md"), doc)
	r.write(t, r.path("archive", "x.md"), "old log\n")
	if code, _, stderr := runArchive("x", "--yes"); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr)
	}
	want := strings.Replace(doc, "L2-L5 are archived in .bushi/tasks/archive/x.md", "L2-L5 are archived in .bushi/tasks/archive/x/log.md", 1)
	if got := r.read(t, r.path("archive", "x", "task.md")); got != want {
		t.Errorf("the archived document is %q, want %q", got, want)
	}
}

func TestTaskArchiveCorruptGateWithYesMovesAndKeepsTheFile(t *testing.T) {
	r := newArchiveRepo(t)
	gate, _ := r.seedState(t, "x")
	r.write(t, gate, "{not json")
	code, _, stderr := runArchive("x", "--yes")
	if code != 1 || !strings.Contains(stderr, "plan-gate key was not dropped") {
		t.Errorf("exit %d, stderr %q", code, stderr)
	}
	if r.read(t, gate) != "{not json" {
		t.Error("plan-gate.json changed")
	}
	if !r.exists(r.path("archive", "x", "task.md")) {
		t.Error("the document was not moved")
	}
}
