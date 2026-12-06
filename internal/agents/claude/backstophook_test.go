package claude

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/zones"
)

func transcript(t *testing.T, entries ...string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "s.jsonl")
	if err := os.WriteFile(path, []byte(strings.Join(entries, "\n")+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func assistant(input, creation, read int) string {
	return fmt.Sprintf(`{"type":"assistant","message":{"usage":{"input_tokens":%d,"cache_creation_input_tokens":%d,"cache_read_input_tokens":%d,"output_tokens":9}}}`, input, creation, read)
}

func runBatch(t *testing.T, input map[string]any) (string, error) {
	t.Helper()
	raw, _ := json.Marshal(input)
	var out bytes.Buffer
	err := PostToolBatch(bytes.NewReader(raw), &out)
	if out.Len() == 0 {
		return "", err
	}
	var got hookOutput
	if derr := json.NewDecoder(&out).Decode(&got); derr != nil || got.HookSpecificOutput == nil || got.HookSpecificOutput.HookEventName != "PostToolBatch" || got.Decision != "" {
		t.Fatalf("output = %q, %v", out.String(), derr)
	}
	return got.HookSpecificOutput.AdditionalContext, err
}

func TestBackstopWarnsOncePerCrossing(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	under := transcript(t, `{"type":"user"}`, assistant(1, 1000, 100_000))
	over := transcript(t, assistant(1, 1000, 100_000), `{"type":"user"}`, assistant(2, 2000, 150_000), `{"type":"assistant","isSidechain":true,"message":{"usage":{"input_tokens":1}}}`)
	in := func(path, agent string) map[string]any {
		return map[string]any{"session_id": "s1", "transcript_path": path, "agent_type": agent}
	}
	if got, err := runBatch(t, in(under, "")); got != "" || err != nil {
		t.Errorf("under the threshold: %q, %v", got, err)
	}
	if got, _ := runBatch(t, in(over, "bushi-writer")); got != "" {
		t.Errorf("a subagent batch warned: %q", got)
	}
	got, err := runBatch(t, in(over, ""))
	if err != nil || !strings.Contains(got, "bushi dev: Context usage") || !strings.Contains(got, "152K") || !strings.Contains(got, "150K") {
		t.Errorf("crossing: %q, %v", got, err)
	}
	if got, _ := runBatch(t, in(over, "")); got != "" {
		t.Errorf("warned twice: %q", got)
	}
	runSessionStart(t, map[string]any{"session_id": "s1", "source": "compact", "cwd": t.TempDir()})
	if got, _ := runBatch(t, in(over, "")); got == "" {
		t.Error("no warning after a compaction")
	}
}

func TestBackstopReadsPastALineLongerThanTheTail(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	huge := `{"type":"user","message":{"content":"` + strings.Repeat("x", 600<<10) + `"}}`
	path := transcript(t, assistant(1, 1000, 200_000), huge, `{"type":"user"}`)
	got, err := runBatch(t, map[string]any{"session_id": "s1", "transcript_path": path})
	if err != nil || !strings.Contains(got, "201K") {
		t.Errorf("assistant entry before a 600 KiB line: %q, %v", got, err)
	}
}

func TestBackstopReportsAnUnreadableTranscript(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	line := `{"type":"user","message":{"content":"` + strings.Repeat("x", 1000) + `"}}` + "\n"
	beyond := strings.Repeat(line, maxTail/len(line)+64)
	for name, path := range map[string]string{
		"missing file":                                filepath.Join(t.TempDir(), "none.jsonl"),
		"usage in an unknown shape":                   transcript(t, `{"type":"assistant","message":{"tokens":5}}`),
		"no assistant entry in the longest tail read": transcript(t, beyond),
	} {
		if got, err := runBatch(t, map[string]any{"session_id": "s1", "transcript_path": path}); got != "" || err == nil {
			t.Errorf("%s: %q, %v; want an error for the hook log", name, got, err)
		}
	}
	if got, err := runBatch(t, map[string]any{"session_id": "s1", "transcript_path": transcript(t, `{"type":"user"}`)}); got != "" || err != nil {
		t.Errorf("a short transcript without an assistant entry yet: %q, %v", got, err)
	}
	if got, err := runBatch(t, map[string]any{"session_id": "s1", "transcript_path": transcript(t, strings.Repeat(line, 400))}); got != "" || err != nil {
		t.Errorf("a 400 KiB start-up transcript without an assistant entry yet: %q, %v", got, err)
	}
}

func TestBackstopReplaysARealSessionWithSyntheticEntriesAndACompaction(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	data, err := os.ReadFile(filepath.Join("testdata", "session-8b165e51.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "s.jsonl")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var warnings []int
	compacted := false
	for i, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		if _, err := f.WriteString(line + "\n"); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(line, `"subtype":"compact_boundary"`) {
			compacted = true
			runSessionStart(t, map[string]any{"session_id": "s1", "source": "compact", "cwd": t.TempDir()})
		}
		if strings.HasPrefix(line, `{"type":"assistant"`) && !strings.Contains(line, `"model":"<synthetic>"`) && !strings.Contains(line, `"isSidechain":true`) {
			compacted = false
		}
		u, ok, err := lastUsage(path)
		if err != nil {
			t.Fatalf("line %d: %v", i+1, err)
		}
		if ok && u.tokens == 0 {
			t.Fatalf("line %d: a 0 token reading", i+1)
		}
		if ok && compacted {
			t.Fatalf("line %d: read %d tokens from before the compact boundary", i+1, u.tokens)
		}
		got, err := runBatch(t, map[string]any{"session_id": "s1", "transcript_path": path})
		if err != nil {
			t.Fatalf("line %d: %v", i+1, err)
		}
		if strings.Contains(got, "Context usage reached") {
			warnings = append(warnings, i+1)
		}
	}
	if want := []int{867, 1398}; !slices.Equal(warnings, want) {
		t.Errorf("backstop warnings at lines %v, want one per real crossing at %v", warnings, want)
	}
}

func TestBackstopIgnoresAZeroReading(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	over := transcript(t, assistant(2, 2000, 150_000))
	zero := transcript(t, assistant(2, 2000, 150_000), `{"type":"user"}`, assistant(0, 0, 0))
	in := func(path string) map[string]any { return map[string]any{"session_id": "s1", "transcript_path": path} }
	if got, _ := runBatch(t, in(over)); got == "" {
		t.Fatal("no warning at the crossing")
	}
	if got, err := runBatch(t, in(zero)); got != "" || err != nil {
		t.Errorf("a 0 reading: %q, %v", got, err)
	}
	if got, _ := runBatch(t, in(over)); got != "" {
		t.Errorf("a 0 reading re-armed the backstop: %q", got)
	}
}

func TestZonesFollowARaisedBackstop(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	t.Setenv("CLAUDE_PROJECT_DIR", t.TempDir())
	if err := os.MkdirAll(filepath.Join(dir, "bushi"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bushi", "config.json"), []byte(`{"schema":3,"thresholds":{"contextBackstopTokensK":400}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		read int
		want zones.Zone
	}{{200_000, zones.Normal}, {300_000, zones.Elevated}, {410_000, zones.High}} {
		if _, err := runBatch(t, map[string]any{"session_id": "s1", "transcript_path": transcript(t, assistant(0, 0, tt.read))}); err != nil {
			t.Fatal(err)
		}
		if got, _ := zones.Current(dir, "s1"); got != tt.want {
			t.Errorf("%dK used with a 400K backstop: zone %s, want %s", tt.read/1000, got, tt.want)
		}
	}
}

func TestAnUnsetBackstopFollowsTheCachedAutoWindow(t *testing.T) {
	cached := `{"cachedGrowthBookFeatures": {"tengu_glimmering_blanket": {"windows": {"claude-opus-5-5": 400000}}}}`
	t.Setenv("CLAUDE_PROJECT_DIR", "")
	t.Setenv(zones.EnvWindow, "")
	for _, tt := range []struct {
		name, config string
		reads        []int
		zones        []zones.Zone
		warning      string
	}{
		{"unset backstop moves to zone high's share", "", []int{200_000, 221_000}, []zones.Zone{zones.Elevated, zones.High},
			"bushi dev: Context usage reached about 221K tokens, past the context backstop of 220K."},
		{"an explicit backstop wins", `{"schema":3,"thresholds":{"contextBackstopTokensK":400}}`, []int{200_000, 221_000}, []zones.Zone{zones.Elevated, zones.High}, ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("CLAUDE_CONFIG_DIR", dir)
			if err := os.WriteFile(filepath.Join(dir, ".claude.json"), []byte(cached), 0o644); err != nil {
				t.Fatal(err)
			}
			if tt.config != "" {
				if err := os.MkdirAll(filepath.Join(dir, "bushi"), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, "bushi", "config.json"), []byte(tt.config), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			var last string
			for i, read := range tt.reads {
				got, err := runBatch(t, map[string]any{"session_id": "s1", "transcript_path": transcript(t, assistantOn("claude-opus-5-5", read))})
				if err != nil {
					t.Fatal(err)
				}
				if z, _ := zones.Current(dir, "s1"); z != tt.zones[i] {
					t.Errorf("%dK used: zone %s, want %s", read/1000, z, tt.zones[i])
				}
				last = got
			}
			if last != tt.warning {
				t.Errorf("warning = %q, want %q", last, tt.warning)
			}
		})
	}
}

func TestUnsetBackstopFollowsAKnownWindow(t *testing.T) {
	cached := `{"cachedGrowthBookFeatures": {"tengu_glimmering_blanket": {"windows": {"claude-opus-5-5": 400000}}}}`
	t.Setenv("CLAUDE_PROJECT_DIR", "")
	for _, tt := range []struct {
		name, env, settings, global, config string
		quiet, warn                         int
		backstop                            string
	}{
		{"an env window", "1M", "", "", "", 549_000, 551_000, "550K"},
		{"a small settings window keeps the floor", "", `{"autoCompactWindow": 200000}`, "", "", 149_000, 151_000, "150K"},
		{"an assumed window keeps the floor", "", "", "", "", 149_000, 151_000, "150K"},
		{"an unreadable config counts as unset", "", "", cached, "{not json", 219_000, 221_000, "220K"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("CLAUDE_CONFIG_DIR", dir)
			t.Setenv(zones.EnvWindow, tt.env)
			for path, body := range map[string]string{"settings.json": tt.settings, ".claude.json": tt.global, filepath.Join("bushi", "config.json"): tt.config} {
				if body == "" {
					continue
				}
				if err := os.MkdirAll(filepath.Dir(filepath.Join(dir, path)), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, path), []byte(body), 0o644); err != nil {
					t.Fatal(err)
				}
			}
			batch := func(read int) string {
				got, err := runBatch(t, map[string]any{"session_id": "s1", "transcript_path": transcript(t, assistantOn("claude-opus-5-5", read))})
				if err != nil {
					t.Fatal(err)
				}
				return got
			}
			if got := batch(tt.quiet); got != "" {
				t.Errorf("%dK used: %q, want no warning", tt.quiet/1000, got)
			}
			if got := batch(tt.warn); !strings.Contains(got, "past the context backstop of "+tt.backstop+".") {
				t.Errorf("%dK used: %q, want the %s backstop", tt.warn/1000, got, tt.backstop)
			}
			if z, _ := zones.Current(dir, "s1"); z != zones.High {
				t.Errorf("zone at the backstop = %s, want high", z)
			}
		})
	}
}

func TestADerivedBackstopRearms(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	t.Setenv("CLAUDE_PROJECT_DIR", "")
	t.Setenv(zones.EnvWindow, "")
	if err := os.WriteFile(filepath.Join(dir, ".claude.json"), []byte(`{"cachedGrowthBookFeatures": {"tengu_glimmering_blanket": {"windows": {"claude-opus-5-5": 400000}}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	batch := func(read int) string {
		got, _ := runBatch(t, map[string]any{"session_id": "s1", "transcript_path": transcript(t, assistantOn("claude-opus-5-5", read))})
		return got
	}
	for i, step := range []struct {
		read int
		warn bool
	}{{221_000, true}, {100_000, false}, {221_000, true}} {
		if got := batch(step.read); (got != "") != step.warn {
			t.Errorf("step %d at %dK: %q, want warning %v", i, step.read/1000, got, step.warn)
		}
	}
	runSessionStart(t, map[string]any{"session_id": "s1", "source": "compact", "cwd": t.TempDir()})
	if got := batch(221_000); !strings.Contains(got, "backstop of 220K") {
		t.Errorf("after a compaction: %q, want the 220K warning again", got)
	}
}
