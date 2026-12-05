package claude

import (
	"bytes"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/taskdoc"
)

// addTaskToSlice1 adds T3 to slice 1, done or not.
func addTaskToSlice1(src string, done bool) string {
	box := "[ ]"
	if done {
		box = "[x]"
	}
	src = strings.Replace(src, "  - 1 one T1\n", "  - 1 one T1,T3\n", 1)
	return strings.Replace(src, "- [ ] T2 S1 two: b. Route: inline.\n", "- [ ] T2 S1 two: b. Route: inline.\n- "+box+" T3 S1 three: c. Route: inline.\n", 1)
}

func TestAnAnsweredSubstackStaysAnsweredAfterThePlanChanges(t *testing.T) {
	repo, doc := gateRepo(t, "")
	lines := finishSubstack(t, repo, doc)
	userSays(t, repo, "ahora")
	lines = append(lines, substackAnswer(4, "1-1", "ahora"))
	writeGateDoc(t, repo, doc, substackGateDoc(true, lines...))
	writeGateDoc(t, repo, doc, addTaskToSlice1(substackGateDoc(true, lines...), false))
	userSays(t, repo, "si, con la tarea nueva")
	lines = append(lines, approval(5, "si, con la tarea nueva"))
	writeGateDoc(t, repo, doc, addTaskToSlice1(substackGateDoc(true, lines...), false))
	writeGateDoc(t, repo, doc, addTaskToSlice1(substackGateDoc(true, lines...), true))
	a := docState(t, repo, doc)
	if !a.Approved {
		t.Fatalf("the grown plan is not approved: %+v", a)
	}
	if sub, waits := substackWaits(a); waits {
		t.Errorf("substack %v answered before the plan changed waits again", sub)
	}
	if got := editRefusal(t, repo, "Edit", filepath.Join(repo, "a.go")); got != "" {
		t.Errorf("edit refused: %q", got)
	}
	if got := runStop(t, map[string]any{"session_id": "s9", "cwd": repo, "last_assistant_message": "Done."}); got.Decision != "" {
		t.Errorf("Stop asks again for an answered substack: %+v", got)
	}
}

func TestStopNeverAsksTwiceForTheSameSubstackInASession(t *testing.T) {
	repo, doc := gateRepo(t, "")
	lines := finishSubstack(t, repo, doc)
	stop := func() hookOutput {
		return runStop(t, map[string]any{"session_id": "s1", "cwd": repo, "last_assistant_message": "Done."})
	}
	if got := stop(); got.Decision != "block" || !strings.HasSuffix(got.Reason, wantSubstackAsk) {
		t.Fatalf("first stop: %+v", got)
	}
	both := strings.Replace(substackGateDoc(true, lines...), "- [ ] T2 ", "- [x] T2 ", 1)
	writeGateDoc(t, repo, doc, both)
	if got := stop(); got.Decision != "block" || !strings.HasSuffix(got.Reason, strings.ReplaceAll(wantSubstackAsk, "1-1", "2-2")) {
		t.Fatalf("stop once 2-2 is finished: %+v", got)
	}
	writeGateDoc(t, repo, doc, substackGateDoc(true, append(lines, "- L4 2026-12-02 note: T2 reopened")...))
	if got := stop(); got.Decision != "" {
		t.Errorf("Stop asked again for 1-1 in the same session: %+v", got)
	}
}

func TestTheGateAndStopAskAboutAFinishedSubstackOncePerSession(t *testing.T) {
	repo, doc := gateRepo(t, "")
	finishSubstack(t, repo, doc)
	if got := runStop(t, map[string]any{"session_id": "s1", "cwd": repo, "last_assistant_message": "Done."}); got.Decision != "block" {
		t.Fatalf("first stop: %+v", got)
	}
	got := editRefusalFor(t, repo, "s1", "Edit", filepath.Join(repo, "a.go"))
	for _, want := range []string{"already asked", "do not ask again", substackEntry, "then edit again"} {
		if !strings.Contains(got, want) {
			t.Errorf("edit after Stop asked in s1 lacks %q: %q", want, got)
		}
	}
	if got := editRefusalFor(t, repo, "s2", "Edit", filepath.Join(repo, "a.go")); !strings.Contains(got, "ask them in one line") || strings.Contains(got, "already asked") {
		t.Errorf("edit in a session never asked: %q", got)
	}
	if got := runStop(t, map[string]any{"session_id": "s2", "cwd": repo, "last_assistant_message": "Done."}); got.Decision != "" {
		t.Errorf("Stop asked again after the gate asked in s2: %+v", got)
	}
}

// runPreToolUseBashAs runs the Bash gate for command in session and returns its deny reason, empty when it allows.
func runPreToolUseBashAs(t *testing.T, cwd, session, command string) string {
	t.Helper()
	raw, _ := json.Marshal(map[string]any{"cwd": cwd, "session_id": session, "tool_name": "Bash", "tool_input": map[string]any{"command": command}})
	var out bytes.Buffer
	if err := PreToolUseBash(bytes.NewReader(raw), &out); err != nil {
		t.Fatal(err)
	}
	if out.Len() == 0 {
		return ""
	}
	var o hookOutput
	if err := json.Unmarshal(out.Bytes(), &o); err != nil || o.HookSpecificOutput == nil {
		t.Fatalf("gate output %s", out.String())
	}
	return o.HookSpecificOutput.PermissionDecisionReason
}

func TestTheGateAsksAboutAFinishedSubstackOnceAcrossEditsAndCommits(t *testing.T) {
	repo, doc := gateRepo(t, "")
	finishSubstack(t, repo, doc)
	a := filepath.Join(repo, "a.go")
	if got := editRefusalFor(t, repo, "s1", "Edit", a); !strings.Contains(got, "run its evidence pass") || !strings.Contains(got, "ask them in one line") {
		t.Errorf("first edit in s1: %q", got)
	}
	if got := editRefusalFor(t, repo, "s1", "Edit", a); !strings.Contains(got, "already asked") {
		t.Errorf("second edit in s1: %q", got)
	}
	stage(t, repo, "a.go", "package a\n")
	if got := runPreToolUseBashAs(t, repo, "s1", commitA); !strings.Contains(got, "already asked") || !strings.Contains(got, "then commit again") {
		t.Errorf("commit in s1: %q", got)
	}
	if got := runStop(t, map[string]any{"session_id": "s1", "cwd": repo, "last_assistant_message": "Done."}); got.Decision != "" {
		t.Errorf("Stop in s1 after the gate asked: %+v", got)
	}
	for i := range 2 {
		if got := editRefusalFor(t, repo, "", "Edit", a); !strings.Contains(got, "ask them in one line") {
			t.Errorf("edit %d without a session: %q", i+1, got)
		}
	}
}

func TestASubstackAnsweredBeforeTheRangeListIsKeptWhenItStopsBeingReady(t *testing.T) {
	one := taskdoc.Substack{First: 1, Last: 1}
	w := settleSubstack(substackWait{Substack: one, SubstackMark: 2, SubstackAnswered: true}, 5, []byte(addTaskToSlice1(substackGateDoc(true), false)))
	if w.Substack != (taskdoc.Substack{}) || !slices.Equal(w.SubstacksAnswered, []taskdoc.Substack{one}) {
		t.Errorf("an answer saved without the range list was lost: %+v", w)
	}
	w = settleSubstack(w, 6, []byte(addTaskToSlice1(substackGateDoc(true), true)))
	if _, waits := substackWaits(planApproval{substackWait: w}); waits {
		t.Errorf("the answered range waits again once ready: %+v", w)
	}
}
