package claude

import (
	"os"
	"path/filepath"
	"strings"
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

func TestARevokedApprovalIsLogged(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", "si, stacked")
	old := docState(t, repo, doc).Fingerprint
	writeGateDoc(t, repo, doc, growPlan(withLog("stacked", approval(2, "si, stacked"))))
	cur := docState(t, repo, doc)
	if cur.Approved {
		t.Fatal("the grown plan stayed approved")
	}
	dir, _ := configDir()
	log, _ := os.ReadFile(filepath.Join(dir, "bushi", "hook.log"))
	for _, want := range []string{"approval reset", realPath(doc), old, cur.Fingerprint, "bushi " + Version} {
		if !strings.Contains(string(log), want) {
			t.Errorf("hook.log lacks %q: %q", want, log)
		}
	}
	writeGateDoc(t, repo, doc, growPlan(withLog("stacked", approval(2, "si, stacked")))+"- L3 2026-12-02 note: x\n")
	if n := strings.Count(string(mustRead(t, filepath.Join(dir, "bushi", "hook.log"))), "approval reset"); n != 1 {
		t.Errorf("%d reset lines after a write that revoked nothing, want 1", n)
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
