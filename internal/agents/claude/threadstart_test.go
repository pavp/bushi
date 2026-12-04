package claude

import (
	"encoding/json"
	"errors"
	"fmt"
	"github.com/pavp/bushi/internal/config"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/pavp/bushi/internal/threads"
	"github.com/pavp/bushi/internal/threads/adapter"
)

type fakeAdapter struct {
	off      bool
	sendErr  error
	sent     []string
	root     string
	started  adapter.Started
	err      error
	launched []adapter.Spec
	focused  []string
	events   []adapter.Event
	waited   []string
	cleaned  []string
}

func (f *fakeAdapter) Name() string { return "fake" }
func (f *fakeAdapter) Detect() bool { return !f.off }
func (f *fakeAdapter) WorktreeDir(repo, branch string) (string, error) {
	return filepath.Join(f.root, strings.ReplaceAll(branch, "/", "-")), nil
}
func (f *fakeAdapter) Launch(s adapter.Spec) (adapter.Started, error) {
	f.launched = append(f.launched, s)
	return f.started, f.err
}
func (f *fakeAdapter) Wake(h []string, _ time.Duration) ([]adapter.Event, error) {
	f.waited = h
	return f.events, nil
}
func (f *fakeAdapter) Send(h, text string) error {
	f.sent = append(f.sent, h+" "+text)
	return f.sendErr
}
func (f *fakeAdapter) Focus(h string) error { f.focused = append(f.focused, h); return nil }
func (f *fakeAdapter) Clean(h string) error { f.cleaned = append(f.cleaned, h); return nil }

const startDoc = `---
task: x
branch: feat/x
base: main
base-commit: BASE
test: go test ./...
created: 2026-12-04
budget: 400
budget-source: default
forecast: 500-700
delivery: chain
substacks: 1
threads: 1 2
slices:
  - 1 one T1
  - 2 two T2
---

Goal.

## Specs

- S1 [test]: "x"

## Scope

- In: x.

## Tasks

- [ ] T1 S1 one: a. Route: inline.
- [ ] T2 S1 two: b. Route: inline.

## Slices

- 1 400-500: a/**
- 2 400-500: b/**

## Notes

## Log

- L1 2026-12-02 user: "x"
`

// startRepo is a repository on feat/x whose plan, in two substacks of one slice each and one thread set
// per slice, the user approved when approved is true.
func startRepo(t *testing.T, approved bool) (repo string, f *fakeAdapter) {
	t.Helper()
	return startRepoWith(t, startDoc, approved)
}

func startRepoWith(t *testing.T, startDoc string, approved bool) (repo string, f *fakeAdapter) {
	t.Helper()
	withBushiConfig(t)
	repo = repoOnBranch(t, "feat/x")
	doc := filepath.Join(repo, ".bushi", "tasks", "x.md")
	writeGateDoc(t, repo, doc, startDoc)
	if approved {
		userSays(t, repo, "yes, approved, chain")
		writeGateDoc(t, repo, doc, startDoc+approval(2, "yes, approved, chain")+"\n")
	}
	return repo, &fakeAdapter{root: t.TempDir(), started: adapter.Started{Handle: "t9"}}
}

func recorded(t *testing.T, repo string, k int) (threads.State, error) {
	t.Helper()
	common, err := threads.CommonDir(repo)
	if err != nil {
		t.Fatal(err)
	}
	return threads.Read(common, "x", k)
}

func TestThreadStartOpensItsSetInItsOwnApprovedWorktree(t *testing.T) {
	repo, f := startRepo(t, true)
	got, err := StartThread(repo, 2, f)
	if err != nil {
		t.Fatal(err)
	}
	wt := filepath.Join(f.root, "feat-x-2-two")
	if got.Worktree != wt || got.Branch != "feat/x-2-two" || got.Handle != "t9" || got.Blocked != "" {
		t.Fatalf("StartThread = %+v", got)
	}
	if b, _ := gitOutput(wt, "rev-parse", "--abbrev-ref", "HEAD"); b != "feat/x-2-two" {
		t.Fatalf("worktree branch = %q", b)
	}
	src, err := os.ReadFile(got.Document)
	start, _ := gitOutput(repo, "rev-parse", "--short", "feat/x")
	if err != nil || !strings.Contains(string(src), "thread: 2\nslices:\n  - 2 two T2 "+start+"\n---") || strings.Contains(string(src), "T1 S1") {
		t.Fatalf("worker document:\n%s", src)
	}
	if r := editRefusal(t, wt, "Edit", filepath.Join(wt, "b", "main.go")); r != "" {
		t.Fatalf("the thread's plan was not approved from the coordinator's: %s", r)
	}
	s, err := recorded(t, repo, 2)
	if err != nil || s.State != threads.Starting || s.Handle != "t9" || s.Branches[0] != "feat/x-2-two" || s.Worktree != wt || s.Adapter != "fake" {
		t.Fatalf("state = %+v, %v", s, err)
	}
	spec := f.launched[0]
	if spec.Name != "bushi-x-2" || spec.Dir != wt || spec.Env["BUSHI_THREAD"] != "2" || spec.Env["BUSHI_PORT"] == "" ||
		strings.Join(spec.Argv, " ") != "claude" || spec.Labels["bushi.task"] != "x" ||
		!strings.HasPrefix(spec.Brief, "<bushi-thread ") || !strings.Contains(spec.Brief, got.Document) {
		t.Fatalf("launch spec = %+v", spec)
	}
}

func TestThreadStartRefusesWithoutLeavingAWorktree(t *testing.T) {
	cases := map[string]func(t *testing.T) (string, *fakeAdapter, int){
		"no Herdr": func(t *testing.T) (string, *fakeAdapter, int) {
			repo, f := startRepo(t, true)
			f.off = true
			return repo, f, 1
		},
		"no such substack": func(t *testing.T) (string, *fakeAdapter, int) {
			repo, f := startRepo(t, true)
			return repo, f, 3
		},
		"plan not approved": func(t *testing.T) (string, *fakeAdapter, int) {
			repo, f := startRepo(t, false)
			return repo, f, 1
		},
	}
	for name, setup := range cases {
		t.Run(name, func(t *testing.T) {
			repo, f, k := setup(t)
			if _, err := StartThread(repo, k, f); err == nil {
				t.Fatal("started")
			}
			if entries, _ := os.ReadDir(f.root); len(entries) != 0 {
				t.Fatalf("left %v", entries)
			}
			if out, _ := gitOutput(repo, "branch", "--list", "feat/x-*"); out != "" {
				t.Fatalf("left branch %q", out)
			}
			if len(f.launched) != 0 {
				t.Fatal("launched a session")
			}
			if _, err := recorded(t, repo, k); err == nil {
				t.Fatal("recorded a thread")
			}
		})
	}
}

func TestThreadStartRefusesARecordedThreadAndPastTheCap(t *testing.T) {
	repo, f := startRepo(t, true)
	if _, err := StartThread(repo, 1, f); err != nil {
		t.Fatal(err)
	}
	if _, err := StartThread(repo, 1, f); err == nil || !strings.Contains(err.Error(), "already recorded") {
		t.Fatalf("second start of thread 1: %v", err)
	}
	common, _ := threads.CommonDir(repo)
	if err := threads.Create(common, threads.State{Task: "x", Thread: 5}); err != nil {
		t.Fatal(err)
	}
	if _, err := StartThread(repo, 2, f); err == nil || !strings.Contains(err.Error(), "the cap is 2") {
		t.Fatalf("third running thread: %v", err)
	}
	if err := threads.Set(common, "x", 5, threads.Ready, ""); err != nil {
		t.Fatal(err)
	}
	if _, err := StartThread(repo, 2, f); err != nil {
		t.Fatalf("a ready thread still counted against the cap: %v", err)
	}
}

func TestAStartBlockedByADialogFocusesItsTabAndPressesNothing(t *testing.T) {
	repo, f := startRepo(t, true)
	f.started.Blocked = "trust"
	got, err := StartThread(repo, 1, f)
	if err != nil || got.Blocked != "trust" {
		t.Fatalf("StartThread = %+v, %v", got, err)
	}
	if s, _ := recorded(t, repo, 1); s.State != threads.Blocked || s.Reason != "trust" {
		t.Fatalf("state = %+v", s)
	}
	if strings.Join(f.focused, ",") != "t9" {
		t.Fatalf("focused %v", f.focused)
	}
}

func TestStartingABlockedThreadAgainSendsItsBriefOnceTheDialogIsAnswered(t *testing.T) {
	repo, f := startRepo(t, true)
	f.started.Blocked = "trust"
	if _, err := StartThread(repo, 1, f); err != nil {
		t.Fatal(err)
	}
	f.sendErr = adapter.ErrBlocked
	if got, err := StartThread(repo, 1, f); err != nil || got.Blocked != "trust" || len(f.focused) != 2 {
		t.Fatalf("still blocked: %+v, %v, focused %v", got, err, f.focused)
	}
	if s, _ := recorded(t, repo, 1); s.State != threads.Blocked {
		t.Fatalf("state = %+v", s)
	}
	f.sendErr = nil
	if _, err := StartThread(repo, 1, f); err != nil {
		t.Fatal(err)
	}
	if s, _ := recorded(t, repo, 1); s.State != threads.Starting || len(f.launched) != 1 || len(f.sent) != 2 || !strings.HasPrefix(f.sent[1], "t9 <bushi-thread ") {
		t.Fatalf("state = %+v, launches %d, sends %v", s, len(f.launched), f.sent)
	}
}

func TestAFailedLaunchIsRecordedAsFailed(t *testing.T) {
	repo, f := startRepo(t, true)
	f.err = errors.New("thread t9 did not settle after start-up: exit")
	if _, err := StartThread(repo, 1, f); err == nil {
		t.Fatal("no error")
	}
	if s, _ := recorded(t, repo, 1); s.State != threads.Failed || !strings.Contains(s.Reason, "did not settle") || s.Handle != "t9" {
		t.Fatalf("state = %+v", s)
	}
}

func TestThreadStartPassesTheLaunchingShellsBushiAndEngramVariables(t *testing.T) {
	repo, f := startRepo(t, true)
	t.Setenv("CLAUDE_CONFIG_DIR", "/c")
	t.Setenv("BUSHI_HOME", "/b")
	t.Setenv("ENGRAM_PORT", "7999")
	t.Setenv("ENGRAM_DATA_DIR", "/e")
	t.Setenv("ENGRAM_SOCKET", "/s")
	t.Setenv("ENGRAM_TOKEN", "secret")
	t.Setenv("OTHER_VAR", "no")
	if _, err := StartThread(repo, 1, f); err != nil {
		t.Fatal(err)
	}
	env := f.launched[0].Env
	for k, v := range map[string]string{"CLAUDE_CONFIG_DIR": "/c", "BUSHI_HOME": "/b", "ENGRAM_PORT": "7999", "ENGRAM_DATA_DIR": "/e", "ENGRAM_SOCKET": "/s", "BUSHI_THREAD": "1"} {
		if env[k] != v {
			t.Errorf("%s = %q, want %q", k, env[k], v)
		}
	}
	for _, k := range []string{"ENGRAM_TOKEN", "OTHER_VAR"} {
		if _, ok := env[k]; ok {
			t.Errorf("%s passed to the thread", k)
		}
	}
}

// noneRecorded fails when StartThread left a state file or a worktree behind.
func noneRecorded(t *testing.T, repo string, f *fakeAdapter, k int) {
	t.Helper()
	if _, err := recorded(t, repo, k); err == nil {
		t.Errorf("thread %d recorded", k)
	}
	if entries, _ := os.ReadDir(f.root); len(entries) != 0 {
		t.Errorf("worktrees left: %v", entries)
	}
}

func TestThreadStartRefusesAPlanWithoutThreads(t *testing.T) {
	repo, f := startRepoWith(t, strings.Replace(startDoc, "threads: 1 2\n", "", 1), true)
	if _, err := StartThread(repo, 1, f); err == nil || !strings.Contains(err.Error(), "no threads: line; write the sets") {
		t.Fatalf("start without threads: %v", err)
	}
	noneRecorded(t, repo, f, 1)
}

func TestThreadStartFollowsTheStartRule(t *testing.T) {
	small := strings.NewReplacer("- 1 400-500: a/**", "- 1 100-200: a/**").Replace(startDoc)
	repo, f := startRepoWith(t, small, true)
	if _, err := StartThread(repo, 1, f); err == nil || !strings.Contains(err.Error(), "under the 400") {
		t.Fatalf("start of a small set: %v", err)
	}
	noneRecorded(t, repo, f, 1)
}

func TestThreadStartRefusesAThreadRecordedAsASubstack(t *testing.T) {
	repo, f := startRepo(t, true)
	common, _ := threads.CommonDir(repo)
	old := filepath.Join(common, "bushi", "threads", "x", "1.json")
	os.MkdirAll(filepath.Dir(old), 0o755)
	os.WriteFile(old, []byte(`{"version": 1, "task": "x", "thread": 1, "slices": [1], "state": "blocked", "reason": "trust"}`), 0o644)
	if _, err := StartThread(repo, 2, f); err == nil || !strings.Contains(err.Error(), "recorded when a thread was a substack") || !strings.Contains(err.Error(), "bushi thread clean 1") {
		t.Fatalf("start beside an old record: %v", err)
	}
	if _, err := StartThread(repo, 1, f); err == nil || !strings.Contains(err.Error(), "recorded when a thread was a substack") {
		t.Fatalf("resume of an old record: %v", err)
	}
	if got, _ := recorded(t, repo, 1); got.Version != 1 || got.State != threads.Blocked {
		t.Errorf("old record changed: %+v", got)
	}
	noneRecorded(t, repo, f, 2)
}

func TestThreadStartUsesTheConfiguredCap(t *testing.T) {
	// Under a cap of 1 only the coordinator's own slice can run beside a thread.
	repo, f := startRepoWith(t, withSliceThree(startDoc, "- 3 400-500: c/**\n"), true)
	cfg := config.Path(os.Getenv("CLAUDE_CONFIG_DIR"))
	os.MkdirAll(filepath.Dir(cfg), 0o755)
	os.WriteFile(cfg, []byte(`{"schema": 6, "threadCap": 1}`), 0o644)
	if _, err := StartThread(repo, 1, f); err != nil {
		t.Fatal(err)
	}
	if _, err := StartThread(repo, 2, f); err == nil || !strings.Contains(err.Error(), "the cap is 1") {
		t.Fatalf("second thread under a cap of 1: %v", err)
	}
}

func TestAThreadCannotStartThreads(t *testing.T) {
	repo, f := startRepo(t, true)
	res, err := StartThread(repo, 1, f)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := StartThread(res.Worktree, 2, f); err == nil || !strings.Contains(err.Error(), "a thread cannot start threads of its own") {
		t.Fatalf("start from a thread's worktree: %v", err)
	}
	if _, err := recorded(t, repo, 2); err == nil {
		t.Error("thread 2 recorded")
	}
}

// withSliceThree adds slice 3 (task T3) to doc with the ## Slices line line.
func withSliceThree(doc, line string) string {
	return strings.NewReplacer("  - 2 two T2\n", "  - 2 two T2\n  - 3 three T3\n",
		"- [ ] T2 S1 two: b. Route: inline.\n", "- [ ] T2 S1 two: b. Route: inline.\n- [ ] T3 S1 three: c. Route: inline.\n",
		"- 2 400-500: b/**\n", "- 2 400-500: b/**\n"+line).Replace(doc)
}

// asVersion1 rewrites thread k's state file as one recorded when a thread was a substack.
func asVersion1(t *testing.T, repo string, k int) string {
	t.Helper()
	common, _ := threads.CommonDir(repo)
	path := filepath.Join(common, "bushi", "threads", "x", fmt.Sprintf("%d.json", k))
	src, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(src, &m); err != nil {
		t.Fatal(err)
	}
	m["version"] = 1
	out, _ := json.Marshal(m)
	if err := os.WriteFile(path, out, 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestAVersion1RecordIsKeptRefusedAndCleaned(t *testing.T) {
	repo, f := twoThreads(t)
	path := asVersion1(t, repo, 1)
	s1, _ := recorded(t, repo, 1)
	stopIn(t, s1.Worktree, false)
	if got, _ := recorded(t, repo, 1); got.Version != 1 {
		t.Fatalf("the Stop hook rewrote the version: %+v", got)
	}
	f.events = []adapter.Event{{Handle: "t1", Kind: "blocked"}}
	if _, err := WaitThreads(repo, time.Second, f); err != nil {
		t.Fatal(err)
	}
	if got, _ := recorded(t, repo, 1); got.Version != 1 || got.State != threads.Blocked {
		t.Fatalf("bushi thread wait rewrote the version: %+v", got)
	}
	want, _ := os.ReadFile(path)
	for _, k := range []int{1, 2, 3} {
		if _, err := StartThread(repo, k, f); err == nil || !strings.Contains(err.Error(), "recorded when a thread was a substack") {
			t.Fatalf("start %d beside a version-1 record: %v", k, err)
		}
		if got, _ := os.ReadFile(path); string(got) != string(want) {
			t.Fatalf("start %d changed the version-1 record:\n%s", k, got)
		}
	}
	if _, err := CleanThread(repo, 1, f); err != nil {
		t.Fatalf("clean of a version-1 record: %v", err)
	}
	if _, err := StartThread(repo, 1, f); err != nil {
		t.Fatalf("restart after clean: %v", err)
	}
	if got, _ := recorded(t, repo, 1); got.Version != threads.StateVersion {
		t.Fatalf("restart recorded version %d", got.Version)
	}
}

func TestAnotherTasksVersion1RecordDoesNotBlock(t *testing.T) {
	repo, f := startRepo(t, true)
	common, _ := threads.CommonDir(repo)
	old := filepath.Join(common, "bushi", "threads", "y", "1.json")
	os.MkdirAll(filepath.Dir(old), 0o755)
	os.WriteFile(old, []byte(`{"version": 1, "task": "y", "thread": 1, "slices": [1], "state": "working"}`), 0o644)
	if _, err := StartThread(repo, 1, f); err != nil {
		t.Fatalf("start beside another task's version-1 record: %v", err)
	}
	if got, _ := recorded(t, repo, 1); got.Version != threads.StateVersion {
		t.Fatalf("recorded version %d", got.Version)
	}
}

func TestANonContiguousSetStartsAsOneThread(t *testing.T) {
	doc := strings.Replace(withSliceThree(startDoc, "- 3 10-20: c/**\n"), "threads: 1 2\n", "threads: 1,3 2\n", 1)
	repo, f := startRepoWith(t, doc, true)
	got, err := StartThread(repo, 1, f)
	if err != nil {
		t.Fatal(err)
	}
	if got.Branch != "feat/x-1-one" {
		t.Errorf("branch %s", got.Branch)
	}
	src, _ := os.ReadFile(got.Document)
	if !strings.Contains(string(src), "  - 1 one T1 ") || !strings.Contains(string(src), "\n  - 3 three T3\n") || strings.Contains(string(src), "  - 2 two T2") {
		t.Errorf("thread document rows:\n%s", src)
	}
	s, _ := recorded(t, repo, 1)
	if fmt.Sprint(s.Slices) != "[1 3]" || s.Version != threads.StateVersion {
		t.Errorf("recorded %+v", s)
	}
}
