package main

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/config"
	"github.com/pavp/bushi/internal/content"
)

// sessionAnswer is what bushi answers OpenCode's plugin on hook.
func sessionAnswer(t *testing.T, hook string, in map[string]any) (answer openCodeAnswer) {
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

func TestAnOpenCodeCompactionKeepsTheTaskAndItsRules(t *testing.T) {
	repo, dir := hookRepo(t, nil)
	in := map[string]any{"sessionID": "s1", "cwd": repo, "configDir": dir}
	if a := sessionAnswer(t, "pre-compact", in); a.Text != "" {
		t.Errorf("without a task document the summary is asked for %q", a.Text)
	}
	writeFile(t, filepath.Join(repo, ".bushi", "tasks", "x.md"), strings.Replace(twoSlices, "BASE", gitIn(t, repo, "rev-parse", "--short", "main"), 1))
	if a := sessionAnswer(t, "pre-compact", in); !strings.Contains(a.Text, "when summarizing, keep: the task document") || !strings.Contains(a.Text, "x.md") {
		t.Errorf("the summary is asked for %q", a.Text)
	}
	rules, err := content.TaskDocumentRules()
	if err != nil {
		t.Fatal(err)
	}
	for _, source := range []string{"startup", "compact"} {
		in["source"] = source
		if a := sessionAnswer(t, "session-start", in); !strings.Contains(a.Context, rules) || !strings.Contains(a.Context, "Active task document") {
			t.Errorf("%s: the task or its rules are missing:\n%s", source, a.Context)
		}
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
