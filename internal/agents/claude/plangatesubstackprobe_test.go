package claude

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/taskdoc"
)

// pvThreeSlices: slices 1,2,3 holding T1,T2,T3, cut by cuts, with the tasks in done marked done.
func pvThreeSlices(cuts string, done []string, lines ...string) string {
	src := strings.Replace(withLog("stacked", lines...), "slices:\n", "substacks: "+cuts+"\nslices:\n", 1)
	src = strings.Replace(src, "  - 2 two T2\n", "  - 2 two T2\n  - 3 three T3\n", 1)
	src = strings.Replace(src, "- [ ] T2 S1 two: b. Route: inline.\n", "- [ ] T2 S1 two: b. Route: inline.\n- [ ] T3 S1 three: c. Route: inline.\n", 1)
	for _, id := range done {
		src = strings.Replace(src, "- [ ] "+id+" ", "- [x] "+id+" ", 1)
	}
	return src
}

func TestProbeAnsweredRangeNeverAnswersTheMergedRangeAfterCutsChange(t *testing.T) {
	repo, doc := gateRepo(t, "")
	writeGateDoc(t, repo, doc, pvThreeSlices("1,2", nil))
	userSays(t, repo, "si, stacked")
	lines := []string{approval(2, "si, stacked")}
	writeGateDoc(t, repo, doc, pvThreeSlices("1,2", nil, lines...))
	lines = append(lines, "- L3 2026-12-02 note: slice 1 done")
	writeGateDoc(t, repo, doc, pvThreeSlices("1,2", []string{"T1"}, lines...))
	if sub, w := substackWaits(docState(t, repo, doc)); !w || sub != (taskdoc.Substack{First: 1, Last: 1}) {
		t.Fatalf("1-1 should wait: %v %v", sub, w)
	}
	userSays(t, repo, "entregalo ahora")
	lines = append(lines, substackAnswer(4, "1-1", "entregalo ahora"))
	writeGateDoc(t, repo, doc, pvThreeSlices("1,2", []string{"T1"}, lines...))
	if _, w := substackWaits(docState(t, repo, doc)); w {
		t.Fatal("1-1 not answered")
	}
	// cuts change to 2: ranges 1-2, 3-3; plan re-approved; then T2 done -> 1-2 ready, must wait
	writeGateDoc(t, repo, doc, pvThreeSlices("2", []string{"T1"}, lines...))
	userSays(t, repo, "si, juntalos en uno")
	lines = append(lines, approval(5, "si, juntalos en uno"))
	writeGateDoc(t, repo, doc, pvThreeSlices("2", []string{"T1"}, lines...))
	if a := docState(t, repo, doc); !a.Approved {
		t.Fatalf("not re-approved: %+v", a)
	}
	lines = append(lines, "- L6 2026-12-02 note: slice 2 done")
	writeGateDoc(t, repo, doc, pvThreeSlices("2", []string{"T1", "T2"}, lines...))
	if sub, w := substackWaits(docState(t, repo, doc)); !w || sub != (taskdoc.Substack{First: 1, Last: 2}) {
		t.Errorf("1-2 should wait after the cuts merged 1-1 into it: %v %v %+v", sub, w, docState(t, repo, doc))
	}
	if got := editRefusal(t, repo, "Edit", repo+"/a.go"); got == "" {
		t.Error("edit not refused while 1-2 waits")
	}
}

func TestProbePlanApprovalNeverAnswersSubstackAndViceVersa(t *testing.T) {
	repo, doc := gateRepo(t, "")
	lines := finishSubstack(t, repo, doc)
	userSays(t, repo, "si, adelante con todo")
	writeGateDoc(t, repo, doc, substackGateDoc(true, append(lines, approval(4, "si, adelante con todo"))...))
	if _, w := substackWaits(docState(t, repo, doc)); !w {
		t.Error("a plan approval entry answered the substack")
	}
	// vice versa: grow plan (waits), substack answer must not approve it
	grown := addTaskToSlice1(substackGateDoc(true, lines...), false)
	writeGateDoc(t, repo, doc, grown)
	if a := docState(t, repo, doc); a.Approved {
		t.Fatal("grown plan still approved")
	}
	userSays(t, repo, "luego lo entregas")
	writeGateDoc(t, repo, doc, addTaskToSlice1(substackGateDoc(true, append(lines, substackAnswer(5, "1-1", "luego lo entregas"))...), false))
	if a := docState(t, repo, doc); a.Approved {
		t.Error("a substack answer approved the plan")
	}
}

func TestProbeAnswerOlderThanWaitOrQuotingEarlierPromptDoesNotCount(t *testing.T) {
	repo, doc := gateRepo(t, "")
	lines := finishSubstack(t, repo, doc)
	userSays(t, repo, "ahora")
	lines = append(lines, substackAnswer(4, "1-1", "ahora"))
	writeGateDoc(t, repo, doc, substackGateDoc(true, lines...))
	// prompt sent while no substack waits, then an early answer for 2-2 written before 2-2 is ready
	userSays(t, repo, "entrega el dos")
	lines = append(lines, substackAnswer(5, "2-2", "entrega el dos"))
	writeGateDoc(t, repo, doc, substackGateDoc(true, lines...))
	// 2-2: 2 slices, cut 1 -> 2-2 is last; use 3-slice? last substack still waits in state; check state
	both := strings.Replace(substackGateDoc(true, lines...), "- [ ] T2 ", "- [x] T2 ", 1)
	writeGateDoc(t, repo, doc, both)
	if sub, w := substackWaits(docState(t, repo, doc)); !w || sub != (taskdoc.Substack{First: 2, Last: 2}) {
		t.Errorf("2-2 answered by an entry older than its wait: %v %v", sub, w)
	}
	// a newer entry quoting a prompt sent before the wait still does not count
	lines2 := append(append([]string{}, lines...), substackAnswer(6, "2-2", "entrega el dos"))
	writeGateDoc(t, repo, doc, strings.Replace(substackGateDoc(true, lines2...), "- [ ] T2 ", "- [x] T2 ", 1))
	if _, w := substackWaits(docState(t, repo, doc)); !w {
		t.Error("2-2 answered by quoting a prompt sent before it waited")
	}
	// and a fresh prompt + entry does
	userSays(t, repo, "despues")
	lines3 := append(append([]string{}, lines2...), substackAnswer(7, "2-2", "despues"))
	writeGateDoc(t, repo, doc, strings.Replace(substackGateDoc(true, lines3...), "- [ ] T2 ", "- [x] T2 ", 1))
	if _, w := substackWaits(docState(t, repo, doc)); w {
		t.Error("2-2 not answered by a proper entry")
	}
}

func TestProbeLegacyStateEndToEnd(t *testing.T) {
	repo, doc := gateRepo(t, "")
	lines := finishSubstack(t, repo, doc)
	userSays(t, repo, "ahora")
	lines = append(lines, substackAnswer(4, "1-1", "ahora"))
	writeGateDoc(t, repo, doc, substackGateDoc(true, lines...))
	file, _ := planGateFile(repo)
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	var raw map[string]map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		t.Fatal(err)
	}
	for _, v := range raw {
		if _, ok := v["substacksanswered"]; !ok {
			t.Logf("no list present (ok on baseline)")
		}
		delete(v, "substacksanswered")
		if v["substackanswered"] != true {
			t.Fatalf("legacy flag missing: %v", v)
		}
	}
	out, _ := json.Marshal(raw)
	if err := os.WriteFile(file, out, 0o644); err != nil {
		t.Fatal(err)
	}
	if _, w := substackWaits(docState(t, repo, doc)); w {
		t.Fatal("legacy answered state waits on load")
	}
	writeGateDoc(t, repo, doc, addTaskToSlice1(substackGateDoc(true, lines...), false))
	userSays(t, repo, "si, con la tarea nueva")
	lines = append(lines, approval(5, "si, con la tarea nueva"))
	writeGateDoc(t, repo, doc, addTaskToSlice1(substackGateDoc(true, lines...), false))
	writeGateDoc(t, repo, doc, addTaskToSlice1(substackGateDoc(true, lines...), true))
	if sub, w := substackWaits(docState(t, repo, doc)); w {
		t.Errorf("legacy answer for %v lost after plan change", sub)
	}
}

func TestProbeStopAsksOncePerSessionAndNewSessionAsksAgain(t *testing.T) {
	repo, doc := gateRepo(t, "")
	lines := finishSubstack(t, repo, doc)
	stop := func(s string) hookOutput {
		return runStop(t, map[string]any{"session_id": s, "cwd": repo, "last_assistant_message": "Done."})
	}
	if got := stop("a"); got.Decision != "block" {
		t.Fatalf("first: %+v", got)
	}
	if got := stop("a"); got.Decision != "" {
		t.Errorf("second same session: %+v", got)
	}
	both := strings.Replace(substackGateDoc(true, lines...), "- [ ] T2 ", "- [x] T2 ", 1)
	writeGateDoc(t, repo, doc, both)
	if got := stop("a"); got.Decision != "block" || !strings.Contains(got.Reason, "2-2") {
		t.Errorf("new substack 2-2 not asked: %+v", got)
	}
	if got := stop("a"); got.Decision != "" {
		t.Errorf("2-2 asked twice: %+v", got)
	}
	writeGateDoc(t, repo, doc, substackGateDoc(true, append(lines, "- L4 2026-12-02 note: T2 reopened")...))
	if got := stop("a"); got.Decision != "" {
		t.Errorf("1-1 asked again in session a: %+v", got)
	}
	if got := stop("b"); got.Decision != "block" || !strings.Contains(got.Reason, "1-1") {
		t.Errorf("new session b does not ask 1-1: %+v", got)
	}
}
