package threads

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func newThread(task string, k int) State {
	return State{Task: task, Thread: k, Slices: []int{3, 4}, Branches: []string{"feat/x-3-a", "feat/x-4-b"},
		Worktree: "/w", Document: "/w/.bushi/tasks/x.md", ParentDocument: "/m/.bushi/tasks/x.md", Base: "abc123"}
}

func TestCreateWritesAStartingThreadUnderTheCommonDir(t *testing.T) {
	common := t.TempDir()
	if err := Create(common, newThread("export-csv", 2)); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(common, "bushi", "threads", "export-csv", "2.json")
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	if raw["version"] != float64(2) || raw["state"] != "starting" || raw["parent_document"] != "/m/.bushi/tasks/x.md" || raw["updated"] == "" {
		t.Fatalf("state file = %s", data)
	}
	got, err := Read(common, "export-csv", 2)
	if err != nil || got.State != Starting || got.Base != "abc123" || len(got.Slices) != 2 || got.Updated.IsZero() {
		t.Fatalf("Read = %+v, %v", got, err)
	}
}

func TestCreateNeverOverwritesARecordedThread(t *testing.T) {
	common := t.TempDir()
	if err := Create(common, newThread("x", 1)); err != nil {
		t.Fatal(err)
	}
	other := newThread("x", 1)
	other.Base = "other"
	if err := Create(common, other); err == nil {
		t.Fatal("Create overwrote a recorded thread")
	}
	if got, _ := Read(common, "x", 1); got.Base != "abc123" {
		t.Fatalf("base = %q, want the first thread's", got.Base)
	}
}

func TestSetChangesStateAndReasonOnlyForARecordedThread(t *testing.T) {
	common := t.TempDir()
	if err := Set(common, "x", 1, Blocked, "permission prompt"); err == nil {
		t.Fatal("Set created a thread nobody started")
	}
	if _, err := os.Stat(filepath.Join(common, "bushi", "threads", "x", "1.json")); !os.IsNotExist(err) {
		t.Fatalf("Set left a state file: %v", err)
	}
	if err := Create(common, newThread("x", 1)); err != nil {
		t.Fatal(err)
	}
	if err := Set(common, "x", 1, Waiting, "tasks left: T3"); err != nil {
		t.Fatal(err)
	}
	got, _ := Read(common, "x", 1)
	if got.State != Waiting || got.Reason != "tasks left: T3" || got.Base != "abc123" {
		t.Fatalf("after Set: %+v", got)
	}
	if err := Set(common, "x", 1, Working, ""); err != nil {
		t.Fatal(err)
	}
	if got, _ := Read(common, "x", 1); got.State != Working || got.Reason != "" {
		t.Fatalf("working kept a reason: %+v", got)
	}
}

func TestSetRefusesAnUnknownState(t *testing.T) {
	common := t.TempDir()
	if err := Create(common, newThread("x", 1)); err != nil {
		t.Fatal(err)
	}
	if err := Set(common, "x", 1, "done", ""); err == nil {
		t.Fatal("Set accepted an unknown state")
	}
	if got, _ := Read(common, "x", 1); got.State != Starting {
		t.Fatalf("state = %q", got.State)
	}
}

func TestUpdateRecordsReadyWithItsHead(t *testing.T) {
	common := t.TempDir()
	if err := Create(common, newThread("x", 1)); err != nil {
		t.Fatal(err)
	}
	if err := Update(common, "x", 1, func(s *State) { s.State, s.Head = Ready, "def456" }); err != nil {
		t.Fatal(err)
	}
	if got, _ := Read(common, "x", 1); got.State != Ready || got.Head != "def456" {
		t.Fatalf("after Update: %+v", got)
	}
}

func TestAPathOutsideTheThreadsFolderIsRefused(t *testing.T) {
	common := t.TempDir()
	for _, task := range []string{"", "..", "../x", "a/b", "a\\b", "."} {
		th := newThread(task, 1)
		if err := Create(common, th); err == nil {
			t.Errorf("Create accepted task %q", task)
		}
	}
	if err := Create(common, newThread("x", 0)); err == nil {
		t.Error("Create accepted thread 0")
	}
	entries, _ := os.ReadDir(common)
	if len(entries) > 1 {
		t.Fatalf("refused threads wrote files: %v", entries)
	}
}

func TestListReturnsEveryRecordedThreadInOrder(t *testing.T) {
	common := t.TempDir()
	if got, err := List(common); err != nil || len(got) != 0 {
		t.Fatalf("List with no threads = %v, %v", got, err)
	}
	for _, th := range []State{newThread("b", 1), newThread("a", 2), newThread("a", 1)} {
		if err := Create(common, th); err != nil {
			t.Fatal(err)
		}
	}
	got, err := List(common)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, s := range got {
		names = append(names, s.Task+"/"+string(rune('0'+s.Thread)))
	}
	if strings.Join(names, " ") != "a/1 a/2 b/1" {
		t.Fatalf("List = %v", names)
	}
}

func TestRemoveDropsOnlyThatThread(t *testing.T) {
	common := t.TempDir()
	for k := 1; k <= 2; k++ {
		if err := Create(common, newThread("x", k)); err != nil {
			t.Fatal(err)
		}
	}
	if err := Remove(common, "x", 1); err != nil {
		t.Fatal(err)
	}
	if _, err := Read(common, "x", 1); !os.IsNotExist(err) {
		t.Fatalf("removed thread still reads: %v", err)
	}
	if got, err := List(common); err != nil || len(got) != 1 || got[0].Thread != 2 {
		t.Fatalf("List after Remove = %v, %v", got, err)
	}
}

func TestConcurrentUpdatesKeepEveryChange(t *testing.T) {
	common := t.TempDir()
	if err := Create(common, newThread("x", 1)); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := 0; i < 20; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := Update(common, "x", 1, func(s *State) { s.Branches = append(s.Branches, "b") }); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if got, _ := Read(common, "x", 1); len(got.Branches) != 22 {
		t.Fatalf("branches = %d, want 22", len(got.Branches))
	}
}

func TestCommonDirIsSharedByLinkedWorktrees(t *testing.T) {
	repo := t.TempDir()
	run := func(dir string, args ...string) {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	run(repo, "init", "-q")
	run(repo, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "--allow-empty", "-m", "init")
	wt := filepath.Join(t.TempDir(), "wt")
	run(repo, "worktree", "add", "-q", "-b", "side", wt)
	main, err := CommonDir(repo)
	if err != nil {
		t.Fatal(err)
	}
	linked, err := CommonDir(wt)
	if err != nil || linked != main || !filepath.IsAbs(main) {
		t.Fatalf("CommonDir = %q and %q, %v", main, linked, err)
	}
}

func TestAnUpdateKeepsARecordsOldVersion(t *testing.T) {
	common := t.TempDir()
	file := filepath.Join(common, "bushi", "threads", "x", "1.json")
	os.MkdirAll(filepath.Dir(file), 0o755)
	os.WriteFile(file, []byte(`{"version": 1, "task": "x", "thread": 1, "state": "working"}`), 0o644)
	if err := Set(common, "x", 1, Ready, ""); err != nil {
		t.Fatal(err)
	}
	if got, err := Read(common, "x", 1); err != nil || got.Version != 1 || got.State != Ready {
		t.Fatalf("after an update: %+v, %v; want version 1 kept", got, err)
	}
}
