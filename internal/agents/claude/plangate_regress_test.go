package claude

import (
	"path/filepath"
	"strings"
	"testing"
)

func bvGrow(src string) string {
	src = strings.Replace(src, "- [ ] T2 S1 two: b. Route: inline.\n", "- [ ] T2 S1 two: b. Route: inline.\n- [ ] T3 S1 three: c. Route: inline.\n", 1)
	return strings.Replace(src, "  - 2 two T2\n", "  - 2 two T2,T3\n", 1)
}

func TestGatePlanPromptsClearOnChangeAndApproval(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", "si, stacked")
	if a := gateState(t, repo)[realPath(doc)]; !a.Approved || a.Prompts != nil {
		t.Fatalf("approval: %+v", a)
	}
	userSays(t, repo, "apruebo el plan con la tarea nueva")
	grown := bvGrow(withLog("stacked", approval(2, "si, stacked")))
	writeGateDoc(t, repo, doc, grown)
	if a := gateState(t, repo)[realPath(doc)]; a.Prompts != nil {
		t.Errorf("prompts after change: %q", a.Prompts)
	}
	writeGateDoc(t, repo, doc, grown+approval(3, "apruebo el plan con la tarea nueva")+"\n")
	if got := editRefusal(t, repo, "Edit", filepath.Join(repo, "a.go")); !strings.Contains(got, "changed since the user approved it") {
		t.Errorf("refusal %q", got)
	}
	// a substack-style entry never approves the waiting plan, even quoting a prompt sent after the change
	userSays(t, repo, "si, entregalo y aprueba")
	writeGateDoc(t, repo, doc, grown+"- L3 2026-12-02 approval: substack 1-2: \"si, entregalo y aprueba\"\n")
	if got := editRefusal(t, repo, "Edit", filepath.Join(repo, "a.go")); !strings.Contains(got, "changed since the user approved it") {
		t.Errorf("substack entry approved changed plan: refusal %q", got)
	}
}
