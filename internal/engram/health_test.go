package engram

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/check"
)

func healthServer(t *testing.T, version string) Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/health" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprintf(w, `{"service":"engram","status":"ok","version":%q,"instance_id":"abc"}`, version)
	}))
	t.Cleanup(srv.Close)
	return Server{URL: srv.URL}
}

func TestServerFindingWarnsWhenTheServerRunsAnotherVersion(t *testing.T) {
	s := healthServer(t, "3.7.2")
	_, port, _ := net.SplitHostPort(strings.TrimPrefix(s.URL, "http://"))
	f := s.Finding(context.Background(), "3.8.0")
	if f.ID != "engram-server" || f.Level != check.Warn || !strings.Contains(f.Message, "3.7.2") || !strings.Contains(f.Message, "3.8.0") {
		t.Errorf("finding = %+v", f)
	}
	if !strings.Contains(f.Remedy, "run bushi engram restart") || !strings.Contains(f.Remedy, "finish the sessions that are saving memory") || !strings.Contains(f.Remedy, "cannot save memory") {
		t.Errorf("remedy = %q; want the restart command and the memory gap", f.Remedy)
	}
	if m := ManualSteps(s); !strings.Contains(m, "lsof -tiTCP:"+port+" -sTCP:LISTEN") || !strings.Contains(m, "open sessions cannot save memory") {
		t.Errorf("manual steps = %q; want the stop command for port %s and the memory gap", m, port)
	}
}

func TestServerFindingIsOKWhenVersionsMatch(t *testing.T) {
	f := healthServer(t, "3.8.0").Finding(context.Background(), "3.8.0")
	if f.ID != "engram-server" || f.Level != check.OK || !strings.Contains(f.Message, "3.8.0") {
		t.Errorf("finding = %+v", f)
	}
}

func TestServerFindingIsOKWithoutAServer(t *testing.T) {
	l, _ := net.Listen("tcp", "127.0.0.1:0")
	addr := l.Addr().String()
	l.Close()
	f := Server{URL: "http://" + addr}.Finding(context.Background(), "3.8.0")
	if f.ID != "engram-server" || f.Level != check.OK || !strings.Contains(f.Message, "no Engram server") {
		t.Errorf("finding = %+v", f)
	}
}

func TestAServerFromEngramURLGetsNoLocalSteps(t *testing.T) {
	for _, env := range []map[string]string{{"ENGRAM_URL": "http://127.0.0.1:7437"}, {"ENGRAM_SOCKET": "/tmp/engram.sock"}} {
		s := ServerFromEnv(func(k string) string { return env[k] })
		if r := staleRemedy(s); strings.Contains(r, "bushi engram restart") || strings.Contains(r, "lsof") {
			t.Errorf("%v: remedy = %q; want the tool that started it", env, r)
		}
		if m := ManualSteps(s); strings.Contains(m, "lsof") {
			t.Errorf("%v: manual steps = %q; want the tool that started it", env, m)
		}
	}
	if r := staleRemedy(ServerFromEnv(func(string) string { return "" })); !strings.Contains(r, "bushi engram restart") {
		t.Errorf("default server remedy = %q; want the restart command", r)
	}
}

func TestServerFindingOverASocketNamesNoPort(t *testing.T) {
	f := Server{URL: "http://localhost", Socket: "/nonexistent/engram.sock"}.Finding(context.Background(), "3.8.0")
	if f.Level != check.OK {
		t.Errorf("finding = %+v", f)
	}
	s := healthServer(t, "3.7.2")
	s.URL = strings.Replace(s.URL, "127.0.0.1", "localhost", 1)
	s.Socket = "x"
	if r := staleRemedy(s); strings.Contains(r, "lsof") {
		t.Errorf("remedy for a socket = %q; want no port command", r)
	}
}

func TestStaleNoteOnlyWhenVersionsDiffer(t *testing.T) {
	if n := healthServer(t, "3.7.2").StaleNote(context.Background(), "3.8.0"); !strings.Contains(n, "still runs 3.7.2") {
		t.Errorf("note = %q", n)
	}
	if n := healthServer(t, "3.8.0").StaleNote(context.Background(), "3.8.0"); n != "" {
		t.Errorf("note = %q; want none", n)
	}
}

func TestUpgradeNotesAServerLeftOnTheOldVersion(t *testing.T) {
	link, _ := brewEngram(t)
	w := &brewWorld{version: "1.0.0", target: "1.2.0", after: "1.2.0"}
	d := upgradeDeps(t, link, w)
	s := healthServer(t, "1.0.0")
	d.Server = &s
	u := Upgrade(context.Background(), d, "")
	if u.To != "1.2.0" || len(u.Notes) != 1 || !strings.Contains(u.Notes[0], "still runs 1.0.0") {
		t.Errorf("Upgrade = %+v", u)
	}
}
