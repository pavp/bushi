package engram

import (
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"
)

type fakeObs struct {
	ID      int    `json:"id"`
	Type    string `json:"type"`
	Title   string `json:"title"`
	Created string `json:"created_at"`
}

// fakeEngram answers /project/current with project for cwd and /observations with obs for that project only.
func fakeEngram(t *testing.T, cwd, project string, obs []fakeObs) http.Handler {
	t.Helper()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /project/current", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("cwd") != cwd {
			http.Error(w, "unknown cwd", http.StatusBadRequest)
			return
		}
		json.NewEncoder(w).Encode(map[string]string{"project": project, "project_source": "git_root"})
	})
	mux.HandleFunc("GET /observations", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("project") != project || r.URL.Query().Get("limit") != "500" {
			json.NewEncoder(w).Encode([]fakeObs{{ID: 99, Type: "decision", Title: "other project", Created: "2026-11-30 12:00:00"}})
			return
		}
		json.NewEncoder(w).Encode(obs)
	})
	return mux
}

func TestIndexListsDecisionsAndArchitectureNewestFirst(t *testing.T) {
	srv := httptest.NewServer(fakeEngram(t, "/w/tally", "tally", []fakeObs{
		{1, "decision", "CSV only", "2026-11-29 09:00:00"},
		{2, "bugfix", "a fix", "2026-11-29 09:30:00"},
		{3, "architecture", "one package", "2026-11-29 10:00:00"},
		{4, "discovery", "a finding", "2026-11-29 11:00:00"},
		{5, "decision", "ISO dates", "2026-11-29 09:05:00"},
	}))
	defer srv.Close()
	got, err := Server{URL: srv.URL}.Index(context.Background(), "/w/tally", 9500, 0)
	if err != nil {
		t.Fatal(err)
	}
	want := "Engram index for project tally, decisions and architecture, newest first:\n" +
		"#3 one package\n#5 ISO dates\n#1 CSV only\n"
	if got != want {
		t.Errorf("index =\n%s\nwant\n%s", got, want)
	}
}

func TestIndexCapsWithAnOverflowLine(t *testing.T) {
	var obs []fakeObs
	for i := 1; i <= 50; i++ {
		obs = append(obs, fakeObs{i, "decision", strings.Repeat("t", 40), fmt.Sprintf("2026-11-29 09:%02d:00", i)})
	}
	srv := httptest.NewServer(fakeEngram(t, "/w/tally", "tally", obs))
	defer srv.Close()
	got, err := Server{URL: srv.URL}.Index(context.Background(), "/w/tally", 1000, 0)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(got, "\n"), "\n")
	shown := len(lines) - 2
	if len(got) > 1000 || shown < 1 || lines[len(lines)-1] != fmt.Sprintf("%d more, use mem_search", 50-shown) {
		t.Errorf("index (%d bytes, %d titles) ends %q", len(got), shown, lines[len(lines)-1])
	}
	if !strings.HasPrefix(lines[1], "#50 ") {
		t.Errorf("first title %q, want the newest (#50)", lines[1])
	}
}

func TestIndexCapsMultibyteTitlesInBytesAndOrdersTiesByID(t *testing.T) {
	var obs []fakeObs
	for i := 1; i <= 600; i++ {
		created := fmt.Sprintf("2026-11-29 %02d:%02d:00", 9+i/60, i%60)
		if i >= 598 {
			created = "2026-11-29 20:00:00"
		}
		obs = append(obs, fakeObs{i, "decision", strings.Repeat("é", 40), created})
	}
	srv := httptest.NewServer(fakeEngram(t, "/w/tally", "tally", obs))
	defer srv.Close()
	got, err := Server{URL: srv.URL}.Index(context.Background(), "/w/tally", 9500, 0)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(got, "\n"), "\n")
	if len(got) > 9500 || !regexp.MustCompile(`^\d+ more, use mem_search$`).MatchString(lines[len(lines)-1]) {
		t.Errorf("index is %d bytes, ends %q", len(got), lines[len(lines)-1])
	}
	if !strings.HasPrefix(lines[1], "#600 ") || !strings.HasPrefix(lines[2], "#599 ") || !strings.HasPrefix(lines[3], "#598 ") {
		t.Errorf("tied titles not in descending ID order: %q", lines[1:4])
	}
}

func TestIndexIsEmptyWithoutDecisions(t *testing.T) {
	srv := httptest.NewServer(fakeEngram(t, "/w/tally", "tally", []fakeObs{{1, "bugfix", "a fix", "2026-11-29 09:00:00"}}))
	defer srv.Close()
	if got, err := (Server{URL: srv.URL}).Index(context.Background(), "/w/tally", 9500, 0); got != "" || err != nil {
		t.Errorf("index = %q, %v; want empty", got, err)
	}
}

func TestIndexWaitsForALateServer(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	srv := &http.Server{Handler: fakeEngram(t, "/w/tally", "tally", []fakeObs{{1, "decision", "CSV only", "2026-11-29 09:00:00"}})}
	go func() {
		time.Sleep(500 * time.Millisecond)
		if l, err := net.Listen("tcp", addr); err == nil {
			srv.Serve(l)
		}
	}()
	defer srv.Close()
	got, err := Server{URL: "http://" + addr}.Index(context.Background(), "/w/tally", 9500, 2*time.Second)
	if err != nil || !strings.Contains(got, "#1 CSV only") {
		t.Errorf("index = %q, %v", got, err)
	}
}

func TestIndexFailsOpenWhenNoServerComes(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	l.Close()
	start := time.Now()
	got, err := Server{URL: "http://" + addr}.Index(context.Background(), "/w/tally", 9500, 300*time.Millisecond)
	if got != "" || err == nil || time.Since(start) < 300*time.Millisecond || time.Since(start) > 2*time.Second {
		t.Errorf("index = %q, %v after %v; want an error after about 300ms", got, err, time.Since(start))
	}
}

func TestServerFromEnv(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	if got := ServerFromEnv(env(nil)); got.URL != "http://127.0.0.1:7437" || got.Socket != "" {
		t.Errorf("default = %+v", got)
	}
	if got := ServerFromEnv(env(map[string]string{"ENGRAM_PORT": " 7512 "})); got.URL != "http://127.0.0.1:7512" {
		t.Errorf("port = %+v", got)
	}
	if got := ServerFromEnv(env(map[string]string{"ENGRAM_PORT": "x"})); got.URL != "http://127.0.0.1:7437" {
		t.Errorf("invalid port = %+v", got)
	}
	if got := ServerFromEnv(env(map[string]string{"ENGRAM_SOCKET": "/s", "ENGRAM_PORT": "7512"})); got.Socket != "/s" {
		t.Errorf("socket = %+v", got)
	}
	if got := ServerFromEnv(env(map[string]string{"ENGRAM_URL": "http://e:1", "ENGRAM_SOCKET": "/s"})); got.URL != "http://e:1" || got.Socket != "" {
		t.Errorf("url = %+v", got)
	}
}

func TestIndexOverASocket(t *testing.T) {
	dir, err := os.MkdirTemp("", "e")
	if err != nil {
		t.Fatal(err)
	}
	defer os.RemoveAll(dir)
	sock := filepath.Join(dir, "s")
	l, err := net.Listen("unix", sock)
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewUnstartedServer(fakeEngram(t, "/w/tally", "tally", []fakeObs{{1, "decision", "CSV only", "2026-11-29 09:00:00"}}))
	srv.Listener = l
	srv.Start()
	defer srv.Close()
	got, err := ServerFromEnv(func(k string) string { return map[string]string{"ENGRAM_SOCKET": sock}[k] }).Index(context.Background(), "/w/tally", 9500, 0)
	if err != nil || !strings.Contains(got, "#1 CSV only") {
		t.Errorf("index = %q, %v", got, err)
	}
}
