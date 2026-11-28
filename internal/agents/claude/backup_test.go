package claude

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestValidWritesKeepACopyAndAMissingDocumentIsReported(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/demo")
	path := putDoc(t, repo, "demo", hookDoc)
	copyPath := filepath.Join(repo, ".git", "bushi", "tasks", "demo.md")
	broken := putDoc(t, repo, "broken", strings.NewReplacer("task: demo", "task: broken", "branch: feat/demo", "branch: feat/broken", " Route: inline.", "").Replace(hookDoc))
	runPostToolUse(t, map[string]any{"cwd": repo, "tool_name": "Write", "tool_input": map[string]any{"file_path": broken}})
	if _, err := os.Stat(filepath.Join(repo, ".git", "bushi", "tasks", "broken.md")); !os.IsNotExist(err) {
		t.Errorf("an invalid document was copied: %v", err)
	}
	runPostToolUse(t, map[string]any{"cwd": repo, "tool_name": "Write", "tool_input": map[string]any{"file_path": path}})
	if got, err := os.ReadFile(copyPath); err != nil || string(got) != hookDoc {
		t.Fatalf("no copy of the valid document: %v", err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	got := runSessionStart(t, map[string]any{"cwd": repo, "source": "startup", "session_id": "s1"})
	for _, want := range []string{"missing", "cp .git/bushi/tasks/demo.md .bushi/tasks/demo.md", "mkdir -p .bushi/tasks"} {
		if !strings.Contains(got, want) {
			t.Errorf("announcement lacks %q: %q", want, got)
		}
	}
}
