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
	"slices"
	"strconv"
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
		if r.URL.Query().Get("project") != project {
			json.NewEncoder(w).Encode([]fakeObs{{ID: 99, Type: "decision", Title: "other project", Created: "2026-11-30 12:00:00"}})
			return
		}
		limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
		json.NewEncoder(w).Encode(obs[:min(limit, len(obs))])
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

func TestIndexSeesDecisionsOlderThan500Observations(t *testing.T) {
	var obs []fakeObs
	for i := 1; i <= 50; i++ {
		obs = append(obs, fakeObs{i, "decision", fmt.Sprintf("old decision %d", i), fmt.Sprintf("2026-11-01 09:%02d:00", i)})
	}
	for i := 51; i <= 650; i++ {
		obs = append(obs, fakeObs{i, "bugfix", "a fix", fmt.Sprintf("2026-11-29 %02d:%02d:00", 9+i/60, i%60)})
	}
	slices.Reverse(obs)
	srv := httptest.NewServer(fakeEngram(t, "/w/tally", "tally", obs))
	defer srv.Close()
	got, err := Server{URL: srv.URL}.Index(context.Background(), "/w/tally", 9500, 0)
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(got, "old decision"); n != 50 || strings.Contains(got, "more, use mem_search") {
		t.Errorf("index lists %d of 50 old decisions:\n%s", n, got)
	}
}

func TestIndexSaysAtLeastWhenTheFetchIsFull(t *testing.T) {
	var obs []fakeObs
	for i := fetchLimit; i >= 1; i-- {
		obs = append(obs, fakeObs{i, "decision", "a decision title of some length", "2026-11-29 09:00:00"})
	}
	srv := httptest.NewServer(fakeEngram(t, "/w/tally", "tally", obs))
	defer srv.Close()
	got, err := Server{URL: srv.URL}.Index(context.Background(), "/w/tally", 9500, 0)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(got, "\n"), "\n")
	if !regexp.MustCompile(`^at least \d+ more, use mem_search$`).MatchString(lines[len(lines)-1]) {
		t.Errorf("last line %q, want an at-least overflow line", lines[len(lines)-1])
	}
}

func TestIndexListsAllOldDecisionsUnderManyNewerObservations(t *testing.T) {
	var obs []fakeObs
	for i := 1; i <= 450; i++ {
		typ := "decision"
		if i%3 == 0 {
			typ = "architecture"
		}
		obs = append(obs, fakeObs{i, typ, fmt.Sprintf("old title %d of a decision", i), fmt.Sprintf("2026-11-01 %02d:%02d:00", 9+i/60, i%60)})
	}
	for i := 451; i <= 1050; i++ {
		obs = append(obs, fakeObs{i, "bugfix", "a fix", fmt.Sprintf("2026-11-29 %02d:%02d:00", i/60, i%60)})
	}
	slices.Reverse(obs)
	srv := httptest.NewServer(fakeEngram(t, "/w/tally", "tally", obs))
	defer srv.Close()
	got, err := Server{URL: srv.URL}.Index(context.Background(), "/w/tally", 9500, 0)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(got, "\n"), "\n")
	if len(lines) < 2 || !strings.HasPrefix(lines[1], "#450 ") {
		t.Fatalf("index does not start with the newest old title (#450):\n%s", got)
	}
	last := lines[len(lines)-1]
	m := regexp.MustCompile(`^(\d+) more, use mem_search$`).FindStringSubmatch(last)
	if m == nil {
		t.Fatalf("last line %q, want an overflow line without at least", last)
	}
	more, _ := strconv.Atoi(m[1])
	if listed := strings.Count(got, "old title "); listed+more != 450 {
		t.Errorf("%d old titles listed plus %d more = %d, want 450", listed, more, listed+more)
	}
}

func TestIndexAtLeastCountIsFetchedMinusShown(t *testing.T) {
	var obs []fakeObs
	for i := fetchLimit + 5; i >= 1; i-- {
		obs = append(obs, fakeObs{i, "decision", "a decision title of some length", "2026-11-29 09:00:00"})
	}
	srv := httptest.NewServer(fakeEngram(t, "/w/tally", "tally", obs))
	defer srv.Close()
	got, err := Server{URL: srv.URL}.Index(context.Background(), "/w/tally", 9500, 0)
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(got, "\n"), "\n")
	shown := 0
	for _, l := range lines {
		if strings.HasPrefix(l, "#") {
			shown++
		}
	}
	if want := fmt.Sprintf("at least %d more, use mem_search", fetchLimit-shown); lines[len(lines)-1] != want {
		t.Errorf("last line %q, want %q", lines[len(lines)-1], want)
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

// Engram 3.8 binds its port first and answers 503 "starting" until its store opens.
func TestIndexWaitsForAStartingServer(t *testing.T) {
	ready := time.Now().Add(500 * time.Millisecond)
	engram := fakeEngram(t, "/w/tally", "tally", []fakeObs{{1, "decision", "CSV only", "2026-11-29 09:00:00"}})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if time.Now().Before(ready) {
			w.WriteHeader(http.StatusServiceUnavailable)
			w.Write([]byte(`{"status":"starting"}`))
			return
		}
		engram.ServeHTTP(w, r)
	}))
	defer srv.Close()
	got, err := Server{URL: srv.URL}.Index(context.Background(), "/w/tally", 9500, 2*time.Second)
	if err != nil || !strings.Contains(got, "#1 CSV only") {
		t.Errorf("index = %q, %v", got, err)
	}
}

func TestIndexFailsOpenWhenTheServerNeverFinishesStarting(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	start := time.Now()
	got, err := Server{URL: srv.URL}.Index(context.Background(), "/w/tally", 9500, 300*time.Millisecond)
	if got != "" || err == nil || time.Since(start) < 300*time.Millisecond || time.Since(start) > 2*time.Second {
		t.Errorf("index = %q, %v after %v; want an error after about 300ms", got, err, time.Since(start))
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

func TestIndexGivesAHungServerOnlyTheResponseBudget(t *testing.T) {
	saved := responseBudget
	t.Cleanup(func() { responseBudget = saved })
	responseBudget = 100 * time.Millisecond
	for _, hangOn := range []string{"/project/current", "/observations"} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == hangOn {
				<-r.Context().Done()
				return
			}
			json.NewEncoder(w).Encode(map[string]string{"project": "tally"})
		}))
		start := time.Now()
		got, err := Server{URL: srv.URL}.Index(context.Background(), "/w/tally", 9500, 2*time.Second)
		if elapsed := time.Since(start); got != "" || err == nil || elapsed > time.Second {
			t.Errorf("hung %s: index %q, %v after %v; want an error within 1s", hangOn, got, err, elapsed)
		}
		srv.Close()
	}
}
