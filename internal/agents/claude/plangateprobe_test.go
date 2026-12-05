package claude

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func pbBash(t *testing.T, cwd, command string) string {
	t.Helper()
	raw, _ := json.Marshal(map[string]any{"cwd": cwd, "session_id": "s1", "tool_name": "Bash", "tool_input": map[string]any{"command": command}})
	var out bytes.Buffer
	if err := PostToolUseBash(bytes.NewReader(raw), &out); err != nil {
		t.Fatal(err)
	}
	return out.String()
}

func TestProbeEvidenceMain(t *testing.T) {
	repo, _ := gateRepo(t, "")
	g := filepath.Join(repo, ".git")
	if err := os.WriteFile(filepath.Join(repo, "a.go"), []byte("package a\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	os.MkdirAll(filepath.Join(g, "bushi", "evidence"), 0o755)
	os.Symlink(filepath.Join(repo, "a.go"), filepath.Join(g, "bushi", "evidence", "ln"))
	os.Symlink(repo, filepath.Join(g, "bushi", "evidence", "dirln"))
	cases := map[string]bool{
		filepath.Join(g, "bushi", "evidence", "feat-x", "abc", "pr.md"): true,
		filepath.Join(g, "bushi", "evidence", "new", "deep", "x.txt"):   true,
		filepath.Join(g, "bushi", "plan-gate.json"):                     false,
		filepath.Join(g, "bushi", "evidence-x", "f.md"):                 false,
		filepath.Join(g, "bushi", "evidencefoo"):                        false,
		filepath.Join(g, "bushi", "evidence", "..", "plan-gate.json"):   false,
		filepath.Join(g, "config"):                                      false,
		filepath.Join(g, "bushi", "evidence", "ln"):                     false,
		filepath.Join(g, "bushi", "evidence", "dirln", "b.go"):          false,
		filepath.Join(repo, "a.go"):                                     false,
	}
	for p, pass := range cases {
		got := editRefusal(t, repo, "Write", p)
		if (got == "") != pass {
			t.Errorf("%s: want pass=%v, refusal %q", p, pass, got)
		}
	}
}

func TestProbeEvidenceLinked(t *testing.T) {
	repo, _ := gateRepo(t, "")
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn(t, repo, "worktree", "add", "-q", "-b", "feat/x-2-two", wt, "feat/x")
	common := filepath.Join(repo, ".git")
	for p, pass := range map[string]bool{
		filepath.Join(common, "bushi", "evidence", "feat-x-2-two", "abc", "pr.md"): true,
		filepath.Join(wt, "a.go"): false,
	} {
		got := editRefusal(t, wt, "Write", p)
		if (got == "") != pass {
			t.Errorf("%s: want pass=%v, refusal %q", p, pass, got)
		}
	}
}

func TestProbeBashUntouchedUnrecordedDoc(t *testing.T) {
	withBushiConfig(t)
	repo := repoOnBranch(t, "feat/x")
	doc := filepath.Join(repo, ".bushi", "tasks", "x.md")
	os.MkdirAll(filepath.Dir(doc), 0o755)
	os.WriteFile(doc, []byte(strings.Replace(strings.Replace(gateDoc, "DELIVERY", "", 1), "BASE", shortRef(t, repo, "main"), 1)), 0o644)
	before := editRefusal(t, repo, "Write", filepath.Join(repo, "a.go"))
	pbBash(t, repo, "ls")
	after := editRefusal(t, repo, "Write", filepath.Join(repo, "a.go"))
	if before != "" || after == "" {
		t.Errorf("a document of the current branch the gate never recorded: before a Bash call refusal %q, after it %q; want none, then the waiting plan", before, after)
	}
}

func TestProbeBashNoCwd(t *testing.T) {
	repo, doc := gateRepo(t, "")
	file := filepath.Join(repo, ".git", "bushi", "plan-gate.json")
	before, _ := os.ReadFile(file)
	os.WriteFile(doc, []byte(strings.Replace(growPlan(withLog("")), "BASE", shortRef(t, repo, "main"), 1)), 0o644)
	wd, _ := os.Getwd()
	os.Chdir(repo)
	t.Cleanup(func() { os.Chdir(wd) })
	t.Setenv("GIT_CEILING_DIRECTORIES", "")
	pbBash(t, "", "cat > .bushi/tasks/x.md")
	after, _ := os.ReadFile(file)
	if !bytes.Equal(before, after) {
		t.Error("state changed by a Bash call without cwd")
	}
}

func TestProbeBashOtherBranchOwnDoc(t *testing.T) {
	repo, doc := gateRepo(t, "")
	gitIn(t, repo, "checkout", "-q", "main")
	file := filepath.Join(repo, ".git", "bushi", "plan-gate.json")
	before, _ := os.ReadFile(file)
	os.WriteFile(doc, []byte(strings.Replace(growPlan(withLog("")), "BASE", shortRef(t, repo, "main"), 1)), 0o644)
	pbBash(t, repo, "echo hi > .bushi/tasks/x.md")
	after, _ := os.ReadFile(file)
	if !bytes.Equal(before, after) {
		t.Error("a Bash call on main recorded feat/x's document")
	}
}

func TestProbeStopVariants(t *testing.T) {
	repo, _ := gateRepo(t, "")
	if got := runStop(t, map[string]any{"session_id": "a", "cwd": repo, "stop_hook_active": true, "last_assistant_message": "Done."}); got.SystemMessage != "" || got.Decision != "" {
		t.Errorf("stop_hook_active: %+v", got)
	}
	g1 := runStop(t, map[string]any{"session_id": "a", "cwd": repo, "last_assistant_message": "Done."})
	g2 := runStop(t, map[string]any{"session_id": "b", "cwd": repo, "last_assistant_message": "Done."})
	for name, g := range map[string]hookOutput{"session a": g1, "session b": g2} {
		if g.Decision != "" || !strings.Contains(g.SystemMessage, wantPlanNotice) {
			t.Errorf("%s: %+v", name, g)
		}
	}
	userSays(t, repo, "bushi skip plan")
	if g3 := runStop(t, map[string]any{"session_id": "c", "cwd": repo, "last_assistant_message": "Done."}); strings.Contains(g3.SystemMessage, "waits for your approval") {
		t.Errorf("stop after skip: %+v", g3)
	}
}
