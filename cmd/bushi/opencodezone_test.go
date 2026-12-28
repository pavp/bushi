package main

import (
	"strings"
	"testing"
)

func TestAnOpenCodeSessionIsToldItsContextZoneOnce(t *testing.T) {
	repo, dir := hookRepo(t, nil)
	session := "s1"
	zone := func(tokens, limit int) string {
		t.Helper()
		a := sessionAnswer(t, "post-tool-batch", map[string]any{"sessionID": session, "cwd": repo, "configDir": dir, "usage": map[string]int{"tokens": tokens, "limit": limit}})
		if a.Notice != a.Context {
			t.Errorf("%d tokens: the user is told %q and the agent %q", tokens, a.Notice, a.Context)
		}
		return a.Context
	}
	for _, c := range []struct {
		name          string
		tokens, limit int
		want          string
	}{
		{"nothing used yet", 0, 100_000, ""},
		{"normal", 10_000, 100_000, ""},
		{"high", 50_000, 100_000, "context zone high: usage reached about 50K tokens of a 84K-token auto-compact window"},
		{"still high", 52_000, 100_000, ""},
		{"critical", 70_000, 100_000, "context zone critical"},
	} {
		if got := zone(c.tokens, c.limit); !strings.Contains(got, c.want) || c.want == "" && got != "" {
			t.Errorf("%s: told %q, want %q", c.name, got, c.want)
		}
	}
	sessionAnswer(t, "session-start", map[string]any{"sessionID": "s1", "cwd": repo, "configDir": dir, "source": "compact"})
	if got := zone(50_000, 100_000); !strings.Contains(got, "zone high") {
		t.Errorf("after a compaction: told %q, want zone high again", got)
	}
	session = "s2"
	if got := zone(160_000, 0); !strings.Contains(got, "zone high: usage reached about 160K tokens of a 967K-token") {
		t.Errorf("a model without a known limit: told %q", got)
	}
}

func TestTheContextCounterReachesOpenCodeSessionsAndSubagents(t *testing.T) {
	repo, dir := hookRepo(t, nil)
	tell := func(parent string, tokens int) (string, string) {
		t.Helper()
		event := map[string]any{"sessionID": "s1", "cwd": repo, "configDir": dir, "usage": map[string]int{"tokens": tokens, "limit": 100_000}}
		if parent != "" {
			event["sessionID"], event["parentID"], event["agent"] = "child", parent, "bushi-writer"
		}
		a := sessionAnswer(t, "post-tool-batch", event)
		return a.Context, a.Notice
	}
	if got, _ := tell("s1", 10_000); got != "" {
		t.Errorf("off by default: %q", got)
	}
	t.Setenv("BUSHI_CONTEXT_COUNTER", "1")
	for parent, want := range map[string]string{"": "Context: about 74K tokens left before compaction. For your planning only; do not mention it.", "s1": "Context: about 14K tokens left before compaction. For your planning only; do not mention it."} {
		tokens := 10_000
		if parent != "" {
			tokens = 70_000
		}
		if got, notice := tell(parent, tokens); got != want || notice != "" {
			t.Errorf("parent %q: agent told %q, user %q; want %q and nothing", parent, got, notice, want)
		}
	}
	if got, _ := tell("", 50_000); !strings.Contains(got, "context zone high") {
		t.Errorf("a subagent's use changed its parent's zone: %q", got)
	}
}
