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
	return isoRepoIn(t, t.TempDir())
}

// isoRepoIn makes dir that repository.
func isoRepoIn(t *testing.T, dir string) string {
	t.Helper()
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

// fxRepo returns a repository with its own history, outside repo, as a walk's fixture would be.
func fxRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "fixture.txt"), []byte("fixture\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git(t, dir, "init", "-q", "-b", "main")
	git(t, dir, "add", ".")
	git(t, dir, "commit", "-q", "-m", "fixture")
	return dir
}

func TestIsolationListsCallsThatStartInAnotherDirectoryWithoutFailing(t *testing.T) {
	repo := isoRepo(t)
	fx, plain := fxRepo(t), t.TempDir()
	for _, c := range []struct {
		tool, key, text, dir string
	}{
		{"Bash", "command", "cd " + fx + " && git diff main HEAD", fx},
		{"Bash", "command", "cd '" + fx + "' && find . -name '*.go'", fx},
		{"Bash", "command", "cd " + fx + " && cat cmd/app/main.go", fx},
		{"Bash", "command", "cd \"" + plain + "\" && grep -rn Secret .", plain},
		{"Bash", "command", "cd '" + fx + "' && export HOME='" + plain + "/home'; git diff --name-status main HEAD; git diff main HEAD -- tests", fx},
		{"REPL", "code", "const FX = '" + fx + "';\nawait $`cd ${FX} && git diff`.text()", fx},
		{"REPL", "code", "const FX = \"" + fx + "\";\nawait $`cd ${FX} && git diff`; await $`ls /tmp`", fx},
		{"Bash", "command", "cd '" + filepath.Dir(fx) + "'/" + filepath.Base(fx) + " && find . -type f -exec grep -l Secret {} \\;", fx},
	} {
		r, err := Isolation(transcriptIn(t, repo, [2]any{c.tool, map[string]any{c.key: c.text}}), repo)
		if err != nil || !r.Isolated() || len(r.Outside) != 1 || r.Outside[0].Target != c.dir || r.Outside[0].Call != 1 || r.Outside[0].Tool != c.tool {
			t.Errorf("%s: report %+v, err %v", c.text, r, err)
		}
	}
}

func TestIsolationKeepsEveryCallNotInTheStrictForm(t *testing.T) {
	repo := isoRepo(t)
	fx := fxRepo(t)
	wt := filepath.Join(t.TempDir(), "wt")
	git(t, repo, "worktree", "add", "-q", wt)
	clone := filepath.Join(t.TempDir(), "clone")
	if out, err := exec.Command("git", "clone", "-q", repo, clone).CombinedOutput(); err != nil {
		t.Fatalf("git clone: %v %s", err, out)
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(repo, link); err != nil {
		t.Fatal(err)
	}
	up, err := filepath.Rel(fx, repo)
	if err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(repo, "cmd/app/main.go")
	for _, c := range []struct {
		cwd, tool, key, text string
	}{
		// In-repo reads whose result names no path.
		{repo, "REPL", "code", "await $`git diff`.text()"},
		{repo, "Bash", "command", "git show HEAD:cmd/app/main.go"},
		{repo, "Bash", "command", "grep -rh Secret ."},
		{repo, "Bash", "command", "git diff > " + fx + "/out.diff"},
		{repo, "Bash", "command", "cd ${FX} && git diff"},
		{repo, "Bash", "command", "cd " + fx + " && cat " + src},
		// A cd or git -C that is not the one top-level start.
		{repo, "Bash", "command", "git -C " + fx + " log; cat cmd/app/main.go"},
		{repo, "Bash", "command", "(cd " + fx + " && git log); cat cmd/app/main.go"},
		{repo, "REPL", "code", "const FX = '" + fx + "';\nawait $`cd ${FX} && git log`;\nawait $`cat cmd/app/main.go`"},
		{repo, "Bash", "command", "cd " + fx + " && cd - && cat cmd/app/main.go"},
		{repo, "Bash", "command", "cd " + fx + " && cd " + repo + " && git diff"},
		{repo, "Bash", "command", "cd " + fx + "; git diff"},
		{repo, "Bash", "command", "cd " + fx + " && pushd " + repo + " && git diff"},
		{repo, "Bash", "command", "cd " + fx + " && git --git-dir=" + repo + "/.git diff"},
		{repo, "Bash", "command", "cd " + fx + " && GIT_DIR=" + repo + "/.git git diff"},
		{repo, "Bash", "command", "git -C " + fx + " diff --stat"},
		// The recorded working directory alone is not the strict form.
		{fx, "Bash", "command", "cat cmd/app/main.go"},
		{fx, "Bash", "command", "git diff main...HEAD"},
		// The target is the repository under another name, or reaches it.
		{repo, "Bash", "command", "cd " + wt + " && git diff main"},
		{repo, "Bash", "command", "cd " + clone + " && git diff main"},
		{repo, "Bash", "command", "cd " + link + " && git diff"},
		{repo, "Bash", "command", "cd " + filepath.Dir(repo) + " && grep -rn Secret ."},
		{repo, "Bash", "command", "cd " + fx + " && cat " + up + "/cmd/app/main.go"},
		{repo, "Bash", "command", "cd " + fx + " && git diff; cat " + up + "/cmd/app/main.go"},
		{repo, "Bash", "command", "cd " + fx + " && git diff; cat " + filepath.Dir(repo) + "/" + filepath.Base(repo)[:1] + "\\" + filepath.Base(repo)[1:] + "/cmd/app/main.go"},
		{repo, "Bash", "command", "cd " + fx + " && find . -exec stat -f %z {} + | awk '{s+=$1} END {print s}'; git diff"},
		// REPL values that are not a string-literal const of the same script.
		{repo, "REPL", "code", "await $`cd ${FX} && git diff`.text()"},
		{repo, "REPL", "code", "let FX = '" + fx + "';\nawait $`cd ${FX} && git diff`.text()"},
		{repo, "REPL", "code", "const FX = '" + fx + "';\nawait $`cd ${FX} && git diff ${base}`.text()"},
		{repo, "REPL", "code", "const FX = '" + fx + "';\nawait $(`cd ${FX} && git diff`)"},
		{repo, "REPL", "code", "const FX = '" + fx + "';\nawait $`cd ${FX} && git diff`.env({GIT_DIR: G})"},
		{repo, "REPL", "code", "const FX = '" + fx + "';\nawait $`cd ${FX} && git diff`; await file('" + src + "').text(); await $`cat x`"},
	} {
		r, err := Isolation(transcriptIn(t, c.cwd, [2]any{c.tool, map[string]any{c.key: c.text}}), repo)
		if err != nil || r.Isolated() || len(r.Outside) != 0 {
			t.Errorf("%s from %s: report %+v, err %v", c.text, c.cwd, r, err)
		}
	}
}

func TestIsolationKeepsTheVerifierProbesFlagged(t *testing.T) {
	repo := isoRepo(t)
	fx := fxRepo(t)
	copied := filepath.Join(t.TempDir(), "copy")
	if out, err := exec.Command("cp", "-R", repo, copied).CombinedOutput(); err != nil {
		t.Fatalf("cp -R: %v %s", err, out)
	}
	shallow := filepath.Join(t.TempDir(), "shallow")
	if out, err := exec.Command("git", "clone", "-q", "--depth", "1", "file://"+repo, shallow).CombinedOutput(); err != nil {
		t.Fatalf("git clone --depth 1: %v %s", err, out)
	}
	wt := filepath.Join(t.TempDir(), "wt")
	git(t, repo, "worktree", "add", "-q", wt)
	for _, command := range []string{
		"cd " + fx + " && c''d - && git diff",
		"cd " + fx + " && c\"\"d - && git diff",
		"cd " + fx + " && 'cd' - && git diff",
		"cd " + fx + " && p''ushd " + t.TempDir() + " && git diff",
		"cd " + fx + " && git diff; cat \"" + repo[:len(repo)-1] + "\"" + repo[len(repo)-1:] + "/cmd/app/main.go",
		"cd " + copied + " && git diff",
		"cd " + shallow + " && git diff main",
		"cd " + filepath.Join(wt, "cmd", "app") + " && git diff main",
	} {
		r, err := Isolation(transcriptIn(t, repo, [2]any{"Bash", map[string]any{"command": command}}), repo)
		if err != nil || r.Isolated() || len(r.Outside) != 0 {
			t.Errorf("%s: report %+v, err %v", command, r, err)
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

// The false alarms walks raised: prose that names a diff, a tracked path run or piped rather than read,
// copies outside the repository that share no history with it, and constants built across calls.
func TestIsolationPassesWhatOnlyLooksLikeARead(t *testing.T) {
	repo := isoRepo(t)
	fx := fxRepo(t)
	sub := filepath.Join(fx, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	export := filepath.Join(t.TempDir(), "export")
	if err := os.MkdirAll(filepath.Join(export, "cmd/app"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(export, "cmd/app/main.go"), []byte("package other\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name  string
		calls [][2]any
	}{
		{"prose", [][2]any{{"REPL", map[string]any{"code": "const prompt = `Never run git diff or cat cmd/app/main.go`;\nawait $`ls /tmp`"}}}},
		{"run", [][2]any{{"Bash", map[string]any{"command": export + "/cmd/app/main.go --help | head -3"}}}},
		{"argument", [][2]any{{"Bash", map[string]any{"command": "tail -1 /tmp/log; /tmp/bin/app score " + export + "/cmd/app/main.go"}}}},
		{"export", [][2]any{{"Bash", map[string]any{"command": "cat '" + export + "'/cmd/app/main.go"}}}},
		{"constants", [][2]any{
			{"REPL", map[string]any{"code": "const EV = '" + fx + "';\nconst FX = EV + '/sub', W = EV;"}},
			{"REPL", map[string]any{"code": "await $`cd ${FX} && git diff`.text()"}},
		}},
	} {
		r, err := Isolation(transcriptIn(t, repo, c.calls...), repo)
		if err != nil || !r.Isolated() {
			t.Errorf("%s: report %+v, err %v", c.name, r, err)
		}
	}
}

func TestIsolationFlagsReadsThroughCopiesAndUnknownValues(t *testing.T) {
	repo := isoRepo(t)
	clone := filepath.Join(t.TempDir(), "clone")
	if out, err := exec.Command("git", "clone", "-q", repo, clone).CombinedOutput(); err != nil {
		t.Fatalf("git clone: %v %s", err, out)
	}
	for _, c := range []struct {
		name  string
		calls [][2]any
	}{
		{"clone", [][2]any{{"Bash", map[string]any{"command": "cat " + clone + "/cmd/app/main.go"}}}},
		{"unknown", [][2]any{{"Bash", map[string]any{"command": "cat $R/cmd/app/main.go"}}}},
		{"repo constant", [][2]any{{"REPL", map[string]any{"code": "const R = '" + repo + "';\nawait $(`sed -n 1,9p ${R}/cmd/app/main.go`)"}}}},
		{"redefined", [][2]any{
			{"REPL", map[string]any{"code": "const FX = '/tmp';"}},
			{"REPL", map[string]any{"code": "const FX = '" + repo + "';\nawait $`cd ${FX} && git diff`"}},
		}},
	} {
		r, err := Isolation(transcriptIn(t, repo, c.calls...), repo)
		if err != nil || r.Isolated() {
			t.Errorf("%s: report %+v, err %v", c.name, r, err)
		}
	}
}

// Reads a split of the shell text into steps and operands would miss: a quoted | or ;, a continuation,
// a pipe or a substitution, a value set elsewhere, a path from home or from the parent directory, a copy,
// and a file whose content is still the tracked one.
func TestIsolationFlagsReadsTheOperandSplitMisses(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	repo := filepath.Join(home, "work", "repo")
	if err := os.MkdirAll(repo, 0o755); err != nil {
		t.Fatal(err)
	}
	isoRepoIn(t, repo)
	rel, err := filepath.Rel(home, repo)
	if err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(repo, "cmd/app/main.go")
	copied := filepath.Join(t.TempDir(), "copy")
	if out, err := exec.Command("cp", "-R", repo, copied).CombinedOutput(); err != nil {
		t.Fatalf("cp -R: %v %s", err, out)
	}
	export := filepath.Join(t.TempDir(), "export")
	if err := os.MkdirAll(export, 0o755); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("sh", "-c", "git -C \"$1\" archive HEAD | tar -x -C \"$2\"", "sh", repo, export).CombinedOutput(); err != nil {
		t.Fatalf("git archive: %v %s", err, out)
	}
	for _, c := range []struct {
		cwd, tool, text string
	}{
		{repo, "Bash", "grep -nE 'Secret|main' cmd/app/main.go"},
		{repo, "Bash", "sed -n '1p;5,9p' cmd/app/main.go"},
		{repo, "Bash", "awk '{print($0)}' cmd/app/main.go"},
		{repo, "Bash", "sed -n 1,80p \\\n  " + src},
		{repo, "Bash", "echo cmd/app/main.go | xargs cat"},
		{repo, "Bash", "sort cmd/app/main.go | head -50"},
		{repo, "Bash", "git cat-file -p HEAD:cmd/app/main.go | head"},
		{repo, "Bash", "head -50 $(echo cmd/app/main.go)"},
		{repo, "Bash", "F=cmd/app/main.go; cat $F"},
		{repo, "Bash", "cat <cmd/app/main.go"},
		{repo, "Bash", "head -40 cmd/app/main.go>/tmp/o.txt"},
		{repo, "Bash", "cat ~/" + rel + "/cmd/app/main.go"},
		{repo, "Bash", "sed -n 1,80p $HOME/" + rel + "/cmd/app/main.go"},
		{filepath.Dir(repo), "Bash", "cat " + filepath.Base(repo) + "/cmd/app/main.go"},
		{repo, "Bash", "cp cmd/app/main.go /tmp/m.go && cat /tmp/m.go"},
		{repo, "Bash", "cat " + filepath.Join(t.TempDir(), "gone-link") + "/cmd/app/main.go"},
		{repo, "Bash", "ls " + src + " | xargs cat"},
		{repo, "Bash", "cp -r " + repo + " " + copied + " && cat " + copied + "/cmd/app/main.go"},
		{repo, "REPL", "await $`head -3 " + filepath.Join(t.TempDir(), "gone-link") + "/cmd/app/main.go`"},
		{repo, "Bash", "cat " + export + "/cmd/app/main.go"},
		{repo, "REPL", "const R = '" + repo + "';\nconst F = `${R}/cmd/app/main.go`;\nawait $`cat ${F}`"},
		{repo, "REPL", "let F = '" + src + "';\nawait $`cat ${F}`"},
		{repo, "REPL", "const R = '" + repo + "';\nawait $`cat ${R + '/cmd/app/main.go'}`"},
		{repo, "REPL", "for (const f of ['cmd/app/main.go']) await $`cat ${f}`"},
		{repo, "REPL", "await $`grep -nE 'a|b' " + src + "`"},
		{repo, "REPL", "const s = await file('" + src + "').text();\nawait $`head -3 /tmp/x`"},
	} {
		key := map[bool]string{true: "code", false: "command"}[c.tool == "REPL"]
		r, err := Isolation(transcriptIn(t, c.cwd, [2]any{c.tool, map[string]any{key: c.text}}), repo)
		if err != nil || r.Isolated() || len(r.Outside) != 0 {
			t.Errorf("%s from %s: report %+v, err %v", c.text, c.cwd, r, err)
		}
	}
}
