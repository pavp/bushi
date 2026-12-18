package claude

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// bashWrite writes doc as a shell command would and runs PostToolUse for that Bash call.
func bashWrite(t *testing.T, repo, doc, src, command string) hookOutput {
	t.Helper()
	if err := os.WriteFile(doc, []byte(strings.Replace(src, "BASE", shortRef(t, repo, "main"), 1)), 0o644); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(map[string]any{"cwd": repo, "session_id": "s1", "tool_name": "Bash", "tool_input": map[string]any{"command": command}})
	var out bytes.Buffer
	if err := PostToolUseBash(bytes.NewReader(raw), &out); err != nil {
		t.Fatal(err)
	}
	var o hookOutput
	if out.Len() > 0 {
		if err := json.Unmarshal(out.Bytes(), &o); err != nil {
			t.Fatal(err)
		}
	}
	return o
}

func TestABashWriteOfTheTaskDocumentIsSettledRightAway(t *testing.T) {
	repo, doc := gateRepo(t, "")
	userSays(t, repo, "si, stacked")
	bashWrite(t, repo, doc, withLog("stacked", approval(2, "si, stacked")), "cat >> .bushi/tasks/x.md <<'EOF'")
	if a := docState(t, repo, doc); !a.Approved || a.Seen != 2 {
		t.Errorf("approval written by a shell command not settled: %+v", a)
	}
	bashWrite(t, repo, doc, growPlan(withLog("stacked", approval(2, "si, stacked"))), "python3 edit.py")
	if a := docState(t, repo, doc); a.Approved {
		t.Errorf("a plan grown by a shell command kept its approval: %+v", a)
	}
}

func TestABashCallLeavesOtherBranchesDocumentsAlone(t *testing.T) {
	repo, _ := gateRepo(t, "")
	other := filepath.Join(repo, ".bushi", "tasks", "other.md")
	src := strings.Replace(strings.Replace(gateDoc, "task: x", "task: other", 1), "branch: feat/x", "branch: feat/other", 1)
	bashWrite(t, repo, other, strings.Replace(src, "DELIVERY", "", 1), "ls")
	if _, ok := gateState(t, repo)[realPath(other)]; ok {
		t.Error("a document for another branch was recorded by a shell command")
	}
}

func stopNotice(t *testing.T, repo, session string) hookOutput {
	t.Helper()
	return runStop(t, map[string]any{"session_id": session, "cwd": repo, "last_assistant_message": "Done."})
}

const wantPlanNotice = "the plan in .bushi/tasks/x.md waits for your approval"

func TestStopTellsTheUserOnceWhenThePlanWaits(t *testing.T) {
	repo, doc := gateRepo(t, "")
	if got := stopNotice(t, repo, "s1"); got.Decision != "" || !strings.Contains(got.SystemMessage, wantPlanNotice) {
		t.Errorf("first stop while the plan waits: %+v", got)
	}
	if got := stopNotice(t, repo, "s1"); strings.Contains(got.SystemMessage, wantPlanNotice) {
		t.Errorf("second stop in the same session: %+v", got)
	}
	writeGateDoc(t, repo, doc, growPlan(withLog("")))
	if got := stopNotice(t, repo, "s1"); !strings.Contains(got.SystemMessage, wantPlanNotice) {
		t.Errorf("stop after the plan changed: %+v", got)
	}
	userSays(t, repo, "si, stacked")
	writeGateDoc(t, repo, doc, growPlan(withLog("stacked", approval(2, "si, stacked"))))
	if got := stopNotice(t, repo, "s2"); strings.Contains(got.SystemMessage, "waits for your approval") {
		t.Errorf("stop after approval: %+v", got)
	}
}

func TestStopNeverTellsAboutAWaitingPlanInSubagentsOrWithTheGateOff(t *testing.T) {
	repo, _ := gateRepo(t, "")
	if got := runStop(t, map[string]any{"session_id": "s1", "cwd": repo, "agent_type": "bushi-writer", "last_assistant_message": "Done."}); got.SystemMessage != "" {
		t.Errorf("subagent stop: %+v", got)
	}
	optOutOfThePlanGate(t)
	if got := stopNotice(t, repo, "s3"); strings.Contains(got.SystemMessage, "waits for your approval") {
		t.Errorf("stop with the plan gate off: %+v", got)
	}
}

func TestStopDoesNotTellAboutAOneSlicePlan(t *testing.T) {
	repo, doc := gateRepo(t, "")
	writeGateDoc(t, repo, doc, strings.Replace(strings.Replace(gateDoc, "DELIVERY", "", 1), "  - 1 one T1\n  - 2 two T2\n", "  - 1 one T1,T2\n", 1))
	if got := stopNotice(t, repo, "s1"); strings.Contains(got.SystemMessage, "waits for your approval") {
		t.Errorf("stop with a one-slice plan: %+v", got)
	}
}
