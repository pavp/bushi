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

func TestAnOpenCodeAgentIsToldWhatIsLeftOfItsContextWithoutChangingTheZone(t *testing.T) {
	repo, dir := hookRepo(t, nil)
	tell := func(hook, parent string, tokens int) (string, string) {
		t.Helper()
		event := map[string]any{"sessionID": "s1", "cwd": repo, "configDir": dir, "agent": "build", "usage": map[string]int{"tokens": tokens, "limit": 100_000}, "added": 5_000}
		if parent != "" {
			event["sessionID"], event["parentID"], event["agent"] = "child", parent, "bushi-writer"
		}
		a := sessionAnswer(t, hook, event)
		return a.Context, a.Notice
	}
	const rest = "K of 84K tokens left before automatic compaction. Work continues after it, so do not stop early. For your planning only; do not mention it."
	for _, c := range []struct {
		parent string
		tokens int
		want   string
	}{{"", 10_000, "Context: about 72" + rest}, {"s1", 70_000, "Context: about 12" + rest}, {"", 90_000, "Context: about 0" + rest}, {"", 0, ""}} {
		if got, notice := tell("context-left", c.parent, c.tokens); got != c.want || notice != "" {
			t.Errorf("%d tokens, parent %q: agent told %q, user %q; want %q and nothing", c.tokens, c.parent, got, notice, c.want)
		}
	}
	if got, _ := tell("post-tool-batch", "", 10_000); got != "" {
		t.Errorf("the zone's step carries %q too", got)
	}
	if got, _ := tell("post-tool-batch", "", 50_000); !strings.Contains(got, "context zone high") {
		t.Errorf("the zone after the counts: %q", got)
	}
}
