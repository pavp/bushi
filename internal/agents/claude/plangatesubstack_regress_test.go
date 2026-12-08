package claude

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/taskdoc"
)

// bvReadyAfterApproval approves the plan at L2 and returns the lines; substack not yet ready.
func bvApproved(t *testing.T, repo, doc string) []string {
	t.Helper()
	userSays(t, repo, "si, stacked")
	lines := []string{approval(2, "si, stacked")}
	writeGateDoc(t, repo, doc, substackGateDoc(false, lines...))
	if a := docState(t, repo, doc); !a.Approved {
		t.Fatalf("plan not approved: %+v", a)
	}
	return lines
}

func TestGateSameWriteReadyAndAnswerQuotingEarlierPrompt(t *testing.T) {
	repo, doc := gateRepo(t, "")
	lines := bvApproved(t, repo, doc)
	userSays(t, repo, "entregalo ya")
	writeGateDoc(t, repo, doc, substackGateDoc(true, append(lines, substackAnswer(3, "1-1", "entregalo ya"))...))
	if _, waits := substackWaits(docState(t, repo, doc)); !waits {
		t.Error("answer quoting a prompt sent before the substack waited answered it")
	}
	// later write keeps waiting too
	writeGateDoc(t, repo, doc, substackGateDoc(true, append(lines, substackAnswer(3, "1-1", "entregalo ya"), "- L4 2026-12-02 note: x")...))
	if _, waits := substackWaits(docState(t, repo, doc)); !waits {
		t.Error("answered on a later write")
	}
}

func TestGatePlanStyleApprovalDoesNotAnswerSubstack(t *testing.T) {
	repo, doc := gateRepo(t, "")
	lines := finishSubstack(t, repo, doc)
	userSays(t, repo, "entregalo ahora")
	writeGateDoc(t, repo, doc, substackGateDoc(true, append(lines, approval(4, "entregalo ahora"))...))
	if _, waits := substackWaits(docState(t, repo, doc)); !waits {
		t.Error("a plan approval entry answered the substack")
	}
}

func TestGateEntryNotNewerThanMarkIgnored(t *testing.T) {
	repo, doc := gateRepo(t, "")
	lines := finishSubstack(t, repo, doc)
	a := docState(t, repo, doc)
	userSays(t, repo, "entregalo ahora")
	ln := strings.Replace(substackAnswer(4, "1-1", "entregalo ahora"), "- L4 ", "- L2 ", 1)
	writeGateDoc(t, repo, doc, substackGateDoc(true, append(lines, ln)...))
	if _, waits := substackWaits(docState(t, repo, doc)); !waits {
		t.Errorf("entry L2 (mark %d) answered the substack", a.SubstackMark)
	}
}

func TestGateSubstackAnswerAfterChangeDoesNotApproveChangedPlan(t *testing.T) {
	repo, doc := gateRepo(t, "")
	lines := finishSubstack(t, repo, doc)
	grown := growPlan(substackGateDoc(true, lines...))
	writeGateDoc(t, repo, doc, grown)
	userSays(t, repo, "si va, ahora")
	for _, e := range []string{substackAnswer(4, "1-1", "si va, ahora"), "- L4 2026-12-02 approval [T5]: substack 1-1: \"si va, ahora\""} {
		writeGateDoc(t, repo, doc, grown+e+"\n")
		if a := docState(t, repo, doc); a.Approved {
			t.Errorf("%s approved the changed plan", e)
		}
		if got := editRefusal(t, repo, "Edit", filepath.Join(repo, "a.go")); !strings.Contains(got, "changed since the user approved it") {
			t.Errorf("%s: refusal %q", e, got)
		}
	}
}

func TestGateChangedPlanRefsEntryQuotingPreChangePromptRefused(t *testing.T) {
	repo, doc := gateRepo(t, "")
	lines := finishSubstack(t, repo, doc)
	userSays(t, repo, "apruebo el plan con la tarea nueva")
	grown := growPlan(substackGateDoc(true, lines...))
	writeGateDoc(t, repo, doc, grown)
	writeGateDoc(t, repo, doc, grown+"- L4 2026-12-02 approval [T3]: \"apruebo el plan con la tarea nueva\"\n")
	if a := docState(t, repo, doc); a.Approved {
		t.Error("changed plan approved by a prompt sent before the change")
	}
	// a prompt after the change approves it, and clears plan prompts
	userSays(t, repo, "ok aprobado de nuevo")
	writeGateDoc(t, repo, doc, grown+"- L4 2026-12-02 approval [T3]: \"apruebo el plan con la tarea nueva\"\n"+approval(5, "ok aprobado de nuevo")+"\n")
	a := docState(t, repo, doc)
	if !a.Approved || a.Prompts != nil {
		t.Errorf("after post-change approval: approved %v prompts %q", a.Approved, a.Prompts)
	}
}

func TestGateNextSubstackWaitsFresh(t *testing.T) {
	repo, doc := gateRepo(t, "")
	lines := finishSubstack(t, repo, doc)
	userSays(t, repo, "entregalo despues")
	lines = append(lines, substackAnswer(4, "1-1", "entregalo despues"))
	writeGateDoc(t, repo, doc, substackGateDoc(true, lines...))
	if _, waits := substackWaits(docState(t, repo, doc)); waits {
		t.Fatal("1-1 not answered")
	}
	userSays(t, repo, "termina la dos y entregala")
	done2 := strings.Replace(substackGateDoc(true, lines...), "- [ ] T2 ", "- [x] T2 ", 1)
	writeGateDoc(t, repo, doc, done2)
	a := docState(t, repo, doc)
	sub, waits := substackWaits(a)
	if !waits || sub != (taskdoc.Substack{First: 2, Last: 2}) || a.SubstackPrompts != nil || a.SubstackMark != 4 {
		t.Fatalf("2-2: %v %v prompts %q mark %d", sub, waits, a.SubstackPrompts, a.SubstackMark)
	}
	writeGateDoc(t, repo, doc, done2+substackAnswer(5, "2-2", "termina la dos y entregala")+"\n")
	if _, waits := substackWaits(docState(t, repo, doc)); !waits {
		t.Error("2-2 answered by a prompt sent before it waited")
	}
	writeGateDoc(t, repo, doc, done2+substackAnswer(5, "1-1", "entregalo despues")+"\n")
	if _, waits := substackWaits(docState(t, repo, doc)); !waits {
		t.Error("2-2 answered by a 1-1 entry")
	}
	userSays(t, repo, "ahora")
	writeGateDoc(t, repo, doc, done2+substackAnswer(5, "2-2", "ahora")+"\n")
	if _, waits := substackWaits(docState(t, repo, doc)); waits {
		t.Error("2-2 not answered by a kept prompt")
	}
}

func TestGateShortPartialQuoteRejected(t *testing.T) {
	repo, doc := gateRepo(t, "")
	lines := finishSubstack(t, repo, doc)
	userSays(t, repo, "no, ahora no, espera a mañana")
	writeGateDoc(t, repo, doc, substackGateDoc(true, append(lines, substackAnswer(4, "1-1", "ahora"))...))
	if _, waits := substackWaits(docState(t, repo, doc)); !waits {
		t.Error("a short partial quote answered the substack")
	}
}

func TestGatePublishEndNoWait(t *testing.T) {
	repo, doc := gateRepo(t, "")
	userSays(t, repo, "si, stacked")
	src := strings.Replace(substackGateDoc(true, approval(2, "si, stacked")), "slices:\n", "publish: end\nslices:\n", 1)
	writeGateDoc(t, repo, doc, src)
	if sub, waits := substackWaits(docState(t, repo, doc)); waits {
		t.Errorf("publish: end waits on %v", sub)
	}
}

func TestGateJSONKeys(t *testing.T) {
	repo, doc := gateRepo(t, "")
	finishSubstack(t, repo, doc)
	file, _ := planGateFile(repo)
	data, _ := os.ReadFile(file)
	t.Logf("plan-gate.json: %s", data)
	st, err := loadPlanGate(file)
	if err != nil {
		t.Fatal(err)
	}
	if err := savePlanGate(file, "test", st); err != nil {
		t.Fatal(err)
	}
	data2, _ := os.ReadFile(file)
	if string(data) != string(data2) {
		t.Errorf("not byte-identical after load/save:\n%s\n%s", data, data2)
	}
	if !strings.Contains(string(data), `"substack":{"first":1,"last":1}`) {
		t.Errorf("plan-gate.json keys are not lowercase: %s", data)
	}
}
