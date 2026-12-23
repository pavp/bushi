package claude

import (
	"os"
	"testing"
)

func TestAPromptWithoutACwdNeverTouchesThePlanState(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", "si, stacked")
	file, _ := planGateFile(repo)
	before, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(repo)
	for _, tool := range []string{"prompt", "skip"} {
		prompt := "hi"
		if tool == "skip" {
			prompt = skipWords
		}
		runPrompt(t, map[string]any{"session_id": "s1", "prompt": prompt})
	}
	if after, _ := os.ReadFile(file); string(after) != string(before) {
		t.Errorf("a prompt without a cwd changed plan-gate.json:\n%s\n---\n%s", before, after)
	}
	if _, ok := planGateFile(""); ok {
		t.Error("planGateFile resolved a state file without a directory")
	}
}

func TestPackageTestsRunOutsideAnyRepository(t *testing.T) {
	if root, err := gitOutput("", "rev-parse", "--show-toplevel"); err == nil {
		t.Errorf("the tests run inside the repository %s, so a hook without a cwd reaches its state", root)
	}
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return b
}
