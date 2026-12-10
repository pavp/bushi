package risk

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/taskdoc"
)

// floorRepo returns a repository whose feat/x branch commits each file in turn after main, and main's sha.
func floorRepo(t *testing.T, commits ...[2]string) (string, string) {
	t.Helper()
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	git(t, dir, "-c", "user.email=t@e", "-c", "user.name=t", "commit", "-q", "--allow-empty", "-m", "base")
	out, err := exec.Command("git", "-C", dir, "rev-parse", "--short", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	git(t, dir, "switch", "-q", "-c", "feat/x")
	for _, c := range commits {
		p := filepath.Join(dir, c[0])
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte("x\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		git(t, dir, "add", c[0])
		git(t, dir, "-c", "user.email=t@e", "-c", "user.name=t", "commit", "-q", "-m", c[1])
	}
	return dir, strings.TrimSpace(string(out))
}

// floorDoc is a task document for feat/x from base whose specs and Log carry the given lines.
func floorDoc(base, task string, specs []string, log ...string) []byte {
	return []byte("---\ntask: x\nbranch: feat/x\nbase: main\nbase-commit: " + base + "\ntest: go test ./...\ncreated: 2026-12-01\nbudget: 400\nbudget-source: default\nforecast:\ndelivery:\nslices:\n---\n\nGoal.\n\n## Specs\n\n" +
		strings.Join(specs, "\n") + "\n\n## Scope\n\n- In: S1.\n\n## Tasks\n\n" + task + "\n\n## Notes\n\n## Log\n\n- L1 2026-12-01 user: words\n" + strings.Join(log, "\n"))
}

const openFloorTask = "- [ ] T1 S1 x: do it. Route: inline."

func TestInstructionTextNeedsAWalkSpec(t *testing.T) {
	root, base := floorRepo(t, [2]string{"skills/x/SKILL.md", "feat: skill"})
	got := FloorWarnings(root, floorDoc(base, openFloorTask, []string{"- S1 [test]: words"}))
	if len(got) != 1 || !strings.Contains(got[0].Text, "changes instruction text (skills/x/SKILL.md) but no spec is [walk]") {
		t.Errorf("warnings = %v", got)
	}
	if got := FloorWarnings(root, floorDoc(base, openFloorTask, []string{"- S1 [walk]: words"})); len(got) != 0 {
		t.Errorf("walk spec: warnings = %v", got)
	}
	if got := FloorWarnings(root, floorDoc(base, openFloorTask, []string{"- S1 [test]: words"}, "- L2 2026-12-01 decision: floor: the skill text only fixes a typo")); len(got) != 0 {
		t.Errorf("logged floor decision: warnings = %v", got)
	}
}

func TestOnlyAFloorDecisionSilencesTheFloor(t *testing.T) {
	root, base := floorRepo(t, [2]string{"skills/x/SKILL.md", "feat: skill"})
	got := FloorWarnings(root, floorDoc(base, openFloorTask, []string{"- S1 [test]: words"}, "- L2 2026-12-01 decision: path floors land in slice 4"))
	if len(got) != 1 || !strings.Contains(got[0].Text, "decision: floor: <why>") {
		t.Errorf("a decision that only mentions floors: warnings = %v", got)
	}
}

func TestUIFilesNeedASameSpecOrAbove(t *testing.T) {
	root, base := floorRepo(t, [2]string{"app/page.tsx", "feat: page"})
	got := FloorWarnings(root, floorDoc(base, openFloorTask, []string{"- S1 [test]: words"}))
	if len(got) != 1 || !strings.Contains(got[0].Text, "changes UI files (app/page.tsx) but no spec is [same], [demo] or [walk]") {
		t.Errorf("warnings = %v", got)
	}
	for _, k := range []string{"same", "demo", "walk"} {
		if got := FloorWarnings(root, floorDoc(base, openFloorTask, []string{"- S1 [" + k + "]: words"})); len(got) != 0 {
			t.Errorf("[%s]: warnings = %v", k, got)
		}
	}
}

func TestItemSixWithOnlyTestSpecsWarns(t *testing.T) {
	root, base := floorRepo(t, [2]string{"a.go", "feat: untested\n\nRisk: item 6 (no test catches it)"})
	got := FloorWarnings(root, floorDoc(base, openFloorTask, []string{"- S1 [test]: words"}))
	if len(got) != 1 || !strings.Contains(got[0].Text, "declares Risk: item 6") || !strings.Contains(got[0].Text, "every spec is [test]") {
		t.Errorf("warnings = %v", got)
	}
	if got := FloorWarnings(root, floorDoc(base, openFloorTask, []string{"- S1 [test]: words", "- S2 [demo]: more"})); len(got) != 0 {
		t.Errorf("a demo spec: warnings = %v", got)
	}
}

// datedRepo returns a repository whose main holds a base commit and whose feat/x branch then commits
// a.go ("feat: untested") and b.go ("feat: other"), each at its own author second, so the store's email and
// time key names one commit; it returns the directory and the base, a.go and b.go commits.
func datedRepo(t *testing.T) (string, [3]string) {
	t.Helper()
	dir := t.TempDir()
	git(t, dir, "init", "-q", "-b", "main")
	commit := func(file, msg, date string) string {
		if file != "" {
			if err := os.WriteFile(filepath.Join(dir, file), []byte("x\n"), 0o644); err != nil {
				t.Fatal(err)
			}
			git(t, dir, "add", file)
		}
		cmd := exec.Command("git", "-C", dir, "-c", "user.email=t@e", "-c", "user.name=t", "commit", "-q", "--allow-empty", "-m", msg)
		cmd.Env = append(os.Environ(), "GIT_AUTHOR_DATE="+date, "GIT_COMMITTER_DATE="+date)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git commit: %v %s", err, out)
		}
		out, err := exec.Command("git", "-C", dir, "rev-parse", "HEAD").Output()
		if err != nil {
			t.Fatal(err)
		}
		return strings.TrimSpace(string(out))
	}
	base := commit("", "base", "2026-01-01T09:00:00Z")
	git(t, dir, "switch", "-q", "-c", "feat/x")
	return dir, [3]string{base, commit("a.go", "feat: untested", "2026-01-01T09:00:05Z"), commit("b.go", "feat: other\n\nRisk: none", "2026-01-01T09:00:10Z")}
}

// storeFor records items as the stored declaration of the commit sha of the repository at dir.
func storeFor(t *testing.T, dir, sha string, items []int) {
	t.Helper()
	out, err := exec.Command("git", "-C", dir, "log", "-1", "--format=%ae %at", sha).Output()
	if err != nil {
		t.Fatal(err)
	}
	f := strings.Fields(string(out))
	at, _ := strconv.ParseInt(f[1], 10, 64)
	if err := Record(StorePath(filepath.Join(dir, ".git")), Declaration{Email: f[0], Time: at, SHA: sha, Items: items}); err != nil {
		t.Fatal(err)
	}
}

func TestStoredItemSixWithOnlyTestSpecsWarns(t *testing.T) {
	testSpecs := []string{"- S1 [test]: x.\n  User: \"x\""}
	for name, c := range map[string]struct {
		setup func(t *testing.T, dir string, shas [3]string) string
		warns bool
	}{
		"none stored": {func(t *testing.T, dir string, _ [3]string) string { return dir }, false},
		"item 6 on a commit in range": {func(t *testing.T, dir string, shas [3]string) string {
			storeFor(t, dir, shas[1], []int{6})
			return dir
		}, true},
		"item 6 under an unreadable store": {func(t *testing.T, dir string, shas [3]string) string {
			storeFor(t, dir, shas[1], []int{6})
			if err := os.WriteFile(StorePath(filepath.Join(dir, ".git")), []byte("{"), 0o644); err != nil {
				t.Fatal(err)
			}
			return dir
		}, false},
		"item 6 on the base commit only": {func(t *testing.T, dir string, shas [3]string) string {
			storeFor(t, dir, shas[0], []int{6})
			return dir
		}, false},
		"item 2 stored": {func(t *testing.T, dir string, shas [3]string) string {
			storeFor(t, dir, shas[1], []int{2})
			return dir
		}, false},
		"item 6 read from a linked worktree": {func(t *testing.T, dir string, shas [3]string) string {
			storeFor(t, dir, shas[1], []int{6})
			wt := filepath.Join(t.TempDir(), "wt")
			git(t, dir, "worktree", "add", "-q", "--detach", wt)
			return wt
		}, true},
	} {
		t.Run(name, func(t *testing.T) {
			dir, shas := datedRepo(t)
			root := c.setup(t, dir, shas)
			got := FloorWarnings(root, floorDoc(shas[0][:7], openFloorTask, testSpecs))
			if !c.warns {
				if len(got) != 0 {
					t.Errorf("FloorWarnings = %v, want none", got)
				}
				return
			}
			if len(got) != 1 || !strings.Contains(got[0].Text, "commit "+shas[1][:7]+" declares Risk: item 6") {
				t.Errorf("FloorWarnings = %v, want the stored item 6 commit %s named", got, shas[1][:7])
			}
		})
	}
}

func TestFloorsPassFinishedOrUnresolvableDocuments(t *testing.T) {
	root, base := floorRepo(t, [2]string{"skills/x/SKILL.md", "feat: skill"})
	if got := FloorWarnings(root, floorDoc(base, "- [x] T1 S1 x: do it. Route: inline. Commit 1a2b3c4", []string{"- S1 [test]: words"})); len(got) != 0 {
		t.Errorf("finished document: warnings = %v", got)
	}
	if got := FloorWarnings(root, floorDoc("0000000", openFloorTask, []string{"- S1 [test]: words"})); len(got) != 0 {
		t.Errorf("unknown base: warnings = %v", got)
	}
	if got := FloorWarnings(root, floorDoc(base, openFloorTask, []string{"- S1 [test]: words"})[:0]); len(got) != 0 {
		t.Errorf("empty document: warnings = %v", got)
	}
}

func TestCheckDirAddsTheFloors(t *testing.T) {
	root, base := floorRepo(t, [2]string{"skills/x/SKILL.md", "feat: skill"})
	dir := filepath.Join(root, ".bushi", "tasks")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "x.md"), floorDoc(base, openFloorTask, []string{"- S1 [test]: words"}), 0o644); err != nil {
		t.Fatal(err)
	}
	results, err := CheckDir(dir, taskdoc.DefaultLimits())
	if err != nil {
		t.Fatal(err)
	}
	r := results[filepath.Join(dir, "x.md")]
	if len(r.Errors) != 0 || len(r.Warnings) != 1 || !strings.Contains(r.Warnings[0].Text, "no spec is [walk]") {
		t.Errorf("errors %v, warnings %v", r.Errors, r.Warnings)
	}
}
