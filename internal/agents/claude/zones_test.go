package claude

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/zones"
)

func assistantOn(model string, tokens int) string {
	return fmt.Sprintf(`{"type":"assistant","message":{"model":%q,"usage":{"input_tokens":1,"cache_creation_input_tokens":0,"cache_read_input_tokens":%d}}}`, model, tokens-1)
}

func zoneLog(t *testing.T, dir string) []zones.Observation {
	t.Helper()
	data, err := os.ReadFile(zones.LogPath(dir))
	if os.IsNotExist(err) {
		return nil
	}
	if err != nil {
		t.Fatal(err)
	}
	var out []zones.Observation
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		var o zones.Observation
		if err := json.Unmarshal([]byte(line), &o); err != nil {
			t.Fatalf("zone log line %q: %v", line, err)
		}
		out = append(out, o)
	}
	return out
}

func TestPostToolBatchRecordsZoneChangesAndDeliversHighAtOnce(t *testing.T) {
	t.Setenv(counterEnv, "0")
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	t.Setenv("CLAUDE_PROJECT_DIR", "")
	t.Setenv(zones.EnvWindow, "")
	in := func(tokens int, agent string) map[string]any {
		return map[string]any{"session_id": "s1", "transcript_path": transcript(t, assistantOn("claude-opus-5-5", tokens)), "agent_type": agent}
	}
	for _, tokens := range []int{50_000, 60_000, 110_000} {
		if got, err := runBatch(t, in(tokens, "")); got != "" || err != nil {
			t.Fatalf("%d tokens: %q, %v", tokens, got, err)
		}
	}
	got, err := runBatch(t, in(152_000, ""))
	want := "bushi dev: context zone high: usage reached about 152K tokens of a 967K-token auto-compact window."
	if err != nil || got != want {
		t.Errorf("zone high at the change: %q, %v; want %q", got, err, want)
	}
	if _, err := runBatch(t, in(160_000, "bushi-writer")); err != nil {
		t.Fatal(err)
	}
	log := zoneLog(t, dir)
	var changes []zones.Zone
	for _, o := range log {
		if o.Changed {
			changes = append(changes, o.Zone)
		}
	}
	if len(log) != 4 || fmt.Sprint(changes) != "[normal elevated high]" || log[3].Used != 152_000 || log[3].Window.Tokens != 967_000 {
		t.Errorf("zone log = %+v; want 4 main-thread observations, changes [normal elevated high]", log)
	}
	if z, ok := zones.Current(dir, "s1"); !ok || z != zones.High {
		t.Errorf("recorded zone = %s, %v; want high", z, ok)
	}
}

func TestPostToolBatchResolvesAutoFromClaudeCodesCachedWindow(t *testing.T) {
	writeFile := func(path, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	cached := `{"cachedGrowthBookFeatures": {"tengu_glimmering_blanket": {"windows": {"claude-opus-5-5": 400000}}}}`
	auto := `{"modelSettings": {"claude-opus-5-5": {"autoCompactWindow": "auto"}}}`
	batch := func(dir string) zones.Observation {
		t.Helper()
		if _, err := runBatch(t, map[string]any{"session_id": "s1", "transcript_path": transcript(t, assistantOn("claude-opus-5-5[1m]", 230_000))}); err != nil {
			t.Fatal(err)
		}
		log := zoneLog(t, dir)
		if len(log) == 0 {
			t.Fatal("no zone recorded")
		}
		return log[len(log)-1]
	}
	t.Setenv("CLAUDE_PROJECT_DIR", "")
	t.Setenv(zones.EnvWindow, "")

	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	writeFile(filepath.Join(dir, "settings.json"), auto)
	writeFile(filepath.Join(dir, ".claude.json"), cached)
	if o := batch(dir); o.Window.Tokens != 400_000 || o.Zone != zones.High || !strings.Contains(o.Window.Source, filepath.Join(dir, ".claude.json")) {
		t.Errorf(".claude.json inside CLAUDE_CONFIG_DIR: %+v", o)
	}

	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	writeFile(filepath.Join(home, ".claude", "settings.json"), auto)
	writeFile(filepath.Join(home, ".claude.json"), cached)
	if o := batch(filepath.Join(home, ".claude")); o.Window.Tokens != 400_000 || !strings.Contains(o.Window.Source, filepath.Join(home, ".claude.json")) {
		t.Errorf(".claude.json in the home directory: %+v", o)
	}
}

func TestPostToolBatchReadsTheWindowWithoutWritingIt(t *testing.T) {
	dir, project := t.TempDir(), t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	user := filepath.Join(dir, "settings.json")
	userBody := `{"autoCompactWindow": 900000, "modelSettings": {"claude-opus-5-5": {"autoCompactWindow": 200000}}}`
	local := filepath.Join(project, ".claude", "settings.local.json")
	for path, body := range map[string]string{user: userBody, local: `{"autoCompactWindow": 400000}`} {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	batch := func(cwd, model string) zones.Observation {
		t.Helper()
		if _, err := runBatch(t, map[string]any{"session_id": "s1", "cwd": cwd, "transcript_path": transcript(t, assistantOn(model, 120_000))}); err != nil {
			t.Fatal(err)
		}
		log := zoneLog(t, dir)
		return log[len(log)-1]
	}
	t.Setenv("CLAUDE_PROJECT_DIR", "")
	t.Setenv(zones.EnvWindow, "300k")
	if o := batch(project, "claude-opus-5-5"); o.Window.Tokens != 300_000 || o.Zone != zones.Elevated {
		t.Errorf("env: %+v", o)
	}
	t.Setenv(zones.EnvWindow, "")
	if o := batch(project, "claude-opus-5-5"); o.Window.Tokens != 400_000 || o.Zone != zones.Normal || !strings.Contains(o.Window.Source, local) {
		t.Errorf("project local top-level key over a user modelSettings entry: %+v", o)
	}
	elsewhere := t.TempDir()
	if o := batch(elsewhere, "claude-opus-5-5"); o.Window.Tokens != 200_000 || o.Zone != zones.High {
		t.Errorf("user modelSettings entry where the project sets nothing: %+v", o)
	}
	t.Setenv("CLAUDE_PROJECT_DIR", project)
	if o := batch(elsewhere, "claude-opus-5-5"); o.Window.Tokens != 400_000 || !strings.Contains(o.Window.Source, local) {
		t.Errorf("project settings from CLAUDE_PROJECT_DIR over the hook cwd: %+v", o)
	}
	if data, _ := os.ReadFile(user); string(data) != userBody {
		t.Errorf("user settings changed to %s", data)
	}
}
