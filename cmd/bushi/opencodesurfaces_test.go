package main

import (
	"path/filepath"
	"strings"
	"testing"
)

// promptWriter gives a writer's session the prompt its parent sends it.
func promptWriter(t *testing.T, dir, repo, prompt string) {
	t.Helper()
	in := map[string]any{"sessionID": "s2", "parentID": "s1", "agent": "bushi-writer", "cwd": repo, "configDir": dir, "prompt": prompt}
	if got := sessionAnswer(t, "subagent-start", in); got != (openCodeAnswer{}) {
		t.Errorf("a writer's prompt is answered with %+v", got)
	}
}

func TestAnOpenCodeWriterStaysInItsEditSurfaces(t *testing.T) {
	repo, dir := hookRepo(t, nil)
	check := func(when string, open map[string]bool) {
		t.Helper()
		for path, runs := range open {
			patch := map[string]any{"patchText": "*** Begin Patch\n*** Update File: " + path + "\n@@\n-a\n+b\n*** End Patch"}
			for _, input := range []map[string]any{{"path": path}, {"path": filepath.Join(repo, path)}, patch} {
				got := openCodeEdit(t, dir, repo, input, true)
				if got.Deny == runs || !runs && !strings.Contains(got.Reason, path+" is outside this writer's ## Edit surfaces") {
					t.Errorf("%s, %v: got %+v, want it to run: %v", when, input, got, runs)
				}
			}
		}
	}
	check("before its prompt is known", map[string]bool{"a.txt": true, "b.txt": true})
	promptWriter(t, dir, repo, "You are a subagent spawned by another session.\nBuild T1.\n\n## Edit surfaces\n\n- `a.txt`\n\n## Verification\n\n- `b.txt`\n")
	check("after its launch", map[string]bool{"a.txt": true, "b.txt": false})
	promptWriter(t, dir, repo, "Go on with b.txt.")
	check("after a message without surfaces", map[string]bool{"a.txt": true, "b.txt": false})
	promptWriter(t, dir, repo, "Granted.\n\n## Edit surfaces\n\n- `b.txt`\n")
	check("after new surfaces", map[string]bool{"a.txt": false, "b.txt": true})
	if got := openCodeEdit(t, dir, repo, map[string]any{"path": "a.txt"}, false); got.Deny {
		t.Errorf("the main session is held to its writer's surfaces: %+v", got)
	}
}
