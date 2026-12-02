package claude

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const gateDoc = `---
task: x
branch: feat/x
base: main
base-commit: BASE
test: go test ./...
created: 2026-12-02
budget: 400
budget-source: default
forecast: 500-700
delivery: DELIVERY
slices:
  - 1 one T1
  - 2 two T2
---

Goal.

## Specs

- S1 [test]: "x"

## Tasks

- [ ] T1 S1 one: a. Route: inline.
- [ ] T2 S1 two: b. Route: inline.

## Log

- L1 2026-12-02 user: "x"
`

// gateRepo returns a repository on feat/x holding the task document with the given delivery.
func gateRepo(t *testing.T, delivery string) (repo, doc string) {
	t.Helper()
	withBushiConfig(t)
	repo = repoOnBranch(t, "feat/x")
	doc = filepath.Join(repo, ".bushi", "tasks", "x.md")
	writeGateDoc(t, repo, doc, strings.Replace(gateDoc, "DELIVERY", delivery, 1))
	return repo, doc
}

// writeGateDoc writes the task document and runs PostToolUse for the write, as an Edit would.
func writeGateDoc(t *testing.T, repo, doc, src string) {
	t.Helper()
	base := shortRef(t, repo, "main")
	if err := os.MkdirAll(filepath.Dir(doc), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(doc, []byte(strings.Replace(src, "BASE", base, 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(map[string]any{"cwd": repo, "session_id": "s1", "tool_name": "Edit", "tool_input": map[string]any{"file_path": doc}})
	if err := PostToolUse(bytes.NewReader(raw), &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
}

func userSays(t *testing.T, repo, prompt string) {
	t.Helper()
	raw, _ := json.Marshal(map[string]any{"cwd": repo, "session_id": "s1", "prompt": prompt})
	if err := UserPromptSubmit(bytes.NewReader(raw), &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
}

// editRefusal runs the edit gate for path and returns its refusal reason, empty when the edit may run.
func editRefusal(t *testing.T, repo, tool, path string) string {
	t.Helper()
	key := "file_path"
	if tool == "NotebookEdit" {
		key = "notebook_path"
	}
	raw, _ := json.Marshal(map[string]any{"cwd": repo, "session_id": "s1", "tool_name": tool, "tool_input": map[string]any{key: path}})
	var out bytes.Buffer
	if err := PreToolUseEdit(bytes.NewReader(raw), &out); err != nil {
		t.Fatal(err)
	}
	if out.Len() == 0 {
		return ""
	}
	var o hookOutput
	if err := json.Unmarshal(out.Bytes(), &o); err != nil || o.HookSpecificOutput == nil || o.HookSpecificOutput.PermissionDecision != "deny" {
		t.Fatalf("gate output %s", out.String())
	}
	return o.HookSpecificOutput.PermissionDecisionReason
}

func TestSourceEditsWaitForThePlanApprovalAndTheStrategy(t *testing.T) {
	repo, doc := gateRepo(t, "")
	src := filepath.Join(repo, "a.go")
	for _, tool := range []string{"Edit", "Write", "NotebookEdit"} {
		if got := editRefusal(t, repo, tool, src); !strings.Contains(got, "waits for the user's approval") || !strings.Contains(got, "Stacked or Chain") {
			t.Errorf("%s before any answer: %q", tool, got)
		}
	}
	if got := editRefusal(t, repo, "Edit", doc); got != "" {
		t.Errorf("editing the task document: %q", got)
	}
	userSays(t, repo, "si, me parece bien")
	if got := editRefusal(t, repo, "Edit", src); !strings.Contains(got, "Stacked or Chain") {
		t.Errorf("after a yes without a strategy: %q", got)
	}
	userSays(t, repo, "si vamos con stacked")
	if got := editRefusal(t, repo, "Edit", src); !strings.Contains(got, "delivery: stacked") {
		t.Errorf("after stacked with delivery empty: %q", got)
	}
	writeGateDoc(t, repo, doc, strings.Replace(gateDoc, "DELIVERY", "stacked", 1))
	if got := editRefusal(t, repo, "Edit", src); got != "" {
		t.Errorf("approved with delivery: stacked: %q", got)
	}
	writeGateDoc(t, repo, doc, strings.Replace(gateDoc, "DELIVERY", "chain", 1))
	if got := editRefusal(t, repo, "Edit", src); !strings.Contains(got, "the user chose stacked") {
		t.Errorf("delivery changed to chain: %q", got)
	}
}

func TestAnAnswerNamingBothStrategiesPicksNone(t *testing.T) {
	repo, _ := gateRepo(t, "stacked")
	userSays(t, repo, "stacked o chain, no se")
	if got := editRefusal(t, repo, "Edit", filepath.Join(repo, "a.go")); !strings.Contains(got, "Stacked or Chain") {
		t.Errorf("after naming both: %q", got)
	}
}

func TestAnApprovedPlanThatGainsATaskWaitsForTheNextAnswer(t *testing.T) {
	repo, doc := gateRepo(t, "chain")
	userSays(t, repo, "chain")
	src := filepath.Join(repo, "a.go")
	if got := editRefusal(t, repo, "Edit", src); got != "" {
		t.Fatalf("approved: %q", got)
	}
	grown := strings.Replace(strings.Replace(gateDoc, "DELIVERY", "chain", 1), "  - 2 two T2\n", "  - 2 two T2,T3\n", 1)
	grown = strings.Replace(grown, "- [ ] T2 S1 two: b. Route: inline.\n", "- [ ] T2 S1 two: b. Route: inline.\n- [ ] T3 S1 three: c. Route: inline.\n", 1)
	writeGateDoc(t, repo, doc, grown)
	if got := editRefusal(t, repo, "Write", src); !strings.Contains(got, "what changed in it") {
		t.Errorf("after the plan gained a task: %q", got)
	}
	userSays(t, repo, "si")
	if got := editRefusal(t, repo, "Write", src); got != "" {
		t.Errorf("after the yes to the change: %q", got)
	}
}

func TestStartingASliceKeepsThePlanApproved(t *testing.T) {
	repo, doc := gateRepo(t, "stacked")
	userSays(t, repo, "stacked")
	started := strings.Replace(strings.Replace(gateDoc, "DELIVERY", "stacked", 1), "  - 1 one T1\n", "  - 1 one T1 BASE\n", 1)
	writeGateDoc(t, repo, doc, strings.Replace(started, "BASE", shortRef(t, repo, "main"), 1))
	if got := editRefusal(t, repo, "Edit", filepath.Join(repo, "a.go")); got != "" {
		t.Errorf("after a slice start sha: %q", got)
	}
}

func TestTheGatePassesWithoutAPlanOrOutsideTheRepository(t *testing.T) {
	repo, doc := gateRepo(t, "")
	if got := editRefusal(t, repo, "Edit", filepath.Join(t.TempDir(), "notes.md")); got != "" {
		t.Errorf("a file outside the repository: %q", got)
	}
	unsliced := strings.Replace(strings.Replace(gateDoc, "DELIVERY", "", 1), "  - 1 one T1\n  - 2 two T2\n", "", 1)
	writeGateDoc(t, repo, doc, unsliced)
	if got := editRefusal(t, repo, "Edit", filepath.Join(repo, "a.go")); got != "" {
		t.Errorf("a document without slices: %q", got)
	}
	other := repoOnBranch(t, "feat/y")
	if got := editRefusal(t, other, "Edit", filepath.Join(other, "a.go")); got != "" {
		t.Errorf("a branch without a task document: %q", got)
	}
}

func TestADocumentWhoseBranchAlreadyHasCommitsStartsApproved(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	commitFile(t, repo, "a.go", "package x\n", "feat: a")
	doc := filepath.Join(repo, ".bushi", "tasks", "x.md")
	writeGateDoc(t, repo, doc, strings.Replace(gateDoc, "DELIVERY", "chain", 1))
	if got := editRefusal(t, repo, "Edit", filepath.Join(repo, "b.go")); got != "" {
		t.Errorf("work already underway: %q", got)
	}
}
