package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/config"
)

// sessionAnswer is what bushi answers OpenCode's plugin on hook.
func sessionAnswer(t *testing.T, hook string, in map[string]any) (answer struct{ Notice, Context string }) {
	t.Helper()
	out := hookOut(t, jsonOf(t, in), "--runtime", "opencode", hook)
	if err := json.Unmarshal([]byte(out), &answer); err != nil {
		t.Fatalf("%s answered %q: %v", hook, out, err)
	}
	return answer
}

func TestAnOpenCodeSessionStartsWithItsTask(t *testing.T) {
	repo, dir := hookRepo(t, nil)
	in := map[string]any{"sessionID": "s1", "cwd": repo, "configDir": dir, "source": "startup"}
	if a := sessionAnswer(t, "session-start", in); a.Notice != "" || a.Context != "" {
		t.Errorf("without a task document: %+v, want nothing", a)
	}
	doc := filepath.Join(repo, ".bushi", "tasks", "x.md")
	writeFile(t, doc, strings.Replace(twoSlices, "budget: 400", "budget: lots", 1))
	for _, source := range []string{"startup", "resume"} {
		in["source"] = source
		a := sessionAnswer(t, "session-start", in)
		for _, want := range []string{"Active task document for branch feat/x", "x.md", "It is invalid"} {
			if !strings.Contains(a.Context, want) {
				t.Errorf("%s: context lacks %q:\n%s", source, want, a.Context)
			}
		}
		if strings.Contains(a.Context, "memory tools") {
			t.Errorf("%s: context speaks of memory:\n%s", source, a.Context)
		}
	}
	in["parentID"], in["agent"] = "s0", "general"
	if a := sessionAnswer(t, "session-start", in); a.Context != "" {
		t.Errorf("a subagent got %q", a.Context)
	}
}

func TestAnOpenCodeSessionStartWarnsOfABrokenConfig(t *testing.T) {
	repo, dir := hookRepo(t, nil)
	writeFile(t, config.Path(dir), "{")
	a := sessionAnswer(t, "session-start", map[string]any{"sessionID": "s1", "cwd": repo, "configDir": dir, "source": "startup"})
	if !strings.Contains(a.Notice, "using the default limits") {
		t.Errorf("notice %q does not name the broken config", a.Notice)
	}
}
