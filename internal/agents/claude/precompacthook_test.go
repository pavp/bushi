package claude

import (
	"bytes"
	"encoding/json"
	"strings"
	"testing"
)

func runPreCompact(t *testing.T, in map[string]any) string {
	t.Helper()
	raw, err := json.Marshal(in)
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := PreCompact(bytes.NewReader(raw), &out); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestPreCompactNamesTheDocumentTaskAndNextStep(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/demo")
	doc := strings.Replace(hookDoc, "- [ ] T1 S1 demo: do it. Route: inline.", "- [x] T1 S1 demo: do it. Route: inline. Commit abcdef1.\n- [ ] T2 S1 second: then this. Route: inline.", 1)
	path := putDoc(t, repo, "demo", doc)
	got := runPreCompact(t, map[string]any{"cwd": repo, "session_id": "s1", "trigger": "auto"})
	for _, want := range []string{path, "T2 second", "last Log entries", "no open checkpoint"} {
		if !strings.Contains(got, want) {
			t.Errorf("output lacks %q:\n%s", want, got)
		}
	}
	if strings.Contains(got, "decision") || strings.Contains(got, "{") {
		t.Errorf("output carries a JSON or decision field:\n%s", got)
	}
}

func TestPreCompactNamesAnOpenCheckpoint(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/demo")
	putDoc(t, repo, "demo", strings.TrimRight(hookDoc, "\n")+"\n- L2 2026-11-29 checkpoint: stop after T1 so I can review\n")
	got := runPreCompact(t, map[string]any{"cwd": repo, "session_id": "s1", "trigger": "manual"})
	if !strings.Contains(got, "open checkpoint L2: stop after T1 so I can review") || !strings.Contains(got, "wait for the user's next message") || !strings.Contains(got, "T1 demo") {
		t.Errorf("output:\n%s", got)
	}
}

func TestPreCompactPrintsNothingForSubagentsOrWithoutADocument(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/demo")
	if got := runPreCompact(t, map[string]any{"cwd": repo}); got != "" {
		t.Errorf("without a document: %q", got)
	}
	putDoc(t, repo, "other", strings.Replace(hookDoc, "branch: feat/demo", "branch: feat/other", 1))
	if got := runPreCompact(t, map[string]any{"cwd": repo}); got != "" {
		t.Errorf("with another branch's document: %q", got)
	}
	putDoc(t, repo, "demo", hookDoc)
	if got := runPreCompact(t, map[string]any{"cwd": repo, "agent_type": "bushi-writer"}); got != "" {
		t.Errorf("subagent: %q", got)
	}
	if got := runPreCompact(t, map[string]any{"cwd": t.TempDir()}); got != "" {
		t.Errorf("outside a repository: %q", got)
	}
}
