package adapter

import (
	"errors"
	"strings"
	"testing"
	"time"
)

func TestWakeReportsEachRecordedThreadsNews(t *testing.T) {
	f := &fakeHC{replies: map[string]reply{"hc wait --children any": {out: `{"terminal":"t1f7","ended":true,"reason":"children","turn":3,"children":[
		{"terminal":"t2a0","ended":true,"reason":"status","status":"blocked","turn":1,"children":[]},
		{"terminal":"t2a1","ended":true,"reason":"status","status":"idle","turn":2,"children":[]},
		{"terminal":"t2a2","ended":true,"reason":"exit","exit_code":0,"turn":2,"children":[]},
		{"terminal":"t2a3","ended":true,"reason":"status","status":"error","turn":2,"children":[]},
		{"terminal":"t2a4","ended":false,"reason":"running","turn":2,"children":[]},
		{"terminal":"t9zz","ended":true,"reason":"status","status":"blocked","turn":2,"children":[]}]}`}}}
	got, err := newHC(f, nil).Wake([]string{"t2a0", "t2a1", "t2a2", "t2a3", "t2a4"}, 90*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for _, e := range got {
		kinds = append(kinds, e.Handle+"="+e.Kind)
	}
	if strings.Join(kinds, " ") != "t2a0=blocked t2a1=stopped t2a2=gone t2a3=error" {
		t.Fatalf("events = %v", kinds)
	}
	if f.calls[0] != "hc wait --children any --json --timeout 90" {
		t.Fatalf("call = %q", f.calls[0])
	}
}

func TestWakeReportsAMessageOrATimeout(t *testing.T) {
	for reason, kind := range map[string]string{"message": "message", "timeout": "timeout"} {
		f := &fakeHC{replies: map[string]reply{"hc wait": {out: `{"terminal":"t1f7","ended":true,"reason":"` + reason + `","turn":3,"children":[]}`}}}
		got, err := newHC(f, nil).Wake([]string{"t2a0"}, time.Minute)
		if err != nil || len(got) != 1 || got[0].Kind != kind || got[0].Handle != "" {
			t.Errorf("%s: Wake = %+v, %v", reason, got, err)
		}
	}
}

func TestSendRefusedByABlockedThreadIsErrBlockedAndNeverForced(t *testing.T) {
	f := &fakeHC{replies: map[string]reply{"hc send": {code: 9}}}
	if err := newHC(f, nil).Send("t2a0", "go on"); !errors.Is(err, ErrBlocked) {
		t.Fatalf("Send = %v, want ErrBlocked", err)
	}
	if len(f.calls) != 1 || strings.Contains(f.calls[0], "--force") {
		t.Fatalf("calls = %v", f.calls)
	}
}

func TestFocusShowsTheThreadsAgent(t *testing.T) {
	f := &fakeHC{replies: map[string]reply{"herdr-app do agent.focus": {}}}
	if err := newHC(f, nil).Focus("t2a0"); err != nil {
		t.Fatal(err)
	}
	if f.calls[0] != "herdr-app do agent.focus --terminal t2a0" {
		t.Fatalf("call = %q", f.calls[0])
	}
}

func TestCleanKillsAndRemovesOnlyAThreadBushiLaunched(t *testing.T) {
	f := &fakeHC{replies: map[string]reply{
		"hc get t2a0 --json": {out: `{"address":"t2a0","labels":{"bushi.task":"x"}}`},
		"hc get t1f7 --json": {out: `{"address":"t1f7","labels":{"herdr.space":"sp1"}}`},
		"hc kill t2a0":       {},
		"hc rm t2a0":         {},
	}}
	h := newHC(f, nil)
	if err := h.Clean("t1f7"); err == nil {
		t.Fatal("Clean removed a terminal Bushi did not launch")
	}
	for _, c := range f.calls {
		if strings.HasPrefix(c, "hc kill") || strings.HasPrefix(c, "hc rm") {
			t.Fatalf("touched a foreign terminal: %q", c)
		}
	}
	f.calls = nil
	if err := h.Clean("t2a0"); err != nil {
		t.Fatal(err)
	}
	if strings.Join(f.calls, "; ") != "hc get t2a0 --json; hc kill t2a0 --json; hc rm t2a0 --json" {
		t.Fatalf("calls = %v", f.calls)
	}
}

func TestCleanOfAGoneOrFinishedThreadSucceeds(t *testing.T) {
	gone := &fakeHC{replies: map[string]reply{"hc get t2a0": {code: 3}}}
	if err := newHC(gone, nil).Clean("t2a0"); err != nil {
		t.Fatalf("Clean of a gone thread = %v", err)
	}
	finished := &fakeHC{replies: map[string]reply{
		"hc get t2a0": {out: `{"address":"t2a0","labels":{"bushi.task":"x"}}`},
		"hc kill":     {code: 11},
		"hc rm":       {},
	}}
	if err := newHC(finished, nil).Clean("t2a0"); err != nil {
		t.Fatalf("Clean of a finished thread = %v", err)
	}
}

// Herdr learns of a terminal hc just started a moment later, and says so; focus asks again while it does.
func TestFocusWaitsForHerdrToKnowANewTerminal(t *testing.T) {
	defer func(p time.Duration) { focusPause = p }(focusPause)
	focusPause = time.Millisecond
	notYet := []byte(`{"error": "no running terminal \"t2a0\""}`)
	var calls int
	h := newHC(&fakeHC{}, nil)
	h.Run = func(name string, args ...string) ([]byte, int, error) {
		if calls++; calls < 3 {
			return notYet, 1, nil
		}
		return []byte(`{"ok": true}`), 0, nil
	}
	if err := h.Focus("t2a0"); err != nil || calls != 3 {
		t.Fatalf("Focus = %v after %d calls, want nil after 3", err, calls)
	}
	calls = 0
	h.Run = func(string, ...string) ([]byte, int, error) { calls++; return notYet, 1, nil }
	if err := h.Focus("t2a0"); err == nil || !strings.Contains(err.Error(), "no running terminal") || calls != focusTries {
		t.Fatalf("Focus = %v after %d calls, want the error after %d", err, calls, focusTries)
	}
	calls = 0
	h.Run = func(string, ...string) ([]byte, int, error) {
		calls++
		return []byte(`{"error": "no such pane"}`), 1, nil
	}
	if err := h.Focus("t2a0"); err == nil || calls != 1 {
		t.Fatalf("Focus = %v after %d calls, want another error at once", err, calls)
	}
}
