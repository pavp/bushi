package claude

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/taskdoc"
)

// substackGateDoc is the gate document cut into substacks 1-1 and 2-2, delivery stacked, with T1 done when
// done is set and the Log lines appended after L1.
func substackGateDoc(done bool, lines ...string) string {
	src := strings.Replace(withLog("stacked", lines...), "slices:\n", "substacks: 1\nslices:\n", 1)
	if done {
		src = strings.Replace(src, "- [ ] T1 ", "- [x] T1 ", 1)
	}
	return src
}

// substackAnswer is the Log line that records the user's reply as the answer for a substack.
func substackAnswer(n int, sub, reply string) string {
	return fmt.Sprintf("- L%d 2026-12-02 approval: substack %s: %q", n, sub, reply)
}

// docState returns the gate state of doc as plan-gate.json holds it.
func docState(t *testing.T, repo, doc string) planApproval {
	t.Helper()
	return gateState(t, repo)[realPath(doc)]
}

// finishSubstack approves the plan as L2 and marks T1 done with a note as L3, so substack 1-1 waits from L2.
func finishSubstack(t *testing.T, repo, doc string) []string {
	t.Helper()
	userSays(t, repo, "si, stacked")
	lines := []string{approval(2, "si, stacked")}
	writeGateDoc(t, repo, doc, substackGateDoc(false, lines...))
	lines = append(lines, "- L3 2026-12-02 note: slice 1 done")
	writeGateDoc(t, repo, doc, substackGateDoc(true, lines...))
	if sub, waits := substackWaits(docState(t, repo, doc)); !waits || sub != (taskdoc.Substack{First: 1, Last: 1}) {
		t.Fatalf("after T1 is done: substackWaits = %v, %v; want 1-1, true", sub, waits)
	}
	return lines
}

func TestASubstackAnswerQuotingAKeptPromptAnswersIt(t *testing.T) {
	repo, doc := gateRepo(t, "")
	lines := finishSubstack(t, repo, doc)
	userSays(t, repo, "entregalo despues, sigue")
	writeGateDoc(t, repo, doc, substackGateDoc(true, append(lines, substackAnswer(4, "1-1", "entregalo despues"))...))
	if sub, waits := substackWaits(docState(t, repo, doc)); waits || sub != (taskdoc.Substack{First: 1, Last: 1}) {
		t.Errorf("after the answer: substackWaits = %v, %v; want 1-1, false", sub, waits)
	}
}

func TestASubstackAnswerWithRefsCounts(t *testing.T) {
	repo, doc := gateRepo(t, "")
	lines := finishSubstack(t, repo, doc)
	userSays(t, repo, "ahora")
	writeGateDoc(t, repo, doc, substackGateDoc(true, append(lines, `- L4 2026-12-02 approval [T1]: substack 1-1: "ahora"`)...))
	if _, waits := substackWaits(docState(t, repo, doc)); waits {
		t.Error("an answer with refs did not count")
	}
}

func TestASubstackAnswerThatDoesNotCountLeavesItWaiting(t *testing.T) {
	for _, c := range []struct {
		name  string
		write func(t *testing.T, repo, doc string, lines []string)
	}{
		{"quoting words the user never sent", func(t *testing.T, repo, doc string, lines []string) {
			userSays(t, repo, "espera")
			writeGateDoc(t, repo, doc, substackGateDoc(true, append(lines, substackAnswer(4, "1-1", "entregalo ahora"))...))
		}},
		{"naming another range", func(t *testing.T, repo, doc string, lines []string) {
			userSays(t, repo, "entregalo ahora")
			writeGateDoc(t, repo, doc, substackGateDoc(true, append(lines, substackAnswer(4, "2-2", "entregalo ahora"))...))
		}},
		{"without a quote", func(t *testing.T, repo, doc string, lines []string) {
			userSays(t, repo, "ahora")
			writeGateDoc(t, repo, doc, substackGateDoc(true, append(lines, "- L4 2026-12-02 approval: substack 1-1: ahora")...))
		}},
	} {
		t.Run(c.name, func(t *testing.T) {
			repo, doc := gateRepo(t, "")
			c.write(t, repo, doc, finishSubstack(t, repo, doc))
			if _, waits := substackWaits(docState(t, repo, doc)); !waits {
				t.Error("the entry answered the substack")
			}
		})
	}
}

func TestASubstackAnswerOlderThanTheWaitDoesNotCount(t *testing.T) {
	repo, doc := gateRepo(t, "")
	userSays(t, repo, "si, stacked")
	userSays(t, repo, "entregalo despues")
	lines := []string{approval(2, "si, stacked"), substackAnswer(3, "1-1", "entregalo despues")}
	writeGateDoc(t, repo, doc, substackGateDoc(false, lines...))
	writeGateDoc(t, repo, doc, substackGateDoc(true, append(lines, "- L4 2026-12-02 note: slice 1 done")...))
	a := docState(t, repo, doc)
	if sub, waits := substackWaits(a); !waits || sub != (taskdoc.Substack{First: 1, Last: 1}) || a.SubstackMark != 3 {
		t.Errorf("an answer written before the substack finished: substackWaits = %v, %v, mark %d; want 1-1, true, 3", sub, waits, a.SubstackMark)
	}
}

func TestASubstackAnswerNeverApprovesAWaitingPlan(t *testing.T) {
	for _, entry := range []string{substackAnswer(2, "1-1", "si, stacked"), `- L2 2026-12-02 approval [T1]: substack 1-1: "si, stacked"`} {
		repo, doc := gateRepo(t, "")
		userSays(t, repo, "si, stacked")
		writeGateDoc(t, repo, doc, substackGateDoc(true, entry))
		if got := editRefusal(t, repo, "Edit", filepath.Join(repo, "a.go")); !strings.Contains(got, "waits for the user's approval") {
			t.Errorf("%s: refusal %q", entry, got)
		}
		if a := docState(t, repo, doc); a.Approved {
			t.Errorf("%s approved the plan", entry)
		}
	}
}

func TestASubstackAnswerNeverApprovesAChangedPlan(t *testing.T) {
	repo, doc := gateRepo(t, "")
	lines := finishSubstack(t, repo, doc)
	grown := substackGateDoc(true, lines...)
	grown = strings.Replace(grown, "- [ ] T2 S1 two: b. Route: inline.\n", "- [ ] T2 S1 two: b. Route: inline.\n- [ ] T3 S1 three: c. Route: inline.\n", 1)
	grown = strings.Replace(grown, "  - 2 two T2\n", "  - 2 two T2,T3\n", 1)
	writeGateDoc(t, repo, doc, grown)
	userSays(t, repo, "entregalo ahora")
	writeGateDoc(t, repo, doc, grown+substackAnswer(4, "1-1", "entregalo ahora")+"\n")
	if got := editRefusal(t, repo, "Edit", filepath.Join(repo, "a.go")); !strings.Contains(got, "changed since the user approved it") {
		t.Errorf("a substack answer after the plan changed: refusal %q", got)
	}
	if _, waits := substackWaits(docState(t, repo, doc)); waits {
		t.Error("the answer did not count for the substack")
	}
}

// growPlan adds T3 to slice 2, which changes the plan and leaves substack 1-1 ready.
func growPlan(src string) string {
	src = strings.Replace(src, "- [ ] T2 S1 two: b. Route: inline.\n", "- [ ] T2 S1 two: b. Route: inline.\n- [ ] T3 S1 three: c. Route: inline.\n", 1)
	return strings.Replace(src, "  - 2 two T2\n", "  - 2 two T2,T3\n", 1)
}

func TestAPlanChangedWhileASubstackWaitsCannotQuoteAnEarlierPrompt(t *testing.T) {
	repo, doc := gateRepo(t, "")
	lines := finishSubstack(t, repo, doc)
	userSays(t, repo, "dale con el plan nuevo")
	grown := growPlan(substackGateDoc(true, lines...))
	writeGateDoc(t, repo, doc, grown)
	writeGateDoc(t, repo, doc, grown+approval(4, "dale con el plan nuevo")+"\n")
	if got := editRefusal(t, repo, "Edit", filepath.Join(repo, "a.go")); !strings.Contains(got, "changed since the user approved it") {
		t.Errorf("a prompt sent before the change approved the changed plan: refusal %q", got)
	}
	if a := docState(t, repo, doc); a.Approved || len(a.Prompts) != 0 || !slices.Equal(a.SubstackPrompts, []string{"dale con el plan nuevo"}) {
		t.Errorf("approved %v, plan prompts %q, substack prompts %q", a.Approved, a.Prompts, a.SubstackPrompts)
	}
}

func TestASubstackAnswerQuotesOnlyPromptsSentWhileItWaits(t *testing.T) {
	repo, doc := gateRepo(t, "")
	userSays(t, repo, "si, stacked")
	userSays(t, repo, "entregalo despues")
	lines := []string{approval(2, "si, stacked")}
	writeGateDoc(t, repo, doc, substackGateDoc(false, lines...))
	lines = append(lines, "- L3 2026-12-02 note: slice 1 done")
	writeGateDoc(t, repo, doc, substackGateDoc(true, lines...))
	promptFrom(t, repo, "<task-notification>entregalo despues</task-notification>", map[string]any{})
	writeGateDoc(t, repo, doc, substackGateDoc(true, append(lines, substackAnswer(4, "1-1", "entregalo despues"))...))
	if a := docState(t, repo, doc); a.SubstackPrompts != nil {
		t.Errorf("prompts kept for the substack: %q", a.SubstackPrompts)
	}
	if _, waits := substackWaits(docState(t, repo, doc)); !waits {
		t.Error("a prompt sent before the substack finished answered it")
	}
}

func TestASubstackAnswerWorksAfterThePlanChanged(t *testing.T) {
	repo, doc := gateRepo(t, "")
	lines := finishSubstack(t, repo, doc)
	userSays(t, repo, "entregalo ahora")
	grown := growPlan(substackGateDoc(true, lines...))
	writeGateDoc(t, repo, doc, grown)
	writeGateDoc(t, repo, doc, grown+substackAnswer(4, "1-1", "entregalo ahora")+"\n")
	if _, waits := substackWaits(docState(t, repo, doc)); waits {
		t.Error("a reply sent before the plan changed could not answer the waiting substack")
	}
}

func TestASubstackAnswerWorksAfterThePlanWasApprovedWhileItWaited(t *testing.T) {
	repo, doc := gateRepo(t, "")
	lines := finishSubstack(t, repo, doc)
	userSays(t, repo, "entregalo ahora")
	grown := growPlan(substackGateDoc(true, lines...))
	writeGateDoc(t, repo, doc, grown)
	userSays(t, repo, "ok el plan nuevo")
	writeGateDoc(t, repo, doc, grown+approval(4, "ok el plan nuevo")+"\n")
	if got := editRefusal(t, repo, "Edit", filepath.Join(repo, "a.go")); !strings.Contains(got, "substack 1-1 in") {
		t.Fatalf("the changed plan was not approved: %q", got)
	}
	if a := docState(t, repo, doc); a.Prompts != nil {
		t.Errorf("plan prompts kept after the approval: %q", a.Prompts)
	}
	writeGateDoc(t, repo, doc, grown+approval(4, "ok el plan nuevo")+"\n"+substackAnswer(5, "1-1", "entregalo ahora")+"\n")
	if _, waits := substackWaits(docState(t, repo, doc)); waits {
		t.Error("the plan approval cleared the prompts kept for the substack")
	}
}

func TestAPlanApprovalStillWorksWithSubstacks(t *testing.T) {
	repo, doc := gateRepo(t, "")
	userSays(t, repo, "si, stacked")
	writeGateDoc(t, repo, doc, substackGateDoc(false, approval(2, "si, stacked")))
	if got := editRefusal(t, repo, "Edit", filepath.Join(repo, "a.go")); got != "" {
		t.Errorf("an approved plan with substacks: %q", got)
	}
	a := docState(t, repo, doc)
	if sub, waits := substackWaits(a); waits || sub != (taskdoc.Substack{}) || !a.Approved || a.Prompts != nil {
		t.Errorf("no substack finished: substackWaits = %v, %v, approved %v, prompts %q", sub, waits, a.Approved, a.Prompts)
	}
}

func TestASubstackThatIsNoLongerReadyStopsWaiting(t *testing.T) {
	repo, doc := gateRepo(t, "")
	lines := finishSubstack(t, repo, doc)
	writeGateDoc(t, repo, doc, substackGateDoc(false, lines...))
	if sub, waits := substackWaits(docState(t, repo, doc)); waits || sub != (taskdoc.Substack{}) {
		t.Errorf("after T1 is reopened: substackWaits = %v, %v; want none", sub, waits)
	}
}

func TestTheSubstackStateRoundTripsThroughPlanGateJSON(t *testing.T) {
	file := filepath.Join(t.TempDir(), "plan-gate.json")
	want := map[string]planApproval{"/doc.md": {Fingerprint: "f", Mark: 2, Seen: 5, Prompts: []string{"ahora"},
		substackWait: substackWait{Substack: taskdoc.Substack{First: 1, Last: 2}, SubstackMark: 4, SubstackPrompts: []string{"luego"}}}}
	if err := savePlanGate(file, "test", want); err != nil {
		t.Fatal(err)
	}
	got, err := loadPlanGate(file)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("round trip: got %+v, want %+v", got, want)
	}
	if !equalApproval(got["/doc.md"], want["/doc.md"]) {
		t.Error("equalApproval differs after a round trip")
	}
	other := want["/doc.md"]
	other.SubstackAnswered = true
	if equalApproval(other, want["/doc.md"]) {
		t.Error("equalApproval ignores the substack answer")
	}
	other = want["/doc.md"]
	other.SubstackPrompts = []string{"ahora"}
	if equalApproval(other, want["/doc.md"]) {
		t.Error("equalApproval ignores the substack prompts")
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{`"substack":`, `"substackmark":`, `"substackprompts":`} {
		if !strings.Contains(string(data), key) {
			t.Errorf("plan-gate.json %s lacks %s", data, key)
		}
	}
}

const substackEntry = `add the Log entry - L<n> <date> approval: substack 1-1: "<their reply, word for word>"`

func TestAFinishedSubstackRefusesEditsLaunchesAndCommitsUntilTheUserAnswers(t *testing.T) {
	repo, doc := gateRepo(t, "")
	lines := finishSubstack(t, repo, doc)
	stage(t, repo, "a.go", "package a\n")
	for again, got := range map[string]string{
		"edit":   refused(t, repo),
		"launch": launchDecision(t, repo, "bushi-writer", writerPrompt),
		"commit": runPreToolUseBash(t, repo, commitA, ""),
	} {
		if !strings.Contains(got, "substack 1-1") || !strings.Contains(got, "deliver it now or later") || !strings.Contains(got, substackEntry) || !strings.Contains(got, "then "+again+" again") {
			t.Errorf("%s while substack 1-1 waits: %q", again, got)
		}
	}
	if got := editRefusal(t, repo, "Edit", doc); got != "" {
		t.Errorf("the task document while substack 1-1 waits: %q", got)
	}
	userSays(t, repo, "later")
	writeGateDoc(t, repo, doc, substackGateDoc(true, append(lines, substackAnswer(4, "1-1", "later"))...))
	if got := refused(t, repo); got != "" {
		t.Errorf("edit after the answer \"later\": %q", got)
	}
	if got := launchDecision(t, repo, "bushi-writer", writerPrompt); got != "" {
		t.Errorf("launch after the answer: %q", got)
	}
	if got := runPreToolUseBash(t, repo, commitA, ""); got != "" {
		t.Errorf("commit after the answer: %q", got)
	}
}

func TestAFinishedSubstackStillRefusesAfterAnAnswerTheUserNeverSent(t *testing.T) {
	repo, doc := gateRepo(t, "")
	lines := finishSubstack(t, repo, doc)
	writeGateDoc(t, repo, doc, substackGateDoc(true, append(lines, substackAnswer(4, "1-1", "later"))...))
	if got := refused(t, repo); !strings.Contains(got, substackEntry) {
		t.Errorf("edit after an answer quoting no prompt: %q", got)
	}
}

func TestTheSubstackGateNeverRefusesWithoutPublishBySubstack(t *testing.T) {
	for name, src := range map[string]string{
		"publish: end":      strings.Replace(substackGateDoc(true, approval(2, "si, stacked")), "slices:\n", "publish: end\nslices:\n", 1),
		"without substacks": strings.Replace(withLog("stacked", approval(2, "si, stacked")), "- [ ] T1 ", "- [x] T1 ", 1),
	} {
		t.Run(name, func(t *testing.T) {
			repo, doc := gateRepo(t, "")
			userSays(t, repo, "si, stacked")
			writeGateDoc(t, repo, doc, src)
			if got := refused(t, repo); got != "" {
				t.Errorf("edit with T1 done: %q", got)
			}
		})
	}
}

func TestThePlanGateOptOutTurnsTheSubstackGateOff(t *testing.T) {
	repo, doc := gateRepo(t, "")
	finishSubstack(t, repo, doc)
	optOutOfThePlanGate(t)
	stage(t, repo, "a.go", "package a\n")
	if got := refused(t, repo); got != "" {
		t.Errorf("edit with the plan gate opted out: %q", got)
	}
	if got := launchDecision(t, repo, "bushi-writer", writerPrompt); got != "" {
		t.Errorf("launch with the plan gate opted out: %q", got)
	}
	if got := runPreToolUseBash(t, repo, commitA, ""); got != "" {
		t.Errorf("commit with the plan gate opted out: %q", got)
	}
}

func TestAPlanThatWaitsIsNamedBeforeTheFinishedSubstack(t *testing.T) {
	repo, doc := gateRepo(t, "")
	lines := finishSubstack(t, repo, doc)
	writeGateDoc(t, repo, doc, growPlan(substackGateDoc(true, lines...)))
	if got := refused(t, repo); !strings.Contains(got, "changed since the user approved it") || strings.Contains(got, "substack 1-1") {
		t.Errorf("a changed plan while substack 1-1 waits: %q", got)
	}
}

func TestTheLastSubstackIsNotRefusedByTheGate(t *testing.T) {
	repo, doc := gateRepo(t, "")
	lines := finishSubstack(t, repo, doc)
	userSays(t, repo, "later")
	lines = append(lines, substackAnswer(4, "1-1", "later"))
	writeGateDoc(t, repo, doc, strings.Replace(substackGateDoc(true, lines...), "- [ ] T2 ", "- [x] T2 ", 1))
	if sub, waits := substackWaits(docState(t, repo, doc)); !waits || sub != (taskdoc.Substack{First: 2, Last: 2}) {
		t.Fatalf("after T2 is done: substackWaits = %v, %v; want 2-2, true", sub, waits)
	}
	if got := refused(t, repo); got != "" {
		t.Errorf("edit once every task is done: %q", got)
	}
}
