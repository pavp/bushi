package engram

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/pavp/bushi/internal/execrun"
)

// restartWorld is a stale local server with every guard passing; each test breaks one thing.
type restartWorld struct {
	service, serverVersion, serverID, cliID string
	noServer                                bool
	listeners                               string
	exe                                     string
	missing                                 map[string]bool
	env                                     map[string]string
	uid                                     int
}

func goodWorld() restartWorld {
	return restartWorld{service: "engram", serverVersion: "3.7.2", serverID: "abc", cliID: "abc",
		listeners: "p7552\nu501\nf9\n", exe: "p7552\nftxt\nn/opt/homebrew/Cellar/engram/3.7.2/bin/engram\nftxt\nn/x/engram.db-shm\n", uid: 501}
}

func (w restartWorld) plan(t *testing.T) Plan {
	t.Helper()
	s := Server{URL: "http://127.0.0.1:1"}
	if !w.noServer {
		srv := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
			fmt.Fprintf(rw, `{"service":%q,"status":"ok","version":%q,"instance_id":%q}`, w.service, w.serverVersion, w.serverID)
		}))
		t.Cleanup(srv.Close)
		s = Server{URL: srv.URL}
	}
	run := func(_ context.Context, argv []string, _ time.Duration) (execrun.Result, error) {
		switch {
		case argv[1] == "version":
			return execrun.Result{Stdout: []byte("engram 3.8.0\n")}, nil
		case argv[1] == "instance-id":
			if w.cliID == "" {
				return execrun.Result{}, errors.New("exit 1")
			}
			return execrun.Result{Stdout: []byte(w.cliID + "\n")}, nil
		case strings.Contains(strings.Join(argv, " "), "-sTCP:LISTEN"):
			return execrun.Result{Stdout: []byte(w.listeners)}, nil
		case strings.Contains(strings.Join(argv, " "), "-d txt"):
			return execrun.Result{Stdout: []byte(w.exe)}, nil
		}
		return execrun.Result{}, errors.New("unexpected " + strings.Join(argv, " "))
	}
	d := Deps{Run: run, LookPath: func(name string) (string, error) {
		if w.missing[name] {
			return "", errors.New("not found")
		}
		return "/b/" + name, nil
	}, Server: &s}
	return PlanRestart(context.Background(), d, func(k string) string { return w.env[k] }, w.uid)
}

func TestPlanRestartTargetsAStaleLocalServer(t *testing.T) {
	p := goodWorld().plan(t)
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(p.Server.URL, "http://"))
	if p.Nothing != "" || p.Refusal != "" || p.PID != 7552 || p.Port != port || p.ServerVersion != "3.7.2" || p.CLIVersion != "3.8.0" ||
		p.Executable != "/opt/homebrew/Cellar/engram/3.7.2/bin/engram" {
		t.Errorf("plan = %+v", p)
	}
}

func TestPlanRestartTargetsAServerWhoseExecutableAnUpgradeDeleted(t *testing.T) {
	w := goodWorld()
	w.exe = "p7552\nftxt\nn/home/linuxbrew/.linuxbrew/Cellar/engram/3.7.2/bin/engram (deleted)\n"
	p := w.plan(t)
	if p.Refusal != "" || p.PID != 7552 || p.Executable != "/home/linuxbrew/.linuxbrew/Cellar/engram/3.7.2/bin/engram" {
		t.Errorf("plan = %+v; want the deleted engram planned", p)
	}
}

func TestPlanRestartFindsNothingToRestart(t *testing.T) {
	none := goodWorld()
	none.noServer = true
	same := goodWorld()
	same.serverVersion = "3.8.0"
	for name, tt := range map[string]struct {
		w    restartWorld
		want string
	}{"no server": {none, "no Engram server"}, "same version": {same, "already runs 3.8.0"}} {
		t.Run(name, func(t *testing.T) {
			p := tt.w.plan(t)
			if !strings.Contains(p.Nothing, tt.want) || p.Refusal != "" || p.PID != 0 {
				t.Errorf("plan = %+v; want nothing to restart (%q)", p, tt.want)
			}
		})
	}
}

func TestPlanRestartRefusesOnAnyDoubt(t *testing.T) {
	cases := map[string]struct {
		change func(*restartWorld)
		want   string
	}{
		"socket":             {func(w *restartWorld) { w.env = map[string]string{"ENGRAM_SOCKET": "/s"} }, "ENGRAM_SOCKET"},
		"url":                {func(w *restartWorld) { w.env = map[string]string{"ENGRAM_URL": "http://127.0.0.1:7437"} }, "ENGRAM_URL"},
		"not engram":         {func(w *restartWorld) { w.service = "other" }, "not an Engram server"},
		"other data dir":     {func(w *restartWorld) { w.cliID = "xyz" }, "another data directory"},
		"instance id fails":  {func(w *restartWorld) { w.cliID = "" }, "instance id"},
		"no lsof":            {func(w *restartWorld) { w.missing = map[string]bool{"lsof": true} }, "lsof"},
		"no listener":        {func(w *restartWorld) { w.listeners = "" }, "listener"},
		"several listeners":  {func(w *restartWorld) { w.listeners = "p1\nu501\np2\nu501\n" }, "listener"},
		"another owner":      {func(w *restartWorld) { w.uid = 0 }, "owned by another user"},
		"another executable": {func(w *restartWorld) { w.exe = "p7552\nftxt\nn/usr/bin/python3\n" }, "not engram"},
		"unknown executable": {func(w *restartWorld) { w.exe = "" }, "executable"},
	}
	for name, tt := range cases {
		t.Run(name, func(t *testing.T) {
			w := goodWorld()
			tt.change(&w)
			p := w.plan(t)
			if !strings.Contains(p.Refusal, tt.want) || p.Nothing != "" {
				t.Errorf("plan = %+v; want a refusal naming %q", p, tt.want)
			}
		})
	}
}
