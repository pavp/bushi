package claude

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestTheContextCounterTellsWhatIsLeftAfterEachBatch(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("CLAUDE_CODE_AUTO_COMPACT_WINDOW", "400000")
	path := transcript(t, assistant(0, 1000, 98_900))
	batch := func(path string) string {
		t.Helper()
		got, err := runBatch(t, map[string]any{"session_id": "s1", "transcript_path": path})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	t.Setenv(counterEnv, "0")
	if got := batch(path); got != "" {
		t.Errorf("turned off: %q", got)
	}
	t.Setenv(counterEnv, "")
	want := "Context: about 267K of 367K tokens left before automatic compaction. Work continues after it, so do not stop early. For your planning only; do not mention it."
	for range 2 {
		if got := batch(path); got != want {
			t.Errorf("told %q, want %q", got, want)
		}
	}
	if got := batch(transcript(t, assistant(1, 1000, 229_000))); !strings.Contains(got, "context zone high") || strings.Contains(got, "left before") {
		t.Errorf("the batch that crosses into zone high: %q, want the zone alone", got)
	}
	if got := batch(transcript(t, `{"type":"user"}`)); got != "" {
		t.Errorf("nothing read yet: %q", got)
	}
	batch(transcript(t, assistant(1, 1000, 379_000)))
	if got := batch(transcript(t, assistant(1, 1000, 379_000))); got != "Context: about 0K of 367K tokens left before automatic compaction. Work continues after it, so do not stop early. For your planning only; do not mention it." {
		t.Errorf("past the compaction point: %q", got)
	}
}

func TestTheContextCounterReadsASubagentsOwnTranscript(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("CLAUDE_CODE_AUTO_COMPACT_WINDOW", "400000")
	parent := transcript(t, assistant(1, 1000, 299_000))
	own := filepath.Join(strings.TrimSuffix(parent, ".jsonl"), "subagents", "agent-a1.jsonl")
	if err := os.MkdirAll(filepath.Dir(own), 0o755); err != nil {
		t.Fatal(err)
	}
	line := strings.Replace(assistant(0, 1000, 25_900), `{"type"`, `{"isSidechain":true,"type"`, 1)
	if err := os.WriteFile(own, []byte(line+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	in := map[string]any{"session_id": "s1", "transcript_path": parent, "agent_type": "bushi-verifier", "agent_id": "a1"}
	t.Setenv(counterEnv, "0")
	if got, err := runBatch(t, in); got != "" || err != nil {
		t.Errorf("turned off: %q, %v", got, err)
	}
	t.Setenv(counterEnv, "")
	if got, err := runBatch(t, in); got != "Context: about 340K of 367K tokens left before automatic compaction. Work continues after it, so do not stop early. For your planning only; do not mention it." || err != nil {
		t.Errorf("subagent told %q, %v", got, err)
	}
	if got, _ := runBatch(t, map[string]any{"session_id": "s1", "transcript_path": parent}); !strings.Contains(got, "context zone high") {
		t.Errorf("the parent's zone after a subagent's batch: %q", got)
	}
}

func TestTheContextCounterCountsWhatTheBatchAdded(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("CLAUDE_CODE_AUTO_COMPACT_WINDOW", "400000")
	t.Setenv(counterEnv, "")
	call := func(id string, response any) any { return map[string]any{"tool_use_id": id, "tool_response": response} }
	entry := func(id string, tokens, output int) string {
		return fmt.Sprintf(`{"type":"assistant","message":{"content":[{"type":"tool_use","id":%q}],"usage":{"input_tokens":%d,"cache_creation_input_tokens":0,"cache_read_input_tokens":0,"output_tokens":%d}}}`, id, tokens, output)
	}
	path := transcript(t, entry("t1", 100_000, 7_000))
	image := map[string]any{"type": "image", "source": map[string]any{"data": strings.Repeat("x", 90_000)}}
	calls := []any{call("t0", strings.Repeat("ñ", 50_000)), call("t1", []any{map[string]any{"type": "text", "text": strings.Repeat("x", 25_000)}, image})}
	if got, err := runBatch(t, map[string]any{"session_id": "s1", "transcript_path": path, "tool_calls": calls}); err != nil || !strings.HasPrefix(got, "Context: about 230K") {
		t.Errorf("after 7K of reply and 75,000 characters of results: %q, %v; want 230K left", got, err)
	}

	// Claude Code may write the reply that made the calls after the hook starts.
	// The wait is long here so a slow machine cannot miss the reply.
	defer func(w time.Duration) { replyWait = w }(replyWait)
	short := replyWait
	replyWait = time.Minute
	late := time.AfterFunc(80*time.Millisecond, func() {
		f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
		if err == nil {
			_, err = f.WriteString(entry("t2", 160_000, 1_000) + "\n")
			f.Close()
		}
		if err != nil {
			t.Error(err)
		}
	})
	defer late.Stop()
	if got, err := runBatch(t, map[string]any{"session_id": "s1", "transcript_path": path, "tool_calls": []any{call("t2", "")}}); err != nil || !strings.HasPrefix(got, "Context: about 206K") {
		t.Errorf("a reply written late: %q, %v; want 206K left", got, err)
	}
	replyWait = short
	if got, err := runBatch(t, map[string]any{"session_id": "s1", "transcript_path": path, "tool_calls": []any{call("never", "")}}); err != nil || !strings.HasPrefix(got, "Context: about 206K") {
		t.Errorf("a reply that never comes: %q, %v; want the last reading", got, err)
	}
}
