package claude

import (
	"path/filepath"
	"strings"
	"testing"
)

// changedPlan is a repository with an approved plan, at the shipped levels, and src, that plan with T3 in slice 2.
func changedPlan(t *testing.T) (repo, doc, src string) {
	t.Helper()
	repo, doc = gateRepo(t, "")
	withDefaultLevels(t)
	approve(t, repo, doc, "stacked", "ok stacked")
	src = withLog("stacked", approval(2, "ok stacked"))
	return repo, doc, strings.Replace(src, "  - 2 two T2\n", "  - 2 two T2,T3\n", 1)
}

func planCall(t *testing.T, repo, kind, agent string) string {
	t.Helper()
	in := map[string]any{"cwd": repo, "session_id": "s1", "tool_use_id": "toolu_1", "agent_type": agent}
	switch kind {
	case "edit":
		in["tool_name"], in["tool_input"] = "Edit", map[string]any{"file_path": filepath.Join(repo, "a.go")}
		return hookText(t, PreToolUseEdit, in)
	case "launch":
		in["tool_name"], in["tool_input"] = "Agent", map[string]any{"subagent_type": "bushi-writer", "prompt": "x"}
		return hookText(t, PreToolUseAgent, in)
	}
	in["tool_name"], in["tool_input"] = "Bash", map[string]any{"command": "git commit -m 'feat: a'"}
	return hookText(t, PreToolUseBash, in)
}

const planChangedText = "the plan the user approved in .bushi/tasks/x.md changed"

func TestAChangedPlanIsToldOnceAndNeverStops(t *testing.T) {
	for _, kind := range []string{"edit", "launch", "commit"} {
		t.Run(kind, func(t *testing.T) {
			repo, doc, changed := changedPlan(t)
			stage(t, repo, "b.go", "package b\n")
			if out := planCall(t, repo, kind, ""); strings.Contains(out, planChangedText) {
				t.Fatalf("as approved: %s", out)
			}
			writeGateDoc(t, repo, doc, changed)
			out := planCall(t, repo, kind, "")
			if refusedCall(out) || !strings.Contains(out, planChangedText+": now slice 2 (T2, T3); before slice 2 (T2).") {
				t.Errorf("after the change: %s", out)
			}
			if out := planCall(t, repo, kind, ""); strings.Contains(out, planChangedText) {
				t.Errorf("a second time: %s", out)
			}
		})
	}
}

func TestOnlyANewDeliveryValueCountsAsAChange(t *testing.T) {
	repo, doc := gateRepo(t, "")
	withDefaultLevels(t)
	userSays(t, repo, "ok stacked")
	writeGateDoc(t, repo, doc, withLog("stacked", ""))
	if out := planCall(t, repo, "edit", ""); strings.Contains(out, planChangedText) {
		t.Errorf("the first value: %s", out)
	}
	writeGateDoc(t, repo, doc, withLog("chain", ""))
	if out := planCall(t, repo, "edit", ""); !strings.Contains(out, "now delivery chain; before delivery stacked") {
		t.Errorf("another value: %s", out)
	}
}

func TestAPlanChangeIsKeptUntilTheMainThreadCanTellIt(t *testing.T) {
	repo, doc, changed := changedPlan(t)
	writeGateDoc(t, repo, doc, changed)
	if out := planCall(t, repo, "edit", "bushi-writer"); strings.Contains(out, planChangedText) {
		t.Errorf("in a subagent: %s", out)
	}
	stage(t, repo, "creds.txt", "key = "+secretValue+"\n")
	if out := planCall(t, repo, "commit", ""); !refusedCall(out) {
		t.Fatalf("a commit holding a secret ran: %s", out)
	}
	if out := planCall(t, repo, "edit", ""); !strings.Contains(out, planChangedText) {
		t.Errorf("after a refused call: %s", out)
	}
}

func TestAPlanChangeAtBlockRefusesOnce(t *testing.T) {
	repo, doc, changed := changedPlan(t)
	dir, _ := configDir()
	setLevel(t, dir, "block", rulePlanChanged)
	writeGateDoc(t, repo, doc, changed)
	if out := planCall(t, repo, "edit", ""); !refusedCall(out) || !strings.Contains(out, planChangedText) {
		t.Errorf("first: %s", out)
	}
	if out := planCall(t, repo, "edit", ""); refusedCall(out) {
		t.Errorf("second: %s", out)
	}
}
