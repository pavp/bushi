package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// openOpenCode opens the session whose later work its turns answer for.
func openOpenCode(t *testing.T) (repo, dir string) {
	t.Helper()
	repo, dir = hookRepo(t, nil)
	sessionAnswer(t, "session-start", map[string]any{"sessionID": "s1", "cwd": repo, "configDir": dir, "source": "startup"})
	return repo, dir
}

func stopOpenCode(t *testing.T, dir, repo, reply string, change map[string]any) openCodeAnswer {
	t.Helper()
	in := map[string]any{"sessionID": "s1", "cwd": repo, "configDir": dir, "lastMessage": reply}
	for k, v := range change {
		in[k] = v
	}
	return sessionAnswer(t, "stop", in)
}

func TestAnOpenCodeTurnWithUndeclaredRiskIsHeldOnce(t *testing.T) {
	repo, dir := openOpenCode(t)
	path := filepath.Join(repo, "internal", "auth", "a.go")
	writeFile(t, path, "package auth\n")
	afterOpenCodeEdit(t, dir, repo, map[string]any{"path": path})
	for _, c := range []struct {
		name, reply string
		change      map[string]any
		held        bool
	}{
		{"a subagent", "done", map[string]any{"sessionID": "s2", "parentID": "s1", "agent": "general"}, false},
		{"a turn already sent back", "done", map[string]any{"stopActive": true}, false},
		{"no declaration", "done", nil, true},
		{"the same work again", "done", nil, false},
	} {
		got := stopOpenCode(t, dir, repo, c.reply, c.change)
		if got.Block != c.held || c.held && !strings.Contains(got.Reason, "high-risk items the Risk line omits") {
			t.Errorf("%s: %+v, want held %v", c.name, got, c.held)
		}
	}
}

func TestAnOpenCodeTurnThatDeclaresItsRiskEnds(t *testing.T) {
	repo, dir := openOpenCode(t)
	path := filepath.Join(repo, "internal", "auth", "a.go")
	writeFile(t, path, "package auth\n")
	afterOpenCodeEdit(t, dir, repo, map[string]any{"path": path})
	if got := stopOpenCode(t, dir, repo, "done\n\nRisk: security [R2] (tokens)", nil); got != (openCodeAnswer{}) {
		t.Errorf("got %+v, want silence", got)
	}
}

func TestAnOpenCodeTurnIsNotAskedForAVerifier(t *testing.T) {
	repo, dir := openOpenCode(t)
	for _, name := range []string{"a", "b", "c"} {
		commitOnOpenCode(t, dir, repo, filepath.Join("internal", "auth", name+".go"), false)
	}
	const reply = "done\n\nRisk: security [R2] (tokens)"
	if got := stopOpenCode(t, dir, repo, reply, nil); got.Block {
		t.Errorf("held: %+v", got)
	}
	// Claude Code keeps what a session did under its own directory, so its session is OpenCode's here.
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	if out := hookOut(t, jsonOf(t, map[string]any{"session_id": "s1", "cwd": repo, "last_assistant_message": reply}), "stop"); !strings.Contains(out, "launch a bushi-verifier") {
		t.Errorf("Claude Code no longer asks for one: %q", out)
	}
}

func TestAnOpenCodeTurnTellsTheUserTheZoneItReached(t *testing.T) {
	repo, dir := openOpenCode(t)
	got := stopOpenCode(t, dir, repo, "done", map[string]any{"usage": map[string]int{"tokens": 50_000, "limit": 100_000}})
	if got.Block || !strings.Contains(got.Notice, "context zone high") {
		t.Errorf("got %+v", got)
	}
}
