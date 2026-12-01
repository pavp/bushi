package evidence

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
)

// isoRepo returns a repository that tracks a source file, its test and a doc.
func isoRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range map[string]string{"cmd/app/main.go": "package main\n", "cmd/app/main_test.go": "package main\n", "docs/usage.md": "usage\n"} {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"add", "."}, {"-c", "user.email=t@e", "-c", "user.name=t", "commit", "-q", "-m", "base"}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	return dir
}

// transcript writes a JSONL transcript with one assistant tool call per entry and returns its path.
func transcript(t *testing.T, calls ...[2]any) string {
	t.Helper()
	var b strings.Builder
	for _, c := range calls {
		line, _ := json.Marshal(map[string]any{"type": "assistant", "message": map[string]any{"content": []any{map[string]any{"type": "tool_use", "name": c[0], "input": c[1]}}}})
		b.Write(line)
		b.WriteString("\n")
	}
	p := filepath.Join(t.TempDir(), "agent.jsonl")
	if err := os.WriteFile(p, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestAWalkThatOnlyRunsTheArtifactIsIsolated(t *testing.T) {
	repo := isoRepo(t)
	tr := transcript(t,
		[2]any{"Bash", map[string]any{"command": "/tmp/scratch/app --help"}},
		[2]any{"Read", map[string]any{"file_path": "/tmp/scratch/out.txt"}},
		[2]any{"Read", map[string]any{"file_path": filepath.Join(repo, "docs/usage.md")}},
	)
	r, err := Isolation(tr, repo)
	if err != nil || !r.Isolated() || r.Calls != 3 {
		t.Errorf("report %+v, err %v", r, err)
	}
}

func TestReadsOfTheImplementationAreLeaks(t *testing.T) {
	repo := isoRepo(t)
	for _, c := range []struct {
		call [2]any
		kind string
	}{
		{[2]any{"Read", map[string]any{"file_path": filepath.Join(repo, "cmd/app/main.go")}}, "source cmd/app/main.go"},
		{[2]any{"Bash", map[string]any{"command": "cat cmd/app/main_test.go"}}, "test cmd/app/main_test.go"},
		{[2]any{"Bash", map[string]any{"command": "git diff HEAD~1 -- cmd"}}, "diff"},
		{[2]any{"Bash", map[string]any{"command": "diff -r /tmp/base /tmp/head"}}, "diff"},
		{[2]any{"REPL", map[string]any{"code": "await $`sed -n 1,5p cmd/app/main.go`"}}, "source cmd/app/main.go"},
		{[2]any{"Grep", map[string]any{"pattern": "func", "path": filepath.Join(repo, "cmd")}}, "source cmd"},
	} {
		r, err := Isolation(transcript(t, c.call), repo)
		if err != nil || r.Isolated() || len(r.Leaks) != 1 || !strings.HasPrefix(r.Leaks[0].Kind+" "+r.Leaks[0].Target, c.kind) {
			t.Errorf("%v: report %+v, err %v", c.call, r, err)
		}
	}
}

func TestIsolationFlagsSearchesAndDiffsInAnyForm(t *testing.T) {
	repo := isoRepo(t)
	for _, c := range []struct {
		call [2]any
		kind string
	}{
		{[2]any{"Bash", map[string]any{"command": "grep -rn FloorWarnings " + repo}}, "source ."},
		{[2]any{"Bash", map[string]any{"command": "rg X " + filepath.Join(repo, "cmd")}}, "source cmd"},
		{[2]any{"Bash", map[string]any{"command": "rg X cmd/app"}}, "source cmd/app"},
		{[2]any{"Bash", map[string]any{"command": "git --no-pager diff HEAD~1"}}, "diff"},
		{[2]any{"Bash", map[string]any{"command": "git -P show HEAD"}}, "diff"},
		{[2]any{"Bash", map[string]any{"command": "git log --patch -1"}}, "diff"},
		{[2]any{"Bash", map[string]any{"command": "diff -u -r a b"}}, "diff"},
	} {
		r, err := Isolation(transcript(t, c.call), repo)
		if err != nil || r.Isolated() || len(r.Leaks) != 1 || !strings.HasPrefix(r.Leaks[0].Kind+" "+r.Leaks[0].Target, c.kind) {
			t.Errorf("%v: report %+v, err %v", c.call, r, err)
		}
	}
}

func TestIsolationPassesSearchesAndDiffsOutsideTheRepository(t *testing.T) {
	repo := isoRepo(t)
	for _, command := range []string{"rg Sign /tmp/scratch/out", "grep -rn cmd /tmp/scratch", "diff -u /tmp/a /tmp/b", "git log -1 --oneline"} {
		r, err := Isolation(transcript(t, [2]any{"Bash", map[string]any{"command": command}}), repo)
		if err != nil || !r.Isolated() {
			t.Errorf("%s: report %+v, err %v", command, r, err)
		}
	}
}

// transcriptIn writes one tool call per entry, each recorded as run from cwd and followed by a result
// that names no path, as a dispatched call or a file's contents would.
func transcriptIn(t *testing.T, cwd string, calls ...[2]any) string {
	t.Helper()
	var b strings.Builder
	for i, c := range calls {
		id := "t" + strconv.Itoa(i)
		use, _ := json.Marshal(map[string]any{"type": "assistant", "cwd": cwd, "message": map[string]any{"content": []any{map[string]any{"type": "tool_use", "id": id, "name": c[0], "input": c[1]}}}})
		res, _ := json.Marshal(map[string]any{"type": "user", "cwd": cwd, "message": map[string]any{"content": []any{map[string]any{"type": "tool_result", "tool_use_id": id, "content": "func Secret() int { return 42 }"}}}})
		b.Write(use)
		b.WriteString("\n")
		b.Write(res)
		b.WriteString("\n")
	}
	p := filepath.Join(t.TempDir(), "agent.jsonl")
	if err := os.WriteFile(p, []byte(b.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestIsolationIgnoresCommandsRunOutsideTheRepository(t *testing.T) {
	repo := isoRepo(t)
	fx := t.TempDir()
	for _, c := range []struct {
		cwd     string
		command string
	}{
		{repo, "cd " + fx + " && git diff main HEAD"},
		{repo, "git -C " + fx + " diff --stat"},
		{repo, "cd '" + fx + "' && find . -name '*.go'"},
		{fx, "cat cmd/app/main.go"},
		{fx, "git diff main...HEAD"},
	} {
		r, err := Isolation(transcriptIn(t, c.cwd, [2]any{"Bash", map[string]any{"command": c.command}}), repo)
		if err != nil || !r.Isolated() {
			t.Errorf("%s from %s: report %+v, err %v", c.command, c.cwd, r, err)
		}
	}
}

func TestIsolationKeepsInRepoReadsWhoseResultNamesNoPath(t *testing.T) {
	repo := isoRepo(t)
	fx := t.TempDir()
	for _, c := range []struct {
		tool, key, text string
	}{
		{"REPL", "code", "await $`git diff`.text()"},
		{"Bash", "command", "git show HEAD:cmd/app/main.go"},
		{"Bash", "command", "grep -rh Secret ."},
		{"Bash", "command", "cd ${FX} && git diff"},
		{"Bash", "command", "cd " + fx + " && cat " + filepath.Join(repo, "cmd/app/main.go")},
	} {
		r, err := Isolation(transcriptIn(t, repo, [2]any{c.tool, map[string]any{c.key: c.text}}), repo)
		if err != nil || r.Isolated() {
			t.Errorf("%s: report %+v, err %v", c.text, r, err)
		}
	}
}

func TestIsolationRefusesAFileWithNoToolCalls(t *testing.T) {
	p := filepath.Join(t.TempDir(), "agent.jsonl")
	if err := os.WriteFile(p, []byte("{\"agentType\":\"x\"}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Isolation(p, isoRepo(t)); err == nil {
		t.Error("a file with no tool calls gave no error")
	}
}

func TestAnUnreadableTranscriptIsAnError(t *testing.T) {
	if _, err := Isolation(filepath.Join(t.TempDir(), "missing.jsonl"), isoRepo(t)); err == nil {
		t.Error("missing transcript gave no error")
	}
}
