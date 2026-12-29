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
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/pavp/bushi/internal/taskdoc"
	"github.com/pavp/bushi/internal/testgit"
)

// startConfigDir is the config directory the test process started with: the developer's real one.
var startConfigDir string

// TestMain keeps the package's SessionStart tests off any Engram server running on this machine, and
// every hook a test runs without its own config directory off the real denial ledger and state.
func TestMain(m *testing.M) {
	testgit.PreferReal()
	// Most tests check what a rule finds, which its refusal shows best; withDefaultLevels brings the notices back.
	noticeByDefault, offByDefault = nil, testsOff
	startConfigDir, _ = configDir()
	config, err := os.MkdirTemp("", "bushi-claude-config-")
	if err != nil {
		panic(err)
	}
	os.Setenv("CLAUDE_CONFIG_DIR", config)
	// Fixtures commit as t@e; the hooks compare authors with user.email, so it must not be the developer's.
	// Every git commit would otherwise start a detached auto maintenance run; tests that need gc run it.
	gitConfig := filepath.Join(config, "gitconfig")
	if err := os.WriteFile(gitConfig, []byte("[user]\n\temail = t@e\n\tname = t\n[maintenance]\n\tauto = false\n[gc]\n\tauto = 0\n"), 0o644); err != nil {
		panic(err)
	}
	os.Setenv("GIT_CONFIG_GLOBAL", gitConfig)
	// A hook given no cwd must never find this checkout's state through the package directory, and a test's
	// temporary repository must never resolve into one enclosing the temp dir, as under a TMPDIR inside a
	// checkout, whose state the hooks would then write.
	ceilings := []string{os.TempDir()}
	if wd, err := os.Getwd(); err == nil {
		ceilings = append(ceilings, filepath.Dir(wd))
	}
	os.Setenv("GIT_CEILING_DIRECTORIES", strings.Join(ceilings, string(os.PathListSeparator)))
	if probe, err := os.MkdirTemp("", "bushi-ceiling-"); err == nil {
		out, err := exec.Command("git", "-C", probe, "rev-parse", "--show-toplevel").CombinedOutput()
		os.RemoveAll(probe)
		if err == nil {
			panic("the temp dir " + probe + " resolves into the repository " + strings.TrimSpace(string(out)))
		}
	}
	engramIndex = func(string, int, time.Duration) string { return "" }
	// A loaded machine must not spend the budget before a hook asks origin.
	hookBudget = time.Minute
	taskdoc.RemoteDefaultBranch = func(repo string, _ time.Duration) (string, error) { return taskdoc.DefaultBranch(repo), nil }
	askPRHead = prHead
	prHead = func(string, string, string) (string, error) { return "", errors.New("tests do not reach GitHub") }
	code := m.Run()
	os.RemoveAll(config)
	if templateRepo.dir != "" && filepath.Dir(templateRepo.dir) != os.Getenv("BUSHI_TEST_SHARED") {
		os.RemoveAll(templateRepo.dir)
	}
	os.Exit(code)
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
