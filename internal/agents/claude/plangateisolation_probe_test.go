package claude

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// A commit hook without a cwd must not settle or revoke the plan state.
func TestACommitWithoutACwdNeverTouchesThePlanState(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", "si, stacked")
	grown := strings.Replace(growPlan(withLog("stacked", approval(2, "si, stacked"))), "BASE", shortRef(t, repo, "main"), 1)
	if err := os.WriteFile(doc, []byte(grown), 0o644); err != nil {
		t.Fatal(err)
	}
	file, _ := planGateFile(repo)
	before := mustRead(t, file)
	t.Chdir(repo)
	raw, _ := json.Marshal(map[string]any{"session_id": "s1", "tool_name": "Bash",
		"tool_input": map[string]any{"command": `git commit -m "feat: x" -m "Risk: none"`}})
	if err := PreToolUseBash(bytes.NewReader(raw), &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if after := mustRead(t, file); string(after) != string(before) {
		t.Errorf("a commit hook without a cwd changed plan-gate.json:\n%s\n---\n%s", before, after)
	}
}

// Approving, re-approving and skipping never log a reset.
func TestApprovalsAndSkipsLogNoReset(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", "si, stacked")
	writeGateDoc(t, repo, doc, withLog("stacked", approval(2, "si, stacked"), "- L3 2026-12-02 note: y"))
	userSays(t, repo, skipWords)
	dir, _ := configDir()
	log, _ := os.ReadFile(filepath.Join(dir, "bushi", "hook.log"))
	if strings.Contains(string(log), "approval reset") {
		t.Errorf("logged a reset without a revocation: %q", log)
	}
}

// An unwritable hook log never blocks the save that revokes.
func TestAnUnwritableLogNeverBlocksARevocation(t *testing.T) {
	repo, doc := gateRepo(t, "")
	approve(t, repo, doc, "stacked", "si, stacked")
	dir, _ := configDir()
	logDir := filepath.Join(dir, "bushi")
	os.MkdirAll(logDir, 0o755)
	os.Chmod(logDir, 0o555)
	t.Cleanup(func() { os.Chmod(logDir, 0o755) })
	writeGateDoc(t, repo, doc, growPlan(withLog("stacked", approval(2, "si, stacked"))))
	if docState(t, repo, doc).Approved {
		t.Error("the grown plan stayed approved when the hook log could not be written")
	}
}
