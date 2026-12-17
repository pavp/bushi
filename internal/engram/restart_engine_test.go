package engram

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/pavp/bushi/internal/execrun"
)

// engineWorld is a server that goes down on SIGTERM and comes back on the new version when run -d starts it.
type engineWorld struct {
	mu                  sync.Mutex
	state               string // old, down, new
	ignoresSignal       bool
	startFails          bool
	othersStartOnSignal bool
	hangsOnSignal       bool
	listenerPID         int
	signals             []int
	starts              [][]string
}

func (w *engineWorld) set(s string) { w.mu.Lock(); w.state = s; w.mu.Unlock() }

func (w *engineWorld) plan(t *testing.T) (Deps, Plan) {
	t.Helper()
	w.state = "old"
	if w.listenerPID == 0 {
		w.listenerPID = 7552
	}
	srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		w.mu.Lock()
		state := w.state
		w.mu.Unlock()
		switch state {
		case "down":
			rw.WriteHeader(http.StatusServiceUnavailable)
		case "old":
			fmt.Fprint(rw, `{"service":"engram","version":"3.7.2","instance_id":"abc"}`)
		default:
			fmt.Fprint(rw, `{"service":"engram","version":"3.8.0","instance_id":"abc"}`)
		}
	}))
	t.Cleanup(srv.Close)
	run := func(_ context.Context, argv []string, _ time.Duration) (execrun.Result, error) {
		line := strings.Join(argv, " ")
		switch {
		case strings.Contains(line, "-sTCP:LISTEN"):
			w.mu.Lock()
			state := w.state
			w.mu.Unlock()
			if state == "down" && !w.hangsOnSignal {
				return execrun.Result{}, nil
			}
			return execrun.Result{Stdout: []byte(fmt.Sprintf("p%d\nu501\n", w.listenerPID))}, nil
		case strings.Contains(line, "-d txt"):
			return execrun.Result{Stdout: []byte("p7552\nftxt\nn/opt/homebrew/Cellar/engram/3.7.2/bin/engram\n")}, nil
		case strings.Contains(line, " run -d "):
			w.starts = append(w.starts, argv)
			if w.startFails {
				return execrun.Result{}, errors.New("exit 1")
			}
			w.set("new")
			return execrun.Result{Stdout: []byte("Started engram daemon: pid 9000 on port 7437\n")}, nil
		}
		return execrun.Result{}, errors.New("unexpected " + line)
	}
	s := Server{URL: srv.URL}
	d := Deps{Run: run, LookPath: func(n string) (string, error) { return "/b/" + n, nil }, Server: &s}
	p := Plan{Server: s, Port: "7437", ServerVersion: "3.7.2", CLIVersion: "3.8.0", PID: 7552,
		Executable: "/opt/homebrew/Cellar/engram/3.7.2/bin/engram", Engram: "/opt/homebrew/bin/engram", InstanceID: "abc"}
	return d, p
}

func (w *engineWorld) signal(pid int) error {
	w.signals = append(w.signals, pid)
	switch {
	case w.ignoresSignal:
	case w.othersStartOnSignal:
		w.set("new")
	case w.hangsOnSignal:
		w.set("down")
	default:
		w.set("down")
	}
	return nil
}

func fastWaits(t *testing.T) {
	prevStop, prevStart, prevPoll := stopWait, startWait, pollEvery
	stopWait, startWait, pollEvery = 300*time.Millisecond, 300*time.Millisecond, 10*time.Millisecond
	t.Cleanup(func() { stopWait, startWait, pollEvery = prevStop, prevStart, prevPoll })
}

func TestRestartStopsTheServerAndStartsTheInstalledEngram(t *testing.T) {
	fastWaits(t)
	w := &engineWorld{}
	d, p := w.plan(t)
	if err := Restart(context.Background(), d, p, w.signal); err != nil {
		t.Fatal(err)
	}
	want := "/usr/bin/env ENGRAM_CLOUD_AUTOSYNC=1 /opt/homebrew/bin/engram run -d -p 7437"
	if len(w.signals) != 1 || w.signals[0] != 7552 || len(w.starts) != 1 || strings.Join(w.starts[0], " ") != want {
		t.Errorf("signals %v, starts %v; want one SIGTERM to 7552 and %q", w.signals, w.starts, want)
	}
}

func TestRestartCountsAServerASessionStartedAsDone(t *testing.T) {
	fastWaits(t)
	w := &engineWorld{othersStartOnSignal: true}
	d, p := w.plan(t)
	if err := Restart(context.Background(), d, p, w.signal); err != nil || len(w.starts) != 0 {
		t.Errorf("err %v, starts %v; want success without starting another server", err, w.starts)
	}
}

func TestRestartRefusesWhenTheListenerChangedSinceThePlan(t *testing.T) {
	fastWaits(t)
	w := &engineWorld{listenerPID: 8000}
	d, p := w.plan(t)
	err := Restart(context.Background(), d, p, w.signal)
	if err == nil || !strings.Contains(err.Error(), "changed") || len(w.signals) != 0 {
		t.Errorf("err %v, signals %v; want a refusal before any signal", err, w.signals)
	}
}

func TestRestartRefusesAPlanThatChangesNothing(t *testing.T) {
	w := &engineWorld{}
	d, p := w.plan(t)
	p.Refusal = "lsof is not on PATH"
	if err := Restart(context.Background(), d, p, w.signal); err == nil || len(w.signals) != 0 {
		t.Errorf("err %v, signals %v", err, w.signals)
	}
}

func TestRestartGivesUpWhenTheServerDoesNotStop(t *testing.T) {
	fastWaits(t)
	w := &engineWorld{ignoresSignal: true}
	d, p := w.plan(t)
	err := Restart(context.Background(), d, p, w.signal)
	if err == nil || !strings.Contains(err.Error(), "did not stop") || len(w.starts) != 0 {
		t.Errorf("err %v, starts %v; want a stop failure and no start", err, w.starts)
	}
}

func TestRestartWaitsForThePortNotOnlyForHealth(t *testing.T) {
	fastWaits(t)
	w := &engineWorld{hangsOnSignal: true}
	d, p := w.plan(t)
	err := Restart(context.Background(), d, p, w.signal)
	if err == nil || !strings.Contains(err.Error(), "did not stop") || len(w.starts) != 0 {
		t.Errorf("err %v, starts %v; want a stop failure while the old listener holds the port", err, w.starts)
	}
}

func TestPlanDescribesWhatARestartDoes(t *testing.T) {
	w := &engineWorld{}
	_, p := w.plan(t)
	got := p.Describe()
	for _, want := range []string{"would stop the Engram server 3.7.2 (pid 7552, /opt/homebrew/Cellar/engram/3.7.2/bin/engram) on port 7437",
		"start engram 3.8.0 with ENGRAM_CLOUD_AUTOSYNC=1 /opt/homebrew/bin/engram run -d -p 7437", "cannot save memory"} {
		if !strings.Contains(got, want) {
			t.Errorf("describe lacks %q:\n%s", want, got)
		}
	}
}

func TestRestartNamesTheStartCommandWhenNoServerComesBack(t *testing.T) {
	fastWaits(t)
	w := &engineWorld{startFails: true}
	d, p := w.plan(t)
	err := Restart(context.Background(), d, p, w.signal)
	if err == nil || !strings.Contains(err.Error(), "ENGRAM_CLOUD_AUTOSYNC=1 /opt/homebrew/bin/engram run -d -p 7437") || !strings.Contains(err.Error(), "cannot save memory") || strings.Contains(err.Error(), "<nil>") {
		t.Errorf("err = %v", err)
	}
}
