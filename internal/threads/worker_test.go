package threads

import (
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/taskdoc"
)

const parentDoc = `---
task: x
branch: feat/x
base: main
base-commit: abc1234
test: go test ./...
created: 2026-12-04
budget: 400
budget-source: default
forecast: 800-1000
delivery: chain
publish: substack
substacks: 2
threads: 1,2 3,4
slices:
  - 1 one T1 abc1234
  - 2 two T2
  - 3 three T3,T4
  - 4 four T5
---

Goal.

## Specs

- S1 [test]: "x"

## Scope

- In: x.

## Tasks

- [x] T1 S1 one: a. Route: inline. Commit abc1234.
- [ ] T2 S1 two: b. Route: inline.
- [ ] T3 S1 three: c. Route: inline.
- [ ] T4 S1 four: d. Route: inline.
- [ ] T5 S1 five: e. Route: inline.

## Notes

## Log

- L1 2026-12-04 user: "x"
`

func TestAWorkerDocumentHoldsOnlyItsSet(t *testing.T) {
	got, rows, err := WorkerDocument([]byte(parentDoc), 2, "def5678")
	if err != nil {
		t.Fatal(err)
	}
	s := string(got)
	for _, want := range []string{"thread: 2\nslices:\n  - 3 three T3,T4 def5678\n  - 4 four T5\n---", "- [ ] T3 S1", "- [ ] T4 S1", "- [ ] T5 S1", "## Specs\n\n- S1 [test]: \"x\"", "- L1 2026-12-04 user"} {
		if !strings.Contains(s, want) {
			t.Errorf("worker document lacks %q:\n%s", want, s)
		}
	}
	for _, gone := range []string{"substacks:", "publish:", "1 one T1", "2 two T2", "T1 S1", "T2 S1"} {
		if strings.Contains(s, gone) {
			t.Errorf("worker document keeps %q", gone)
		}
	}
	if len(rows) != 2 || rows[0].Number != 3 || rows[0].Name != "three" || rows[1].Number != 4 {
		t.Errorf("rows = %+v", rows)
	}
	if r := taskdoc.Check("x", got); len(r.Errors) > 0 {
		t.Fatalf("worker document does not validate: %v", r.Errors)
	}
}

func TestASetStartsAtItsFirstSliceAndNeedNotBeContiguous(t *testing.T) {
	got, rows, err := WorkerDocument([]byte(parentDoc), 1, "def5678")
	if err != nil || len(rows) != 2 || !strings.Contains(string(got), "  - 1 one T1 def5678\n  - 2 two T2\n---") {
		t.Fatalf("set 1: %v %+v\n%s", err, rows, got)
	}
	gaps := strings.Replace(parentDoc, "substacks: 2\nthreads: 1,2 3,4\n", "threads: 2,4 3\n", 1)
	got, rows, err = WorkerDocument([]byte(gaps), 1, "def5678")
	if err != nil || len(rows) != 2 || !strings.Contains(string(got), "slices:\n  - 2 two T2 def5678\n  - 4 four T5\n---") || strings.Contains(string(got), "T3 S1") {
		t.Fatalf("set 2,4: %v %+v\n%s", err, rows, got)
	}
}

func TestAPlanWithoutThreadsStartsNoThread(t *testing.T) {
	whole := strings.Replace(parentDoc, "threads: 1,2 3,4\n", "", 1)
	if _, _, err := WorkerDocument([]byte(whole), 1, "def5678"); err == nil || !strings.Contains(err.Error(), "no threads: line") {
		t.Fatalf("a plan without threads: %v", err)
	}
}

func TestAThreadNumberWithNoSetIsRefused(t *testing.T) {
	for _, k := range []int{0, 3} {
		if _, _, err := WorkerDocument([]byte(parentDoc), k, "def5678"); err == nil {
			t.Errorf("thread %d accepted", k)
		}
	}
	if _, _, err := WorkerDocument([]byte(strings.Replace(parentDoc, "delivery: chain", "delivery: chain\nthread: 1", 1)), 1, "def5678"); err == nil {
		t.Error("a thread's own document started a thread")
	}
}

func TestAWorkerDocumentKeepsOnlyItsSlicesDependencies(t *testing.T) {
	src := strings.Replace(parentDoc, "substacks: 2\n", "substacks: 2\nafter: 2:1 3:1 4:2,3\n", 1)
	got, _, err := WorkerDocument([]byte(src), 2, "def5678")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "\nafter: 3:1 4:2,3\n") {
		t.Fatalf("worker document lacks its own after entries:\n%s", got)
	}
	got, _, err = WorkerDocument([]byte(src), 1, "def5678")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "\nafter: 2:1\n") {
		t.Fatalf("worker document 1 lacks after: 2:1:\n%s", got)
	}
}

func TestAWorkerWithNoDependenciesHasNoAfterLine(t *testing.T) {
	src := strings.Replace(parentDoc, "substacks: 2\n", "substacks: 2\nafter: 4:3\n", 1)
	got, _, err := WorkerDocument([]byte(src), 1, "def5678")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(got), "after:") {
		t.Fatalf("worker document keeps an after line with no entry of its own:\n%s", got)
	}
}

func TestAWorkerDocumentDropsThreads(t *testing.T) {
	src := strings.Replace(parentDoc, "substacks: 2\n", "substacks: 2\nthreads: 1,2 3,4\n", 1)
	got, _, err := WorkerDocument([]byte(src), 2, "def5678")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(got), "threads:") {
		t.Fatalf("worker document keeps threads:\n%s", got)
	}
}

func TestAHeadingInAFenceOutsideSlicesStaysInTheWorkerDocument(t *testing.T) {
	slices := "## Slices\n\n- 1 10-20: a.go\n- 3 30-40: c/**\n- 4 1-2: d.go\n\n## Notes\n"
	example := "```\n## Slices\n- 9 1-2: q.go\n## Log\n- [ ] T9 S1 nine: z. Route: inline.\n```\n"
	for name, c := range map[string][2]string{
		"notes": {"## Notes\n", "## Notes\n\nExample:\n\n" + example + "\nAfter the example.\n"},
		"specs": {"- S1 [test]: \"x\"\n", "- S1 [test]: \"x\"\n\n" + example + "\n- S2 [test]: \"after the example\"\n"},
	} {
		src := strings.Replace(strings.Replace(parentDoc, "## Notes\n", slices, 1), c[0], c[1], 1)
		// A task line of no slice is left out even inside a fence: the readers of a thread's next task read fences.
		kept := strings.Replace(example+strings.SplitN(c[1], example, 2)[1], "- [ ] T9 S1 nine: z. Route: inline.\n", "", 1)
		for k := 1; k <= 2; k++ {
			got, _, err := WorkerDocument([]byte(src), k, "def5678")
			if err != nil {
				t.Errorf("%s: thread %d: %v", name, k, err)
				continue
			}
			if !strings.Contains(string(got), kept) || strings.Contains(string(got), "T9") {
				t.Errorf("%s: thread %d lost the fenced example or the text after it, or kept T9:\n%s", name, k, got)
			}
		}
	}
}

func TestAWorkerDocumentKeepsOnlyItsSlicesFiles(t *testing.T) {
	src := strings.Replace(parentDoc, "## Notes\n", "## Slices\n\n- 1 10-20: a.go\n- 3 30-40: c/**\n- 4 1-2: d.go\n\n## Notes\n", 1)
	got, _, err := WorkerDocument([]byte(src), 2, "def5678")
	if err != nil {
		t.Fatal(err)
	}
	s := string(got)
	if !strings.Contains(s, "## Slices\n\n- 3 30-40: c/**\n- 4 1-2: d.go\n") || strings.Contains(s, "a.go") {
		t.Fatalf("worker document does not hold only slices 3 and 4's lines:\n%s", s)
	}
}

func TestAFencedTaskLineStaysOnlyInItsOwnThread(t *testing.T) {
	F := strings.Repeat(string(rune(96)), 3)
	src := strings.Replace(parentDoc, "## Notes\n", "## Notes\n\n"+F+"\n## Tasks\n- [ ] T3 S1 three: z. Route: inline.\n"+F+"\n\nAfter.\n", 1)
	for k, want := range map[int]bool{1: false, 2: true} {
		got, _, err := WorkerDocument([]byte(src), k, "def5678")
		if err != nil {
			t.Fatalf("thread %d: %v", k, err)
		}
		if has := strings.Contains(string(got), F+"\n## Tasks\n- [ ] T3 S1 three: z."); has != want {
			t.Errorf("thread %d keeps the fenced T3: %v, want %v:\n%s", k, has, want, got)
		}
		if !strings.Contains(string(got), "## Tasks\n") || !strings.Contains(string(got), "\nAfter.\n") {
			t.Errorf("thread %d lost the rest of the fenced block:\n%s", k, got)
		}
	}
}
