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

func TestStoredItemSixWithOnlyTestSpecsWarns(t *testing.T) {
	root, base := floorRepo(t, [2]string{"a.go", "feat: untested"}, [2]string{"b.go", "feat: other\n\nRisk: none"})
	src := floorDoc(base, openFloorTask, []string{"- S1 [test]: x.\n  User: \"x\""})
	if got := FloorWarnings(root, src); len(got) != 0 {
		t.Fatalf("before any declaration: %v", got)
	}
	out, err := exec.Command("git", "-C", root, "log", "-1", "--format=%H %h %ae %at", "HEAD^").Output()
	if err != nil {
		t.Fatal(err)
	}
	f := strings.Fields(string(out))
	at, _ := strconv.ParseInt(f[3], 10, 64)
	if err := Record(StorePath(filepath.Join(root, ".git")), Declaration{Email: f[2], Time: at, SHA: f[0], Items: []int{6}}); err != nil {
		t.Fatal(err)
	}
	got := FloorWarnings(root, src)
	if len(got) != 1 || !strings.Contains(got[0].Text, "commit "+f[1]+" declares Risk: item 6") {
		t.Errorf("FloorWarnings = %v, want the stored item 6 commit %s named", got, f[1])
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
