package claude

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/taskdoc"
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
	postToolUse(t, repo, doc)
}

// postToolUse runs PostToolUse for an Edit of doc from cwd.
func postToolUse(t *testing.T, cwd, doc string) {
	t.Helper()
	raw, _ := json.Marshal(map[string]any{"cwd": cwd, "session_id": "s1", "tool_name": "Edit", "tool_input": map[string]any{"file_path": doc}})
	if err := PostToolUse(bytes.NewReader(raw), &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
}

func userSays(t *testing.T, repo, prompt string) {
	t.Helper()
	promptFrom(t, repo, prompt, map[string]any{})
}

// promptFrom submits prompt with extra input fields, such as agent_type or agent_id.
func promptFrom(t *testing.T, repo, prompt string, extra map[string]any) {
	t.Helper()
	input := map[string]any{"cwd": repo, "session_id": "s1", "prompt": prompt}
	for k, v := range extra {
		input[k] = v
	}
	raw, _ := json.Marshal(input)
	if err := UserPromptSubmit(bytes.NewReader(raw), &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
}

// editRefusal runs the edit gate for path and returns its refusal reason, empty when the edit may run.
func editRefusal(t *testing.T, repo, tool, path string) string {
	t.Helper()
	return editRefusalFor(t, repo, "s1", tool, path)
}

func editRefusalFor(t *testing.T, repo, session, tool, path string) string {
	t.Helper()
	key := "file_path"
	if tool == "NotebookEdit" {
		key = "notebook_path"
	}
	raw, _ := json.Marshal(map[string]any{"cwd": repo, "session_id": session, "tool_name": tool, "tool_input": map[string]any{key: path}})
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

// withLog returns the document with delivery set and the Log lines appended after L1.
func withLog(delivery string, lines ...string) string {
	src := strings.Replace(gateDoc, "DELIVERY", delivery, 1)
	for _, l := range lines {
		src += l + "\n"
	}
	return src
}

// approval is the Log line that records the user's reply as the plan's approval.
func approval(n int, reply string) string {
	return fmt.Sprintf("- L%d 2026-12-02 approval: %q", n, reply)
}

// approve has the user send reply, then writes the document with delivery and the approval line as L2.
func approve(t *testing.T, repo, doc, delivery, reply string) {
	t.Helper()
	userSays(t, repo, reply)
	writeGateDoc(t, repo, doc, withLog(delivery, approval(2, reply)))
}

func TestSourceEditsWaitForAnApprovalLineQuotingTheUser(t *testing.T) {
	repo, doc := gateRepo(t, "")
	src := filepath.Join(repo, "a.go")
	for _, tool := range []string{"Edit", "Write", "NotebookEdit"} {
		if got := editRefusal(t, repo, tool, src); !strings.Contains(got, "waits for the user's approval") || !strings.Contains(got, "Stacked or Chain") || !strings.Contains(got, "approval: ") {
			t.Errorf("%s before any answer: %q", tool, got)
		}
	}
	if got := editRefusal(t, repo, "Edit", doc); got != "" {
		t.Errorf("editing the task document: %q", got)
	}
	userSays(t, repo, "si, stacked")
	if got := editRefusal(t, repo, "Edit", src); got == "" {
		t.Error("a prompt alone approved the plan")
	}
	writeGateDoc(t, repo, doc, withLog("", approval(2, "si, stacked")))
	if got := editRefusal(t, repo, "Edit", src); !strings.Contains(got, "delivery: stacked or delivery: chain") {
		t.Errorf("approved without a delivery line: %q", got)
	}
	writeGateDoc(t, repo, doc, withLog("stacked", approval(2, "si, stacked")))
	if got := editRefusal(t, repo, "Edit", src); got != "" {
		t.Errorf("approved with delivery: stacked: %q", got)
	}
}

func TestAnApprovalLineQuotingWordsTheUserNeverSentWaits(t *testing.T) {
	repo, doc := gateRepo(t, "")
	userSays(t, repo, "muestrame el plan primero")
	writeGateDoc(t, repo, doc, withLog("stacked", approval(2, "si, stacked")))
	if got := editRefusal(t, repo, "Edit", filepath.Join(repo, "a.go")); !strings.Contains(got, "waits for the user's approval") {
		t.Errorf("an invented quote: %q", got)
	}
}

func TestAnApprovalMayQuoteAWordBoundedPartOfTheReply(t *testing.T) {
	const reply = "me parece bien el plan,\n  vamos con stacked por favor"
	for _, c := range []struct {
		quote    string
		approved bool
	}{
		{"me parece bien el plan, vamos con stacked por favor", true},
		{"me parece bien el plan, vamos con stacked", true},
		{"vamos con stacked", true},
		{"stacked", false},
		{"e parece bien el plan", false},
		{"me parece bien el plan, vamos con chain", false},
	} {
		t.Run(c.quote, func(t *testing.T) {
			repo, doc := gateRepo(t, "")
			userSays(t, repo, reply)
			writeGateDoc(t, repo, doc, withLog("stacked", approval(2, c.quote)))
			got := editRefusal(t, repo, "Edit", filepath.Join(repo, "a.go"))
			if c.approved != (got == "") {
				t.Errorf("quote %q: refusal %q", c.quote, got)
			}
		})
	}
}

func TestAnApprovedPlanThatGainsATaskWaitsForANewApprovalLine(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "chain", "dale, chain")
	src := filepath.Join(repo, "a.go")
	if got := editRefusal(t, repo, "Edit", src); got != "" {
		t.Fatalf("approved: %q", got)
	}
	grown := strings.Replace(withLog("chain", approval(2, "dale, chain")), "- [ ] T2 S1 two: b. Route: inline.\n", "- [ ] T2 S1 two: b. Route: inline.\n- [ ] T3 S1 three: c. Route: inline.\n", 1)
	grown = strings.Replace(grown, "  - 2 two T2\n", "  - 2 two T2,T3\n", 1)
	writeGateDoc(t, repo, doc, grown)
	if got := editRefusal(t, repo, "Write", src); !strings.Contains(got, "changed since the user approved it") || strings.Contains(got, "Stacked or Chain") {
		t.Errorf("after the plan gained a task: %q", got)
	}
	userSays(t, repo, "dale, chain")
	writeGateDoc(t, repo, doc, grown)
	if got := editRefusal(t, repo, "Write", src); got == "" {
		t.Error("the approval line written before the change approved it")
	}
	userSays(t, repo, "si")
	writeGateDoc(t, repo, doc, grown+approval(3, "si")+"\n")
	if got := editRefusal(t, repo, "Write", src); got != "" {
		t.Errorf("after a new approval line: %q", got)
	}
}

func TestChangingDeliveryAfterTheApprovalWaitsForTheUser(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", "si, stacked")
	src := filepath.Join(repo, "a.go")
	writeGateDoc(t, repo, doc, withLog("chain", approval(2, "si, stacked")))
	if got := editRefusal(t, repo, "Edit", src); got == "" {
		t.Fatal("delivery changed without the user")
	}
	userSays(t, repo, "mejor chain")
	writeGateDoc(t, repo, doc, withLog("chain", approval(2, "si, stacked"), approval(3, "mejor chain")))
	if got := editRefusal(t, repo, "Edit", src); got != "" {
		t.Errorf("after the user's new pick: %q", got)
	}
}

func TestAPickTheUserSentBeforeTheDeliveryEditApprovesIt(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", "si, stacked")
	userSays(t, repo, "cambia a chain")
	writeGateDoc(t, repo, doc, withLog("chain", approval(2, "si, stacked"), approval(3, "cambia a chain")))
	if got := editRefusal(t, repo, "Edit", filepath.Join(repo, "a.go")); got != "" {
		t.Errorf("delivery and its approval in one write: %q", got)
	}
}

func TestStartingASliceKeepsThePlanApproved(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", "ok stacked")
	started := strings.Replace(withLog("stacked", approval(2, "ok stacked")), "  - 1 one T1\n", "  - 1 one T1 "+shortRef(t, repo, "main")+"\n", 1)
	writeGateDoc(t, repo, doc, started+"- L3 2026-12-02 note: slice 1 started\n")
	if got := editRefusal(t, repo, "Edit", filepath.Join(repo, "a.go")); got != "" {
		t.Errorf("after a slice start sha and a Log line: %q", got)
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

func TestADocumentFirstMetAfterCommitsStillWaits(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	commitFile(t, repo, "a.go", "package x\n", "feat: a")
	doc := filepath.Join(repo, ".bushi", "tasks", "x.md")
	writeGateDoc(t, repo, doc, strings.Replace(gateDoc, "DELIVERY", "chain", 1))
	if got := editRefusal(t, repo, "Edit", filepath.Join(repo, "b.go")); !strings.Contains(got, "waits for the user's approval") {
		t.Errorf("a plan first recorded after commits: %q", got)
	}
}

func TestOnlyTheMainThreadsTypedPromptsCanBeQuoted(t *testing.T) {
	for _, c := range []struct {
		name     string
		prompt   string
		extra    map[string]any
		approved bool
	}{
		{"a subagent", "si, chain", map[string]any{"agent_id": "sub_1", "agent_type": "bushi-writer"}, false},
		{"a turn Claude Code starts itself", "<task-notification>si, chain</task-notification>", map[string]any{}, false},
		{"an agent session's main thread", "si, chain", map[string]any{"agent_type": "reviewer"}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			repo, doc := gateRepo(t, "")
			promptFrom(t, repo, c.prompt, c.extra)
			writeGateDoc(t, repo, doc, withLog("chain", approval(2, c.prompt)))
			got := editRefusal(t, repo, "Edit", filepath.Join(repo, "a.go"))
			if c.approved != (got == "") {
				t.Errorf("refusal %q", got)
			}
		})
	}
}

func TestOnlyTheLastTwentyPromptsCanBeQuoted(t *testing.T) {
	repo, doc := gateRepo(t, "")
	for i := 1; i <= 21; i++ {
		userSays(t, repo, fmt.Sprintf("reply number %d to the plan", i))
	}
	src := filepath.Join(repo, "a.go")
	writeGateDoc(t, repo, doc, withLog("stacked", approval(2, "reply number 1 to the plan")))
	if got := editRefusal(t, repo, "Edit", src); got == "" {
		t.Error("the oldest of 21 prompts was still quotable")
	}
	writeGateDoc(t, repo, doc, withLog("stacked", approval(2, "reply number 1 to the plan"), approval(3, "reply number 2 to the plan")))
	if got := editRefusal(t, repo, "Edit", src); got != "" {
		t.Errorf("the second of 21 prompts: %q", got)
	}
}

func TestALongPromptIsQuotableByItsStart(t *testing.T) {
	repo, doc := gateRepo(t, "")
	long := "si, stacked, " + strings.Repeat("y una explicacion larga ", 150)
	userSays(t, repo, long)
	src := filepath.Join(repo, "a.go")
	writeGateDoc(t, repo, doc, withLog("stacked", approval(2, strings.TrimSpace(long))))
	if got := editRefusal(t, repo, "Edit", src); got == "" {
		t.Error("a quote past the stored 2,000 characters approved the plan")
	}
	writeGateDoc(t, repo, doc, withLog("stacked", approval(2, strings.TrimSpace(long)), approval(3, "si, stacked, y una explicacion larga")))
	if got := editRefusal(t, repo, "Edit", src); got != "" {
		t.Errorf("a quote of the start: %q", got)
	}
}

func TestDeletingTheGateStateDoesNotApproveAStartedPlan(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", "si, stacked")
	commitFile(t, repo, "a.go", "package x\n", "feat: a")
	file, _ := planGateFile(repo)
	if err := os.Remove(file); err != nil {
		t.Fatal(err)
	}
	userSays(t, repo, "si, stacked")
	writeGateDoc(t, repo, doc, withLog("stacked", approval(2, "si, stacked")))
	if got := editRefusal(t, repo, "Edit", filepath.Join(repo, "b.go")); !strings.Contains(got, "waits for the user's approval") {
		t.Errorf("after deleting the state: %q", got)
	}
}

func TestACorruptGateStateIsLoggedAndSetAside(t *testing.T) {
	repo, doc := gateRepo(t, "stacked")
	file, _ := planGateFile(repo)
	if err := os.WriteFile(file, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := editRefusal(t, repo, "Edit", filepath.Join(repo, "a.go")); got != "" {
		t.Errorf("an edit under a corrupt state: %q", got)
	}
	writeGateDoc(t, repo, doc, strings.Replace(gateDoc, "DELIVERY", "stacked", 1))
	if got := editRefusal(t, repo, "Edit", filepath.Join(repo, "a.go")); !strings.Contains(got, "waits for the user's approval") {
		t.Errorf("after the next document write: %q", got)
	}
	if _, err := os.Stat(file + ".corrupt"); err != nil {
		t.Errorf("the corrupt state was not set aside: %v", err)
	}
	dir, _ := configDir()
	if log, _ := os.ReadFile(filepath.Join(dir, "bushi", "hook.log")); !strings.Contains(string(log), "plan gate") {
		t.Errorf("hook.log = %q", log)
	}
}

func TestANewFileInAMissingDirectoryUnderASymlinkedRepositoryIsGated(t *testing.T) {
	repo, _ := gateRepo(t, "")
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(repo, link); err != nil {
		t.Skip(err)
	}
	if got := editRefusal(t, repo, "Write", filepath.Join(link, "newpkg", "deeper", "x.go")); !strings.Contains(got, "waits for the user's approval") {
		t.Errorf("a new file through the symlink: %q", got)
	}
}

func TestADotDotPathThroughBushiIsGated(t *testing.T) {
	repo, _ := gateRepo(t, "")
	if got := editRefusal(t, repo, "Edit", filepath.Join(repo, ".bushi", "..", "a.go")); !strings.Contains(got, "waits for the user's approval") {
		t.Errorf("a path leaving .bushi/: %q", got)
	}
}

func TestAPromptOnACorruptStateSetsItAside(t *testing.T) {
	repo, doc := gateRepo(t, "stacked")
	file, _ := planGateFile(repo)
	if err := os.WriteFile(file, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	userSays(t, repo, "si, stacked")
	if _, err := os.Stat(file + ".corrupt"); err != nil {
		t.Errorf("the corrupt state was not set aside on a prompt: %v", err)
	}
	writeGateDoc(t, repo, doc, strings.Replace(gateDoc, "DELIVERY", "stacked", 1))
	if got := editRefusal(t, repo, "Edit", filepath.Join(repo, "a.go")); !strings.Contains(got, "waits for the user's approval") {
		t.Errorf("after the next document write: %q", got)
	}
}

// Probes from the independent check of the approval-by-quote gate.

func addTask3(src string) string {
	return strings.Replace(src, "- [ ] T2 S1 two: b. Route: inline.\n", "- [ ] T2 S1 two: b. Route: inline.\n- [ ] T3 S1 three: c. Route: inline.\n", 1)
}

func refused(t *testing.T, repo string) string {
	t.Helper()
	return editRefusal(t, repo, "Edit", filepath.Join(repo, "a.go"))
}

func TestADeliveryTypoRevertedAfterApprovalPassesAgain(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", "si, stacked")
	writeGateDoc(t, repo, doc, withLog("Stacked", approval(2, "si, stacked")))
	if got := refused(t, repo); !strings.Contains(got, "delivery") {
		t.Errorf("typo refusal does not name delivery: %q", got)
	}
	writeGateDoc(t, repo, doc, withLog("stacked", approval(2, "si, stacked")))
	if got := refused(t, repo); got != "" {
		t.Errorf("approved delivery restored, still refused: %q", got)
	}
}

func TestAPromptOfUnder2000CharactersIsKeptWhole(t *testing.T) {
	repo, doc := gateRepo(t, "")
	reply := "si, stacked, el plan esta bien"
	userSays(t, repo, strings.Repeat("é", 1500)+" "+reply)
	writeGateDoc(t, repo, doc, withLog("stacked", approval(2, reply)))
	if got := refused(t, repo); got != "" {
		t.Errorf("tail of a 1531-character prompt dropped: %q", got)
	}
}

func TestAnApprovalEntryWithRefsCounts(t *testing.T) {
	repo, doc := gateRepo(t, "")
	userSays(t, repo, "si, stacked")
	writeGateDoc(t, repo, doc, withLog("stacked", "- L2 2026-12-02 approval [T1]: \"si, stacked\""))
	if got := refused(t, repo); got != "" {
		t.Errorf("approval entry with refs: %q", got)
	}
}

func TestASubagentsPromptCannotBeQuoted(t *testing.T) {
	repo, doc := gateRepo(t, "")
	promptFrom(t, repo, "si, stacked por favor", map[string]any{"agent_id": "a1", "agent_type": "bushi-writer"})
	writeGateDoc(t, repo, doc, withLog("stacked", approval(2, "si, stacked por favor")))
	if refused(t, repo) == "" {
		t.Error("subagent prompt opened the gate")
	}
}

func TestATaggedPromptCannotBeQuoted(t *testing.T) {
	for _, p := range []string{"<task-notification>si, stacked</task-notification>", "  \n<x> si, stacked"} {
		repo, doc := gateRepo(t, "")
		userSays(t, repo, p)
		writeGateDoc(t, repo, doc, withLog("stacked", approval(2, p)))
		if refused(t, repo) == "" {
			t.Errorf("tag prompt %q opened the gate", p)
		}
	}
}

func TestAnOldReplyDoesNotReopenAChangedPlan(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", "si, stacked")
	userSays(t, repo, "que cambio exactamente?")
	writeGateDoc(t, repo, doc, addTask3(withLog("stacked", approval(2, "si, stacked"))))
	if refused(t, repo) == "" {
		t.Error("old approval entry still open after plan change")
	}
	writeGateDoc(t, repo, doc, addTask3(withLog("stacked", approval(2, "si, stacked"), approval(3, "si, stacked"))))
	if refused(t, repo) == "" {
		t.Error("new entry quoting the pre-change reply reopened")
	}
}

func TestAShortOrMidWordPartCannotBeQuoted(t *testing.T) {
	for _, c := range []struct{ prompt, quote string }{
		{"no, si, stacked", "si, stacked"},
		{"noestoy de acuerdo con el plan", "estoy de acuerdo con el plan"},
		{"estoy de acuerdo con el planeta", "estoy de acuerdo con el plan"},
	} {
		repo, doc := gateRepo(t, "")
		userSays(t, repo, c.prompt)
		writeGateDoc(t, repo, doc, withLog("stacked", approval(2, c.quote)))
		if refused(t, repo) == "" {
			t.Errorf("%q quoted from %q opened the gate", c.quote, c.prompt)
		}
	}
}

func TestTextPast2000CharactersCannotBeQuoted(t *testing.T) {
	repo, doc := gateRepo(t, "")
	userSays(t, repo, strings.Repeat("a ", 1000)+"si, stacked, el plan esta bien")
	writeGateDoc(t, repo, doc, withLog("stacked", approval(2, "si, stacked, el plan esta bien")))
	if refused(t, repo) == "" {
		t.Error("text past 2000 characters quotable")
	}
}

func TestAPlanChangedByBashWithAnEntryQuotingAnEarlierPromptWaits(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", "si, stacked")
	userSays(t, repo, "sigue con la siguiente slice por favor")
	b := addTask3(withLog("stacked", approval(2, "si, stacked"), approval(3, "sigue con la siguiente slice por favor")))
	if err := os.WriteFile(doc, []byte(strings.Replace(b, "BASE", shortRef(t, repo, "main"), 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if refused(t, repo) == "" {
		t.Error("a Bash plan change with an earlier prompt's quote opened the gate")
	}
}

func TestAWaitingPlanStaysRefusedWhenItsStateCannotBeSaved(t *testing.T) {
	repo, doc := gateRepo(t, "")
	b, _ := os.ReadFile(doc)
	if err := os.WriteFile(doc, append(b, []byte("- L2 2026-12-02 note: via bash\n")...), 0o644); err != nil {
		t.Fatal(err)
	}
	file, _ := planGateFile(repo)
	dir := filepath.Dir(file)
	if err := os.Chmod(dir, 0o555); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0o755)
	if refused(t, repo) == "" {
		t.Error("a waiting plan passed when its state could not be saved")
	}
}

func TestADeliveryOtherThanTheApprovedOneIsNamedAndARevertPasses(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", "si, stacked")
	src := filepath.Join(repo, "a.go")
	for _, typo := range []string{"Stacked", "stackd", "", "chain"} {
		writeGateDoc(t, repo, doc, withLog(typo, approval(2, "si, stacked")))
		got := editRefusal(t, repo, "Edit", src)
		if !strings.Contains(got, "delivery") || typo == "" && !strings.Contains(got, "has no delivery line") {
			t.Errorf("typo %q: refusal does not name delivery: %q", typo, got)
		}
		writeGateDoc(t, repo, doc, withLog("stacked", approval(2, "si, stacked")))
		if got := editRefusal(t, repo, "Edit", src); got != "" {
			t.Errorf("after reverting %q: %q", typo, got)
		}
	}
}

// A document written by Bash (no PostToolUse): the edit gate settles it.
func TestADeliveryRevertWrittenByBashPasses(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", "si, stacked")
	src := filepath.Join(repo, "a.go")
	bash := func(s string) {
		if err := os.WriteFile(doc, []byte(strings.Replace(s, "BASE", shortRef(t, repo, "main"), 1)), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	bash(withLog("chain", approval(2, "si, stacked")))
	if got := editRefusal(t, repo, "Edit", src); !strings.Contains(got, "delivery") {
		t.Errorf("bash chain: %q", got)
	}
	bash(withLog("stacked", approval(2, "si, stacked")))
	if got := editRefusal(t, repo, "Edit", src); got != "" {
		t.Errorf("bash revert: %q", got)
	}
}

func TestANewDeliveryNeedsANewerEntryQuotingALaterPrompt(t *testing.T) {
	repo, doc := gateRepo(t, "")
	userSays(t, repo, "pensandolo bien, cambia a chain")
	approve(t, repo, doc, "stacked", "si, stacked")
	src := filepath.Join(repo, "a.go")
	// entry quoting a prompt sent before the approval
	writeGateDoc(t, repo, doc, withLog("chain", approval(2, "si, stacked"), approval(3, "pensandolo bien, cambia a chain")))
	if got := editRefusal(t, repo, "Edit", src); got == "" {
		t.Error("pre-approval prompt approved chain")
	}
	// re-quoting the approval reply itself
	writeGateDoc(t, repo, doc, withLog("chain", approval(2, "si, stacked"), approval(3, "si, stacked")))
	if got := editRefusal(t, repo, "Edit", src); got == "" {
		t.Error("re-quoting the approval reply approved chain")
	}
	// a later prompt, but the entry is not newer than the approval (L2 rewritten)
	userSays(t, repo, "ahora si, pasa a chain")
	writeGateDoc(t, repo, doc, withLog("chain", approval(2, "ahora si, pasa a chain")))
	if got := editRefusal(t, repo, "Edit", src); got == "" {
		t.Error("an entry not newer than the approval approved chain")
	}
	// a later prompt and a newer entry
	writeGateDoc(t, repo, doc, withLog("chain", approval(2, "si, stacked"), approval(3, "ahora si, pasa a chain")))
	if got := editRefusal(t, repo, "Edit", src); got != "" {
		t.Errorf("newer entry quoting a later prompt: %q", got)
	}
	// stacked is no longer the approved value
	writeGateDoc(t, repo, doc, withLog("stacked", approval(2, "si, stacked"), approval(3, "ahora si, pasa a chain")))
	if got := editRefusal(t, repo, "Edit", src); !strings.Contains(got, "delivery: chain") {
		t.Errorf("back to stacked after chain was approved: %q", got)
	}
}

func TestAPlanWithoutAThreadKeyGatesFromApprovalToAChangedPlan(t *testing.T) {
	repo, doc := gateRepo(t, "")
	src := filepath.Join(repo, "a.go")
	if got := editRefusal(t, repo, "Edit", src); !strings.Contains(got, "waits for the user's approval") {
		t.Fatalf("before the approval: %q", got)
	}
	approve(t, repo, doc, "chain", "si, apruebo con chain")
	if got := editRefusal(t, repo, "Edit", src); got != "" {
		t.Fatalf("after the approval: %q", got)
	}
	changed := strings.Replace(withLog("chain", approval(2, "si, apruebo con chain")), "  - 2 two T2\n", "  - 2 two T1,T2\n", 1)
	writeGateDoc(t, repo, doc, changed)
	if got := editRefusal(t, repo, "Edit", src); !strings.Contains(got, "changed since the user approved it") {
		t.Errorf("after slice 2 changed its tasks: %q", got)
	}
}

func TestAPlanBackToTheApprovedOneAfterATransientChangeIsApprovedAgain(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", "si, stacked")
	approved := withLog("stacked", approval(2, "si, stacked"))
	writeGateDoc(t, repo, doc, strings.Replace(approved, "- [ ] T1 S1 one: a.", "- [x] T1 S1 one (abc1234): a.", 1))
	if got := refused(t, repo); !strings.Contains(got, "has a task line bushi cannot read") || !strings.Contains(got, "(abc1234)") {
		t.Errorf("while T1 does not parse: %q", got)
	}
	writeGateDoc(t, repo, doc, strings.Replace(approved, "- [ ] T1 S1 one: a. Route: inline.", "- [x] T1 S1 one: a. Route: inline. Commit abc1234.", 1))
	if got := refused(t, repo); got != "" {
		t.Errorf("back to the approved plan, still refused: %q", got)
	}
	file, _ := planGateFile(repo)
	journal, err := os.ReadFile(filepath.Join(filepath.Dir(file), "plan-gate.log"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(journal), "approved false -> true, restored: back to the plan the user approved last") {
		t.Errorf("journal does not mark the restore:\n%s", journal)
	}
}

func TestAValidPlanThatDiffersFromTheApprovedOneStillAsksTheUser(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", "si, stacked")
	writeGateDoc(t, repo, doc, addTask3(withLog("stacked", approval(2, "si, stacked"))))
	if got := refused(t, repo); !strings.Contains(got, "changed since the user approved it") || strings.Contains(got, "cannot read") {
		t.Errorf("a valid changed plan: %q", got)
	}
}

func TestAPlanRevertedByBashIsApprovedAgain(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", "si, stacked")
	approved := withLog("stacked", approval(2, "si, stacked"))
	bashWrite(t, repo, doc, strings.Replace(approved, "- [ ] T1 S1 one: a.", "- [x] T1 S1 one (abc1234): a.", 1), "sed -i '' s/x/y/ .bushi/tasks/x.md")
	if a := docState(t, repo, doc); a.Approved {
		t.Fatalf("still approved while T1 does not parse: %+v", a)
	}
	bashWrite(t, repo, doc, approved, "sed -i '' s/y/x/ .bushi/tasks/x.md")
	if got := refused(t, repo); got != "" {
		t.Errorf("back to the approved plan by Bash, still refused: %q", got)
	}
}

func TestAnApprovalSavedWithoutAcceptedIsRestoredAfterARevert(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", "si, stacked")
	file, _ := planGateFile(repo)
	st := gateState(t, repo)
	a := st[realPath(doc)]
	a.Accepted = ""
	st[realPath(doc)] = a
	if err := savePlanGate(file, "test", st); err != nil {
		t.Fatal(err)
	}
	approved := withLog("stacked", approval(2, "si, stacked"))
	writeGateDoc(t, repo, doc, addTask3(approved))
	writeGateDoc(t, repo, doc, approved)
	if got := refused(t, repo); got != "" {
		t.Errorf("an approval saved before accepted existed was not restored: %q", got)
	}
}

func TestADoneTaskLineWithTheCommitAfterItsNameNamesTheCommitForm(t *testing.T) {
	src := strings.Replace(withLog("stacked"), "- [ ] T1 S1 one: a.", "- [x] T1 S1 one (abc1234): a.", 1)
	var found bool
	for _, e := range taskdoc.Check("x.md", []byte(src)).Errors {
		found = found || strings.Contains(e.Text, "is not a task line") && strings.Contains(e.Text, "ends with \"Commit <sha>.\"")
	}
	if !found {
		t.Errorf("no commit-form hint in %+v", taskdoc.Check("x.md", []byte(src)).Errors)
	}
}

func TestAPlanBackToAnEarlierPlanThanTheLastApprovedOneWaits(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", "si, stacked")
	first := withLog("stacked", approval(2, "si, stacked"))
	grown := strings.Replace(addTask3(first), "  - 2 two T2\n", "  - 2 two T2,T3\n", 1)
	writeGateDoc(t, repo, doc, grown)
	userSays(t, repo, "va, con T3")
	writeGateDoc(t, repo, doc, grown+approval(3, "va, con T3")+"\n")
	if got := refused(t, repo); got != "" {
		t.Fatalf("after approving the grown plan: %q", got)
	}
	writeGateDoc(t, repo, doc, first+approval(3, "va, con T3")+"\n")
	if got := refused(t, repo); !strings.Contains(got, "changed since the user approved it") {
		t.Errorf("back to a plan approved before the last approval: %q", got)
	}
	writeGateDoc(t, repo, doc, grown+approval(3, "va, con T3")+"\n")
	if got := refused(t, repo); got != "" {
		t.Errorf("back to the plan approved last: %q", got)
	}
}

func TestAPublishOnlyChangeRevertedIsApprovedAgain(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", "si, stacked")
	approved := withLog("stacked", approval(2, "si, stacked"))
	writeGateDoc(t, repo, doc, withPublish(approved, "slice"))
	if got := refused(t, repo); !strings.Contains(got, "changed since the user approved it") {
		t.Fatalf("publish: slice: %q", got)
	}
	writeGateDoc(t, repo, doc, approved)
	if got := refused(t, repo); got != "" {
		t.Errorf("publish reverted, still refused: %q", got)
	}
}

func TestADocumentRevertedWithoutAWriteEventIsApprovedAgainAtTheGate(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", "si, stacked")
	approved := strings.Replace(withLog("stacked", approval(2, "si, stacked")), "BASE", shortRef(t, repo, "main"), 1)
	if err := os.WriteFile(doc, []byte(strings.Replace(approved, "- [ ] T1 S1 one: a.", "- [x] T1 S1 one (abc1234): a.", 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := refused(t, repo); got == "" {
		t.Fatal("an unreadable task line passed")
	}
	if err := os.WriteFile(doc, []byte(approved), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := refused(t, repo); got != "" {
		t.Errorf("back to the approved plan, still refused: %q", got)
	}
}

func TestASkippedPlanChangedAndRevertedIsNotApproved(t *testing.T) {
	repo, doc := gateRepo(t, "stacked")
	userSays(t, repo, skipWords)
	src := withLog("stacked")
	writeGateDoc(t, repo, doc, addTask3(src))
	writeGateDoc(t, repo, doc, src)
	if a := docState(t, repo, doc); a.Approved || a.Accepted != "" {
		t.Errorf("skip turned into an approval: %+v", a)
	}
}

func TestARevertedPlanWithAnotherDeliveryIsStillRefused(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", "si, stacked")
	writeGateDoc(t, repo, doc, addTask3(withLog("stacked", approval(2, "si, stacked"))))
	writeGateDoc(t, repo, doc, withLog("chain", approval(2, "si, stacked")))
	if got := refused(t, repo); !strings.Contains(got, "says delivery: chain") {
		t.Errorf("reverted with delivery chain: %q", got)
	}
	writeGateDoc(t, repo, doc, withLog("", approval(2, "si, stacked")))
	if got := refused(t, repo); !strings.Contains(got, "has no delivery line") {
		t.Errorf("reverted without delivery: %q", got)
	}
}

func TestAWaitingStateWithoutAcceptedStaysRefusedAfterARevert(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", "si, stacked")
	approved := withLog("stacked", approval(2, "si, stacked"))
	writeGateDoc(t, repo, doc, addTask3(approved))
	file, _ := planGateFile(repo)
	st := gateState(t, repo)
	a := st[realPath(doc)]
	a.Accepted = ""
	st[realPath(doc)] = a
	if err := savePlanGate(file, "test", st); err != nil {
		t.Fatal(err)
	}
	writeGateDoc(t, repo, doc, approved)
	if got := refused(t, repo); !strings.Contains(got, "changed since the user approved it") {
		t.Errorf("a waiting state without accepted was restored: %q", got)
	}
}

func TestAOneSlicePlanDoesNotWaitAndGrowingToTwoSlicesDoes(t *testing.T) {
	repo, doc := gateRepo(t, "")
	one := strings.Replace(strings.Replace(gateDoc, "DELIVERY", "", 1), "  - 1 one T1\n  - 2 two T2\n", "  - 1 one T1,T2\n", 1)
	writeGateDoc(t, repo, doc, one)
	src := filepath.Join(repo, "a.go")
	if got := editRefusal(t, repo, "Edit", src); got != "" {
		t.Errorf("one slice row: %q", got)
	}
	writeGateDoc(t, repo, doc, strings.Replace(gateDoc, "DELIVERY", "", 1))
	if got := editRefusal(t, repo, "Edit", src); !strings.Contains(got, "waits for the user's approval") {
		t.Errorf("after growing to two slices: %q", got)
	}
}

func TestAnApprovedPlanTrimmedToOneSliceStillWaits(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", "si, stacked")
	src := filepath.Join(repo, "a.go")
	if got := editRefusal(t, repo, "Edit", src); got != "" {
		t.Fatalf("approved: %q", got)
	}
	trimmed := strings.Replace(withLog("stacked", approval(2, "si, stacked")), "  - 1 one T1\n  - 2 two T2\n", "  - 1 one T1,T2\n", 1)
	writeGateDoc(t, repo, doc, trimmed)
	if got := editRefusal(t, repo, "Edit", src); !strings.Contains(got, "changed since the user approved it") {
		t.Errorf("after trimming to one slice: %q", got)
	}
}

func TestTheWaitingPlanAsksForATypedReply(t *testing.T) {
	repo, _ := gateRepo(t, "")
	got := editRefusal(t, repo, "Edit", filepath.Join(repo, "a.go"))
	if !strings.Contains(got, "ask them in plain text, not the question tool,") || !strings.Contains(got, "only a reply the user types counts") {
		t.Errorf("refusal: %q", got)
	}
}
