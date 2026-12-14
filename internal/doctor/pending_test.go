package doctor

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/agents/claude"
	"github.com/pavp/bushi/internal/check"
	"github.com/pavp/bushi/internal/risk"
)

// gitRun runs git in dir as a fixed author at a fixed time, so reflog lines carry a known date.
func gitRun(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@e", "-c", "user.name=t"}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_AUTHOR_DATE=1765700000 +0000", "GIT_COMMITTER_DATE=1765700000 +0000")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func claudeAdapter(dir string) claude.Adapter {
	return claude.Adapter{Root: claude.Root{Dir: dir, ClaudeJSON: filepath.Join(dir, ".claude.json")}}
}

func pendingRepo(t *testing.T) string {
	t.Helper()
	repo := t.TempDir()
	gitRun(t, repo, "init", "-q", "-b", "main")
	gitRun(t, repo, "commit", "-q", "--allow-empty", "-m", "chore: init")
	return repo
}

// openPending records an open entry the way the pre-check does: it starts at HEAD's reflog as it is now.
func openPending(t *testing.T, dir, id string, p risk.Pending) string {
	t.Helper()
	gitDir := gitRun(t, dir, "rev-parse", "--absolute-git-dir")
	b, _ := os.ReadFile(filepath.Join(gitDir, "logs", "HEAD"))
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	p.ID, p.Since, p.SinceAnchor = id, len(lines), lines[len(lines)-1]
	path := risk.PendingPath(gitDir)
	if err := risk.AddPending(path, p); err != nil {
		t.Fatal(err)
	}
	return path
}

func onlyFinding(t *testing.T, fs []check.Finding) check.Finding {
	t.Helper()
	if len(fs) != 1 || fs[0].ID != "risk-pending" {
		t.Fatalf("findings = %+v", fs)
	}
	return fs[0]
}

func TestPendingFindingIsOKWithNothingOpen(t *testing.T) {
	repo := pendingRepo(t)
	f := onlyFinding(t, pendingFindings(repo))
	if f.Level != check.OK || !strings.Contains(f.Message, "no open pending risk declarations") || !strings.Contains(f.Message, repo) {
		t.Errorf("no file: %+v", f)
	}
	gitDir := gitRun(t, repo, "rev-parse", "--absolute-git-dir")
	if err := risk.AddPending(risk.PendingPath(gitDir), risk.Pending{ID: "toolu_closed", Since: 1, Until: 2, Items: []int{2}}); err != nil {
		t.Fatal(err)
	}
	if f := onlyFinding(t, pendingFindings(repo)); f.Level != check.OK || strings.Contains(f.Message, "toolu_closed") {
		t.Errorf("a closed entry: %+v", f)
	}
}

func TestPendingFindingListsAnOpenEntryAndWarnsOnlyOnceHEADMoved(t *testing.T) {
	repo := pendingRepo(t)
	path := openPending(t, repo, "toolu_open", risk.Pending{Items: []int{2}})
	openPending(t, repo, "toolu_undeclared", risk.Pending{Undeclared: true})
	f := onlyFinding(t, pendingFindings(repo))
	for _, want := range []string{"2 open pending risk declarations", "toolu_open (item 2", "toolu_undeclared (undeclared", "HEAD moved 0 times", "2025-12-14 08:13 UTC"} {
		if !strings.Contains(f.Message, want) {
			t.Errorf("message lacks %q: %q", want, f.Message)
		}
	}
	if f.Level != check.OK || f.Remedy != "" {
		t.Errorf("before HEAD moved: %+v", f)
	}
	gitRun(t, repo, "commit", "-q", "--allow-empty", "-m", "feat: a")
	f = onlyFinding(t, pendingFindings(repo))
	if f.Level != check.Warn || !strings.Contains(f.Message, "HEAD moved 1 time since") {
		t.Errorf("after a commit: %+v", f)
	}
	if !strings.Contains(f.Remedy, path) || !strings.Contains(f.Remedy, "outside Claude Code") {
		t.Errorf("remedy = %q", f.Remedy)
	}
}

func TestPendingFindingReadsWithoutWriting(t *testing.T) {
	repo := pendingRepo(t)
	path := openPending(t, repo, "toolu_open", risk.Pending{Items: []int{2}})
	gitRun(t, repo, "commit", "-q", "--allow-empty", "-m", "feat: a")
	dir := filepath.Dir(path)
	before, _ := os.ReadDir(dir)
	content, _ := os.ReadFile(path)
	pendingFindings(repo)
	after, _ := os.ReadDir(dir)
	again, _ := os.ReadFile(path)
	if len(after) != len(before) || string(again) != string(content) {
		t.Errorf("doctor changed %s: %d files before, %d after", dir, len(before), len(after))
	}
}

func TestPendingFindingReportsAnUnreadableFile(t *testing.T) {
	repo := pendingRepo(t)
	gitDir := gitRun(t, repo, "rev-parse", "--absolute-git-dir")
	path := risk.PendingPath(gitDir)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	f := onlyFinding(t, pendingFindings(repo))
	if f.Level != check.Warn || !strings.Contains(f.Message, "cannot be read") || !strings.Contains(f.Remedy, path) || !strings.Contains(f.Remedy, "outside Claude Code") {
		t.Errorf("unreadable: %+v", f)
	}
}

func TestPendingFindingCoversEveryWorktree(t *testing.T) {
	repo := pendingRepo(t)
	wt := filepath.Join(t.TempDir(), "wt")
	gitRun(t, repo, "worktree", "add", "-q", "-b", "feat/y", wt)
	openPending(t, wt, "toolu_wt", risk.Pending{Items: []int{1}})
	gitRun(t, wt, "commit", "-q", "--allow-empty", "-m", "feat: y")
	fs := pendingFindings(repo)
	if len(fs) != 2 {
		t.Fatalf("findings = %+v", fs)
	}
	var main, linked check.Finding
	for _, f := range fs {
		if strings.Contains(f.Message, "toolu_wt") {
			linked = f
		} else {
			main = f
		}
	}
	if main.Level != check.OK || linked.Level != check.Warn || !strings.Contains(linked.Message, "wt") {
		t.Errorf("main %+v, linked %+v", main, linked)
	}
	if fs := pendingFindings(t.TempDir()); len(fs) != 0 {
		t.Errorf("outside a repository: %+v", fs)
	}
}

func TestRunReportsPendingDeclarationsForItsDirectory(t *testing.T) {
	dir := t.TempDir()
	repo := pendingRepo(t)
	openPending(t, repo, "toolu_open", risk.Pending{Items: []int{2}})
	gitRun(t, repo, "commit", "-q", "--allow-empty", "-m", "feat: a")
	report, err := Run(Options{Adapter: claudeAdapter(dir), BushiPath: "/opt/bin/bushi", Dir: repo})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, f := range report.Findings {
		found = found || f.ID == "risk-pending" && f.Level == check.Warn
	}
	if !found {
		t.Errorf("report lacks the risk-pending warning: %+v", report.Findings)
	}
}
