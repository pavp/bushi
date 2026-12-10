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
		"tool_input": map[string]any{"command": `echo "Risk: none" && git commit -m "feat: x"`}})
	if err := PreToolUseBash(bytes.NewReader(raw), &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	if after := mustRead(t, file); string(after) != string(before) {
		t.Errorf("a commit hook without a cwd changed plan-gate.json:\n%s\n---\n%s", before, after)
	}
}

// commitWithoutACwd stages a change in repo, grows its approved plan on disk and runs the commit hook from
// dir, with cwd as the hook's cwd, returning the output and whether plan-gate.json changed.
func commitHookRun(t *testing.T, cwd, dir, command string, repo, doc string) (string, bool) {
	t.Helper()
	file, _ := planGateFile(repo)
	before := mustRead(t, file)
	t.Chdir(dir)
	input := map[string]any{"session_id": "s1", "tool_name": "Bash", "tool_input": map[string]any{"command": command}}
	if cwd != "" {
		input["cwd"] = cwd
	}
	raw, _ := json.Marshal(input)
	var out bytes.Buffer
	if err := PreToolUseBash(bytes.NewReader(raw), &out); err != nil {
		t.Fatal(err)
	}
	return out.String(), string(mustRead(t, file)) != string(before)
}

func grownApprovedRepo(t *testing.T) (repo, doc string) {
	t.Helper()
	repo, doc = gateRepo(t, "")
	approve(t, repo, doc, "stacked", "si, stacked")
	grown := strings.Replace(growPlan(withLog("stacked", approval(2, "si, stacked"))), "BASE", shortRef(t, repo, "main"), 1)
	if err := os.WriteFile(doc, []byte(grown), 0o644); err != nil {
		t.Fatal(err)
	}
	stage(t, repo, "a.txt", "a\n")
	return repo, doc
}

func TestACommitHookWithoutACwdNamingARelativeDirNeverTouchesThePlanState(t *testing.T) {
	for _, command := range []string{`echo "Risk: none" && git -C . commit -m "feat: x"`, `echo "Risk: none" && cd . && git commit -m "feat: x"`} {
		repo, doc := grownApprovedRepo(t)
		if out, changed := commitHookRun(t, "", repo, command, repo, doc); changed || strings.Contains(out, "changed since the user approved it") {
			t.Errorf("%s: state changed %v, output %q", command, changed, out)
		}
	}
}

func TestACommitWithADirectoryStillGetsThePlanRefusal(t *testing.T) {
	cases := map[string]func(repo string) (cwd, dir, command string){
		"cwd": func(repo string) (string, string, string) {
			return repo, repo, `echo "Risk: none" && git commit -m "feat: x"`
		},
		"git -C": func(repo string) (string, string, string) {
			o := t.TempDir()
			return o, o, "git -C " + repo + ` commit -m "feat: x"; echo "Risk: none"`
		},
		"absolute no cwd": func(repo string) (string, string, string) {
			return "", t.TempDir(), "git -C " + repo + ` commit -m "feat: x"; echo "Risk: none"`
		},
	}
	for name, c := range cases {
		repo, doc := grownApprovedRepo(t)
		cwd, dir, command := c(repo)
		if out, _ := commitHookRun(t, cwd, dir, command, repo, doc); !strings.Contains(out, "changed since the user approved it") || !strings.Contains(out, `"permissionDecision":"deny"`) {
			t.Errorf("%s: output %q", name, out)
		}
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
