package claude

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// TestMain keeps the package's SessionStart tests off any Engram server running on this machine.
func TestMain(m *testing.M) {
	preferRealGit()
	engramIndex = func(string, int, time.Duration) string { return "" }
	prHead = func(string, string, string) (string, error) { return "", errors.New("tests do not reach GitHub") }
	os.Exit(m.Run())
}

// preferRealGit puts the active developer directory's git first on PATH on macOS. /usr/bin/git is an
// xcrun shim that resolves the developer directory on every call, which doubles the cost of each of
// the thousands of git processes these tests spawn.
func preferRealGit() {
	if runtime.GOOS != "darwin" {
		return
	}
	out, err := exec.Command("xcrun", "-f", "git").Output()
	if err != nil {
		return
	}
	os.Setenv("PATH", filepath.Dir(strings.TrimSpace(string(out)))+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func TestSessionStartAppendsTheEngramIndexOnEverySource(t *testing.T) {
	saved := engramIndex
	t.Cleanup(func() { engramIndex = saved })
	engramIndex = defaultEngramIndex
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/demo")
	path := putDoc(t, repo, "demo", hookDoc)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /project/current", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode(map[string]string{"project": "demo"})
	})
	mux.HandleFunc("GET /observations", func(w http.ResponseWriter, r *http.Request) {
		json.NewEncoder(w).Encode([]map[string]any{{"id": 7, "type": "decision", "title": "CSV only", "created_at": "2026-11-29 09:00:00"}})
	})
	srv := httptest.NewServer(mux)
	defer srv.Close()
	t.Setenv("ENGRAM_URL", srv.URL)
	for _, source := range []string{"startup", "resume", "clear", "compact"} {
		got := runSessionStart(t, map[string]any{"cwd": repo, "source": source, "session_id": "s1"})
		task, index := strings.Index(got, path), strings.Index(got, "Engram index for project demo")
		if task < 0 || index < task || !strings.Contains(got, "#7 CSV only") {
			t.Errorf("%s: context = %q", source, got)
		}
	}
	if got := runSessionStart(t, map[string]any{"cwd": repo, "source": "startup", "agent_type": "bushi-writer"}); got != "" {
		t.Errorf("agent context = %q, want none", got)
	}
}

func TestSessionStartSkipsTheEngramIndexWhenEngramIsOptedOut(t *testing.T) {
	saved := engramIndex
	t.Cleanup(func() { engramIndex = saved })
	engramIndex = defaultEngramIndex
	config := withBushiConfig(t)
	if err := os.MkdirAll(filepath.Join(config, "bushi"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(config, "bushi", "config.json"), []byte(`{"schema": 1, "optOuts": ["engram"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	repo := repoOnBranch(t, "feat/demo")
	putDoc(t, repo, "demo", hookDoc)
	var requests atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests.Add(1)
		json.NewEncoder(w).Encode(map[string]string{"project": "demo"})
	}))
	defer srv.Close()
	t.Setenv("ENGRAM_URL", srv.URL)
	got := runSessionStart(t, map[string]any{"cwd": repo, "source": "startup"})
	if strings.Contains(got, "Engram index") || requests.Load() != 0 {
		t.Errorf("opted out: %d requests, context = %q", requests.Load(), got)
	}
}

func TestSessionStartOptedOutDoesNotWaitForAMissingEngram(t *testing.T) {
	saved := engramIndex
	t.Cleanup(func() { engramIndex = saved })
	engramIndex = defaultEngramIndex
	config := withBushiConfig(t)
	if err := os.MkdirAll(filepath.Join(config, "bushi"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(config, "bushi", "config.json"), []byte(`{"schema": 1, "optOuts": ["engram"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("ENGRAM_URL", "http://"+l.Addr().String())
	l.Close()
	repo := repoOnBranch(t, "feat/demo")
	putDoc(t, repo, "demo", hookDoc)
	start := time.Now()
	got := runSessionStart(t, map[string]any{"cwd": repo, "source": "startup"})
	if elapsed := time.Since(start); elapsed > time.Second || strings.Contains(got, "Engram index") {
		t.Errorf("opted out, no server: took %v, context = %q", elapsed, got)
	}
}

func TestSessionStartGivesTheIndexWhatTheAnnouncementLeaves(t *testing.T) {
	saved := engramIndex
	t.Cleanup(func() { engramIndex = saved })
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/demo")
	putDoc(t, repo, "demo", hookDoc)
	var gotMax int
	engramIndex = func(_ string, max int, _ time.Duration) string { gotMax = max; return "" }
	got := runSessionStart(t, map[string]any{"cwd": repo, "source": "startup"})
	if got == "" || gotMax != fieldLimit-len(got) {
		t.Errorf("index budget %d, want %d - %d", gotMax, fieldLimit, len(got))
	}
}

func TestDefaultEngramIndexGivesUpOnAHungServer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	defer srv.Close()
	t.Setenv("ENGRAM_URL", srv.URL)
	start := time.Now()
	got := defaultEngramIndex(t.TempDir(), 9000, 2*time.Second)
	if elapsed := time.Since(start); got != "" || elapsed > 2*time.Second {
		t.Errorf("hung server: index %q after %v, want none within 2s", got, elapsed)
	}
}

func TestSessionStartWaitsForEngramOnlyWhereItsHookStartsIt(t *testing.T) {
	saved := engramIndex
	t.Cleanup(func() { engramIndex = saved })
	var gotWait time.Duration
	engramIndex = func(_ string, _ int, wait time.Duration) string { gotWait = wait; return "" }
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/demo")
	putDoc(t, repo, "demo", hookDoc)
	for source, want := range map[string]time.Duration{"startup": 2 * time.Second, "resume": 2 * time.Second, "clear": 2 * time.Second, "fork": 2 * time.Second, "compact": 0} {
		gotWait = -1
		runSessionStart(t, map[string]any{"cwd": repo, "source": source, "session_id": "s1"})
		if gotWait != want {
			t.Errorf("%s: wait %v, want %v", source, gotWait, want)
		}
	}
}

func TestSessionStartNamesTheInstanceWithTheEngramIndexWithoutATaskDocument(t *testing.T) {
	saved := engramIndex
	t.Cleanup(func() { engramIndex = saved })
	engramIndex = func(string, int, time.Duration) string { return "Engram index for project demo:\n#7 CSV only\n" }
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/demo")
	got := runSessionStart(t, map[string]any{"cwd": repo, "source": "startup", "session_id": "s1"})
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); !strings.Contains(got, "#7 CSV only") || !strings.Contains(got, filepath.Base(dir)+"; recent prompts that memory tools show may belong to another instance") {
		t.Errorf("context = %q", got)
	}
}
