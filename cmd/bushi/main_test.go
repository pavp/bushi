package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/pavp/bushi/internal/agents/claude"
	"github.com/pavp/bushi/internal/hooklog"
)

func TestRun(t *testing.T) {
	tests := []struct {
		name       string
		args       []string
		wantCode   int
		wantStdout string
		wantStderr string
	}{
		{"no arguments prints usage", nil, 0, "Usage: bushi <command>", ""},
		{"help prints usage", []string{"help"}, 0, "Usage: bushi <command>", ""},
		{"version prints the version", []string{"version"}, 0, "bushi dev", ""},
		{"unknown command fails with usage", []string{"frobnicate"}, 2, "", "unknown command \"frobnicate\""},
		{"install rejects unknown flags", []string{"install", "--force"}, 2, "", "unknown flag \"--force\""},
		{"usage documents --no-context7", []string{"help"}, 0, "--no-context7", ""},
		{"usage documents --no-plan-gate", []string{"help"}, 0, "[--no-plan-gate]", ""},
		{"uninstall without a terminal requires --yes", []string{"uninstall"}, 2, "", "confirm with --yes"},
		{"doctor rejects unknown flags", []string{"doctor", "--everything"}, 2, "", "unknown flag \"--everything\""},
		{"upgrade rejects unknown flags", []string{"upgrade", "--force"}, 2, "", "unknown flag \"--force\""},
		{"upgrade takes at most one mode", []string{"upgrade", "--check", "--dry-run"}, 2, "", "give at most one of --check or --dry-run"},
		{"usage documents upgrade", []string{"help"}, 0, "upgrade [--check | --dry-run]", ""},
		{"usage documents doctor", []string{"help"}, 0, "doctor [--json] [--offline]", ""},
		{"hook for a known event exits quietly", []string{"hook", "session-start"}, 0, "", ""},
		{"hook for an unknown event exits quietly", []string{"hook", "retired-event"}, 0, "", ""},
		{"hook without an event exits quietly", []string{"hook"}, 0, "", ""},
		{"usage documents task check", []string{"help"}, 0, "task check [<path>]", ""},
		{"usage documents task new", []string{"help"}, 0, "task new <name> [--test <command>]", ""},
		{"usage documents the archive folder of compact", []string{"help"}, 0, ".bushi/tasks/archive/<name>/log.md", ""},
		{"usage documents the archived name refusal of task new", []string{"help"}, 0, "archived under .bushi/tasks/archive/<name>/ (pick another", ""},
		{"usage documents the menu", []string{"help"}, 0, "Run bushi with no command in a terminal to open the menu.", ""},
		{"usage documents risk", []string{"help"}, 0, "risk [--base <ref>] [--unverified]", ""},
		{"usage documents task status", []string{"help"}, 0, "task status [<path>]", ""},
		{"usage documents task compact", []string{"help"}, 0, "task compact [<name> | <path>]", ""},
		{"task compact of a missing name fails", []string{"task", "compact", "nope"}, 2, "", "nope.md"},
		{"task compact of a missing file fails", []string{"task", "compact", "missing.md"}, 2, "", "missing.md"},
		{"task status of a missing file fails", []string{"task", "status", "missing.md"}, 2, "", "missing.md"},
		{"risk rejects unknown flags", []string{"risk", "--lower"}, 2, "", "unknown flag"},
		{"task new without a name fails", []string{"task", "new"}, 2, "", "task new <name>"},
		{"usage documents analysis new", []string{"help"}, 0, "analysis new <name>", ""},
		{"analysis without a subcommand fails with usage", []string{"analysis"}, 2, "", "bushi analysis: use analysis new <name>"},
		{"analysis new without a name fails", []string{"analysis", "new"}, 2, "", "analysis new <name>"},
		{"analysis new with two names fails", []string{"analysis", "new", "a-b", "c-d"}, 2, "", "analysis new <name>"},
		{"analysis new with a flag-like name fails", []string{"analysis", "new", "-a-b"}, 2, "", "bushi analysis: use analysis new <name>"},
		{"analysis with an unknown subcommand fails", []string{"analysis", "list"}, 2, "", "analysis new <name>"},
		{"task without a subcommand fails with usage", []string{"task"}, 2, "", "bushi task: unknown subcommand"},
		{"task check of a missing file fails", []string{"task", "check", "missing.md"}, 2, "", "missing.md"},
		{"usage documents config set", []string{"help"}, 0, "config set <agent> [--model <model>] [--effort <level>] [--dry-run]", ""},
		{"usage documents config reset", []string{"help"}, 0, "config reset <agent> [--dry-run]", ""},
		{"config without a subcommand fails", []string{"config"}, 2, "", "bushi config: unknown subcommand"},
		{"config set without a model or effort fails", []string{"config", "set", "verifier"}, 2, "", "config set <agent>"},
		{"config set without an agent fails", []string{"config", "set", "--model", "opus"}, 2, "", "config set <agent>"},
		{"config set rejects unknown flags", []string{"config", "set", "verifier", "--fast"}, 2, "", "config set <agent>"},
		{"config reset without an agent fails", []string{"config", "reset"}, 2, "", "config reset <agent>"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
			stubTerminal(t, false, "")
			var stdout, stderr bytes.Buffer
			code := run(tt.args, &stdout, &stderr)
			if code != tt.wantCode {
				t.Errorf("exit code = %d, want %d", code, tt.wantCode)
			}
			if !strings.Contains(stdout.String(), tt.wantStdout) {
				t.Errorf("stdout = %q, want it to contain %q", stdout.String(), tt.wantStdout)
			}
			if tt.wantStderr == "" && stderr.Len() > 0 {
				t.Errorf("stderr = %q, want empty", stderr.String())
			}
			if !strings.Contains(stderr.String(), tt.wantStderr) {
				t.Errorf("stderr = %q, want it to contain %q", stderr.String(), tt.wantStderr)
			}
		})
	}
}

func TestDoctorExitCodes(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	var stdout, stderr bytes.Buffer
	if code := run([]string{"doctor", "--offline"}, &stdout, &stderr); code != 1 || !strings.Contains(stdout.String(), "Bushi is not installed") {
		t.Fatalf("doctor before install: exit %d, stdout:\n%s", code, stdout.String())
	}
	if code := run([]string{"install"}, &stdout, &stderr); code != 0 {
		t.Fatalf("install exit %d: %s", code, stderr.String())
	}
	stdout.Reset()
	if code := run([]string{"doctor", "--offline"}, &stdout, &stderr); code != 0 {
		t.Fatalf("doctor exit %d, stderr %q, stdout:\n%s", code, stderr.String(), stdout.String())
	}
	if !strings.Contains(stdout.String(), "existing-instructions") || !strings.Contains(stdout.String(), " fail\n") {
		t.Errorf("stdout lacks the check lines and the summary:\n%s", stdout.String())
	}
}

func TestDoctorJSON(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	var stdout, stderr bytes.Buffer
	code := run([]string{"doctor", "--json", "--offline"}, &stdout, &stderr)
	var report struct {
		Schema   int  `json:"schema"`
		Failed   bool `json:"failed"`
		Findings []struct {
			ID string `json:"id"`
		} `json:"findings"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &report); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, stdout.String())
	}
	if code != 1 || report.Schema != 1 || !report.Failed || len(report.Findings) == 0 || report.Findings[0].ID != "manifest" {
		t.Errorf("exit %d, report %+v", code, report)
	}
}

func stubTerminal(t *testing.T, terminal bool, input string) {
	t.Helper()
	oldIn, oldTerm := stdin, stdinIsTerminal
	stdin, stdinIsTerminal = strings.NewReader(input), func() bool { return terminal }
	t.Cleanup(func() { stdin, stdinIsTerminal = oldIn, oldTerm })
}

func TestUninstallConfirmsOnATerminal(t *testing.T) {
	tests := []struct {
		name        string
		answer      string
		wantCode    int
		wantRemoved bool
	}{
		{"yes uninstalls", "y\n", 0, true},
		{"no keeps everything", "n\n", 1, false},
		{"empty answer keeps everything", "\n", 1, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("CLAUDE_CONFIG_DIR", dir)
			stubTerminal(t, false, "")
			var stdout, stderr bytes.Buffer
			if code := run([]string{"install"}, &stdout, &stderr); code != 0 {
				t.Fatalf("install exit %d: %s", code, stderr.String())
			}
			stdout.Reset()
			stubTerminal(t, true, tt.answer)
			code := run([]string{"uninstall"}, &stdout, &stderr)
			if code != tt.wantCode {
				t.Errorf("exit code = %d, want %d (stderr %q)", code, tt.wantCode, stderr.String())
			}
			if !strings.Contains(stdout.String(), "[y/N]") {
				t.Errorf("no confirmation prompt in stdout:\n%s", stdout.String())
			}
			_, err := os.Stat(filepath.Join(dir, "output-styles", "bushi.md"))
			if removed := os.IsNotExist(err); removed != tt.wantRemoved {
				t.Errorf("output style removed = %v, want %v", removed, tt.wantRemoved)
			}
		})
	}
}

func TestEvidenceIsolation(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "main.go"), []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"add", "."}, {"-c", "user.email=t@e", "-c", "user.name=t", "commit", "-q", "-m", "base"}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	write := func(name, command string) string {
		p := filepath.Join(t.TempDir(), name)
		line := `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Bash","input":{"command":` + strconv.Quote(command) + `}}]}}`
		if err := os.WriteFile(p, []byte(line+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		return p
	}
	t.Chdir(dir)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"evidence", "isolation", write("clean.jsonl", "./app --help")}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "isolated (1 tool call)") {
		t.Errorf("clean: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
	stdout.Reset()
	fx := t.TempDir()
	if code := run([]string{"evidence", "isolation", write("outside.jsonl", "cd "+fx+" && git diff")}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "isolated (1 tool call)") || !strings.Contains(stdout.String(), "  outside repository: "+fx+" (Bash, call 1)") {
		t.Errorf("outside: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
	stdout.Reset()
	if code := run([]string{"evidence", "isolation", write("leak.jsonl", "cat main.go")}, &stdout, &stderr); code != 1 || !strings.Contains(stdout.String(), "NOT isolated: 1 read of the implementation, tests or diffs") || !strings.Contains(stdout.String(), "source main.go") {
		t.Errorf("leak: exit %d, stdout %q", code, stdout.String())
	}
	stderr.Reset()
	if code := run([]string{"evidence", "isolation"}, &stdout, &stderr); code != 2 || stderr.String() != "usage: bushi evidence isolation <transcript.jsonl> [--repo <dir>]\n" {
		t.Errorf("usage: exit %d, stderr %q", code, stderr.String())
	}
	stderr.Reset()
	if code := run([]string{"evidence"}, &stdout, &stderr); code != 2 || !strings.Contains(stderr.String(), "bushi evidence isolation <transcript.jsonl>") || !strings.Contains(stderr.String(), "bushi evidence prune [--yes]") {
		t.Errorf("no subcommand: exit %d, stderr %q", code, stderr.String())
	}
}

func TestEvidencePrune(t *testing.T) {
	dir := t.TempDir()
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"}, {"commit", "-q", "--allow-empty", "-m", "base"},
		{"checkout", "-q", "-b", "feat/done"}, {"commit", "-q", "--allow-empty", "-m", "done"},
		{"checkout", "-q", "main"}, {"merge", "-q", "--no-ff", "-m", "merge", "feat/done"},
		{"checkout", "-q", "-b", "feat/cur"}, {"commit", "-q", "--allow-empty", "-m", "cur"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@e", "-c", "user.name=t"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	root := filepath.Join(dir, ".git", "bushi", "evidence")
	done := filepath.Join(root, "feat-done", "abc1234")
	for f, body := range map[string]string{
		"feat-done/abc1234/evidence.md": "# evidence\n", "feat-done/abc1234/pr-block.md": "block\n",
		"feat-done/abc1234/shot.png": strings.Repeat("x", 100), "feat-done/abc1234/scratch/out.bin": "bin\n",
		"feat-cur/def5678/evidence.md": "# evidence\n", "feat-cur/def5678/shot.png": "png",
	} {
		p := filepath.Join(root, f)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	exists := func(p string) bool { _, err := os.Lstat(p); return err == nil }
	t.Chdir(dir)
	var stdout, stderr bytes.Buffer
	code := run([]string{"evidence", "prune"}, &stdout, &stderr)
	out := stdout.String()
	for _, want := range []string{
		"prune feat-done (121 B): feat/done merged into main\n      104 B: 1 media file and 1 scratch folder; keeps 17 B of text\n",
		"keep feat-cur (14 B): current branch feat/cur\n",
		"Would delete the media and scratch of 1 folder, 104 B; run with --yes to delete.\n",
	} {
		if code != 0 || !strings.Contains(out, want) {
			t.Errorf("dry run: exit %d, stdout %q lacks %q, stderr %q", code, out, want, stderr.String())
		}
	}
	if !exists(filepath.Join(done, "shot.png")) || !exists(filepath.Join(done, "scratch")) {
		t.Error("dry run deleted media or scratch")
	}
	stdout.Reset()
	if code := run([]string{"evidence", "prune", "--yes", "--older-than", "7"}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "Deleted the media and scratch of 1 folder, 104 B.") {
		t.Errorf("--yes: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
	if exists(filepath.Join(done, "shot.png")) || exists(filepath.Join(done, "scratch")) || !exists(filepath.Join(done, "evidence.md")) || !exists(filepath.Join(done, "pr-block.md")) {
		t.Error("--yes must delete feat-done's media and scratch and keep its evidence.md and pr-block.md")
	}
	if !exists(filepath.Join(root, "feat-cur", "def5678", "shot.png")) {
		t.Error("--yes touched feat-cur")
	}
	stdout.Reset()
	if code := run([]string{"evidence", "prune", "--all"}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "remove feat-done (17 B): feat/done merged into main\n") || !strings.Contains(stdout.String(), "Would delete 1 whole folder, 17 B; run with --yes to delete.") || !exists(done) {
		t.Errorf("--all dry run: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
	stdout.Reset()
	if code := run([]string{"evidence", "prune", "--all", "--yes"}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "Deleted 1 whole folder, 17 B.") {
		t.Errorf("--all --yes: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
	if exists(filepath.Join(root, "feat-done")) || !exists(filepath.Join(root, "feat-cur", "def5678", "shot.png")) {
		t.Error("--all --yes must remove feat-done whole and leave feat-cur")
	}
	for _, args := range [][]string{{"evidence", "prune", "--older-than", "soon"}, {"evidence", "prune", "--older-than"}, {"evidence", "prune", "extra"}} {
		stderr.Reset()
		if code := run(args, &stdout, &stderr); code != 2 || !strings.Contains(stderr.String(), "bushi evidence prune [--yes] [--all] [--older-than <days>]") {
			t.Errorf("%v: exit %d, stderr %q", args, code, stderr.String())
		}
	}
	stderr.Reset()
	if code := run([]string{"evidence", "prune", "--repo", t.TempDir()}, &stdout, &stderr); code != 2 || !strings.Contains(stderr.String(), "not in a git repository") {
		t.Errorf("outside a repository: exit %d, stderr %q", code, stderr.String())
	}
}

func TestEvidencePruneClosed(t *testing.T) {
	dir := t.TempDir()
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"}, {"commit", "-q", "--allow-empty", "-m", "base"},
		{"remote", "add", "origin", "https://example.invalid/r.git"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@e", "-c", "user.name=t"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	shot := filepath.Join(dir, ".git", "bushi", "evidence", "feat-dropped", "abc1234", "shot.png")
	if err := os.MkdirAll(filepath.Dir(shot), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(shot, []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}
	// A fake gh on PATH, so the test never reaches a forge.
	bin := t.TempDir()
	script := "#!/bin/sh\nprintf '%s' '[{\"number\":9,\"state\":\"CLOSED\",\"headRefName\":\"feat/dropped\",\"headRefOid\":\"abc\",\"isCrossRepository\":false}]'\n"
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"evidence", "prune", "--repo", dir}, "keep feat-dropped (3 B): PR #9 closed without merging; --closed removes it\n"},
		{[]string{"evidence", "prune", "--closed", "--repo", dir}, "prune feat-dropped (3 B): PR #9 closed without merging\n"},
	} {
		var stdout, stderr bytes.Buffer
		code := run(c.args, &stdout, &stderr)
		if out := stdout.String(); code != 0 || !strings.Contains(out, c.want) || !strings.Contains(out, "Pull request states: read from gh, 1 pull requests.\n") {
			t.Errorf("%v: exit %d, stdout %q, stderr %q", c.args, code, out, stderr.String())
		}
	}
	if _, err := os.Stat(shot); err != nil {
		t.Errorf("a dry run deleted %s: %v", shot, err)
	}
}

func TestTaskCheckWarnsBelowTheCheckKindFloor(t *testing.T) {
	dir := t.TempDir()
	gitIn := func(args ...string) string {
		out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@e", "-c", "user.name=t"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	gitIn("init", "-q", "-b", "main")
	gitIn("commit", "-q", "--allow-empty", "-m", "base")
	base := gitIn("rev-parse", "--short", "HEAD")
	gitIn("switch", "-q", "-c", "feat/good")
	if err := os.MkdirAll(filepath.Join(dir, "skills", "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "skills", "x", "SKILL.md"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn("add", "skills")
	gitIn("commit", "-q", "-m", "feat: skill")
	tasks := filepath.Join(dir, ".bushi", "tasks")
	if err := os.MkdirAll(tasks, 0o755); err != nil {
		t.Fatal(err)
	}
	doc := "---\ntask: good\nbranch: feat/good\nbase: main\nbase-commit: " + base + "\ntest: go test ./...\ncreated: 2026-11-28\nbudget: 400\nbudget-source: default\nforecast:\ndelivery:\nslices:\n---\n\nGoal.\n\n## Specs\n\n- S1 [test]: words\n\n## Scope\n\n- In: S1.\n\n## Tasks\n\n- [ ] T1 S1 good: do it. Route: inline.\n\n## Notes\n\n## Log\n\n- L1 2026-11-28 user: words\n"
	if err := os.WriteFile(filepath.Join(tasks, "good.md"), []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"task", "check"}, &stdout, &stderr); code != 0 || !strings.Contains(stderr.String(), "changes instruction text (skills/x/SKILL.md) but no spec is [walk]") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
}

func TestTaskCheck(t *testing.T) {
	dir := t.TempDir()
	tasks := filepath.Join(dir, ".bushi", "tasks")
	if err := os.MkdirAll(tasks, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	valid := "---\ntask: good\nbranch: feat/good\nbase: main\nbase-commit: b850a76\ntest: go test ./...\ncreated: 2026-11-28\nbudget: 400\nbudget-source: default\nforecast:\ndelivery:\nslices:\n---\n\nGoal.\n\n## Specs\n\n- S1 [test]: words\n\n## Scope\n\n- In: S1.\n\n## Tasks\n\n- [ ] T1 S1 good: do it. Route: inline.\n\n## Notes\n\n## Log\n\n- L1 2026-11-28 user: words\n"
	if err := os.WriteFile(filepath.Join(tasks, "good.md"), []byte(valid), 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"task", "check"}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "good.md: ok") || stderr.Len() != 0 {
		t.Fatalf("valid document: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
	bad := strings.NewReplacer("task: good", "task: bad", "branch: feat/good", "branch: feat/bad").Replace(valid)
	bad = strings.Replace(bad, " Route: inline.", "", 1)
	if err := os.WriteFile(filepath.Join(tasks, "bad.md"), []byte(bad), 0o644); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"task", "check"}, &stdout, &stderr); code != 1 || !strings.Contains(stderr.String(), "bad.md") || !strings.Contains(stderr.String(), "Route: <inline|delegated>.") {
		t.Fatalf("invalid document: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"task", "check", filepath.Join(tasks, "good.md")}, &stdout, &stderr); code != 0 || strings.Contains(stdout.String(), "bad.md") {
		t.Fatalf("one path: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
}

func TestHooksQuietUnderPi(t *testing.T) {
	configDir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", configDir)
	saved := maps.Clone(hooks)
	t.Cleanup(func() { hooks = saved })
	called := map[string]int{}
	for event := range saved {
		hooks[event] = func(_ io.Reader, w io.Writer) error {
			called[event]++
			_, err := io.WriteString(w, "{}")
			return err
		}
	}
	var stdout, stderr bytes.Buffer
	t.Setenv("PI_CODING_AGENT", "true")
	for event := range saved {
		if code := run([]string{"hook", event}, &stdout, &stderr); code != 0 || stdout.Len() != 0 || called[event] != 0 {
			t.Errorf("%s under Pi: exit %d, stdout %q, handler calls %d; want 0, empty, 0", event, code, stdout.String(), called[event])
		}
		stdout.Reset()
	}
	t.Setenv("PI_CODING_AGENT", "")
	for event := range saved {
		if code := run([]string{"hook", event}, &stdout, &stderr); code != 0 || stdout.String() != "{}" || called[event] != 1 {
			t.Errorf("%s outside Pi: exit %d, stdout %q, handler calls %d; want 0, {}, 1", event, code, stdout.String(), called[event])
		}
		stdout.Reset()
	}
}

func TestRealHookWritesNoStateUnderPi(t *testing.T) {
	configDir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", configDir)
	t.Setenv("PI_CODING_AGENT", "true")
	saved := stdin
	t.Cleanup(func() { stdin = saved })
	stdin = strings.NewReader(`{"session_id":"s1","cwd":"/tmp","prompt":"hello"}`)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"hook", "user-prompt-submit"}, &stdout, &stderr); code != 0 || stdout.Len() != 0 {
		t.Fatalf("user-prompt-submit under Pi: exit %d, stdout %q", code, stdout.String())
	}
	entries, err := os.ReadDir(configDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Errorf("config dir holds %d entries under Pi, want none", len(entries))
	}
}

func TestHookFailsOpen(t *testing.T) {
	configDir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", configDir)
	t.Setenv("PI_CODING_AGENT", "")
	saved := hooks["post-tool-use"]
	t.Cleanup(func() { hooks["post-tool-use"] = saved })
	hooks["post-tool-use"] = func(io.Reader, io.Writer) error { panic("boom") }
	var stdout, stderr bytes.Buffer
	if code := run([]string{"hook", "post-tool-use"}, &stdout, &stderr); code != 0 || stdout.Len() != 0 {
		t.Fatalf("panicking hook: exit %d, stdout %q", code, stdout.String())
	}
	hooks["post-tool-use"] = func(_ io.Reader, w io.Writer) error { io.WriteString(w, "{partial"); return errors.New("failed") }
	if code := run([]string{"hook", "post-tool-use"}, &stdout, &stderr); code != 0 || stdout.Len() != 0 {
		t.Fatalf("failing hook: exit %d, stdout %q", code, stdout.String())
	}
	run([]string{"hook", "retired-event"}, &stdout, &stderr)
	lines, err := hooklog.Since(configDir, time.Time{})
	if err != nil {
		t.Fatal(err)
	}
	if len(lines) != 2 || !strings.Contains(lines[0], "post-tool-use panic: boom") || !strings.Contains(lines[1], "post-tool-use failed") {
		t.Errorf("hook log = %q, want the panic and the error, not the retired event", lines)
	}
}

func TestTaskNewRefusesAnArchivedName(t *testing.T) {
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"-c", "user.email=t@e", "-c", "user.name=t", "commit", "-q", "--allow-empty", "-m", "base"}, {"switch", "-q", "-c", "feat/x"}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	if err := os.MkdirAll(filepath.Join(dir, ".bushi", "tasks", "archive", "x"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"task", "new", "x"}, &stdout, &stderr); code != 1 || !strings.Contains(stderr.String(), "pick another name") || !strings.Contains(stderr.String(), ".bushi/tasks/archive/x/") {
		t.Errorf("task new of an archived name: exit %d, stderr %q", code, stderr.String())
	}
	stderr.Reset()
	if code := run([]string{"task", "new", "y"}, &stdout, &stderr); code != 0 {
		t.Errorf("task new of a free name: exit %d, stderr %q", code, stderr.String())
	}
}

func TestTaskStatus(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"-c", "user.email=t@e", "-c", "user.name=t", "commit", "-q", "--allow-empty", "-m", "base"}, {"switch", "-q", "-c", "feat/x"}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	t.Chdir(dir)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"task", "status"}, &stdout, &stderr); code != 2 || !strings.Contains(stderr.String(), "no task document") {
		t.Fatalf("without a document: exit %d, stderr %q", code, stderr.String())
	}
	if code := run([]string{"task", "new", "x"}, &stdout, &stderr); code != 0 {
		t.Fatalf("task new: exit %d, stderr %q", code, stderr.String())
	}
	stdout.Reset()
	if code := run([]string{"task", "status"}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "tasks: 0 of 0 done") || !strings.Contains(stdout.String(), "check: ok, ") {
		t.Errorf("unfilled scaffold: exit %d, stdout %q", code, stdout.String())
	}
	stdout.Reset()
	if code := run([]string{"task", "compact", "x"}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), filepath.Join(".bushi", "tasks", "x.md")+": nothing to compact") {
		t.Errorf("compact by name: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
	if err := os.WriteFile(filepath.Join(dir, ".bushi", "tasks", "x.md"), []byte("broken"), 0o644); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	if code := run([]string{"task", "status", filepath.Join(".bushi", "tasks", "x.md")}, &stdout, &stderr); code != 1 || !strings.Contains(stdout.String(), "1 error (run bushi task check)") {
		t.Errorf("invalid document: exit %d, stdout %q", code, stdout.String())
	}
}

func TestTaskStatusCountsTheWarningsTaskCheckReports(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	dir := t.TempDir()
	git := func(args ...string) {
		if out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@e", "-c", "user.name=t"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	git("init", "-q", "-b", "main")
	git("commit", "-q", "--allow-empty", "-m", "base")
	git("switch", "-q", "-c", "feat/x")
	t.Chdir(dir)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"task", "new", "x"}, &stdout, &stderr); code != 0 {
		t.Fatalf("task new: exit %d, stderr %q", code, stderr.String())
	}
	doc := filepath.Join(dir, ".bushi", "tasks", "x.md")
	src, err := os.ReadFile(doc)
	if err != nil {
		t.Fatal(err)
	}
	src = []byte(strings.Replace(strings.Replace(string(src), "## Specs\n", "## Specs\n\n- S1 [test]: \"greet\"\n", 1), "## Tasks\n", "## Tasks\n\n- [ ] T1 S1 greet: greet. Route: inline.\n", 1))
	if err := os.WriteFile(doc, src, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "skills", "greeter"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "skills", "greeter", "SKILL.md"), []byte("Say hello.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("add", "skills")
	git("commit", "-q", "-m", "feat: greeter skill")
	stdout.Reset()
	stderr.Reset()
	run([]string{"task", "check"}, &stdout, &stderr)
	check := stdout.String() + stderr.String()
	n := strings.Count(check, "warning: ")
	if !strings.Contains(check, "no spec is [walk]") {
		t.Fatalf("task check lacks the floor warning: %q", check)
	}
	stdout.Reset()
	if code := run([]string{"task", "status"}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), fmt.Sprintf("check: ok, %d warnings", n)) {
		t.Errorf("task status: exit %d, stdout %q, want %d warnings as task check reports", code, stdout.String(), n)
	}
}

func TestTaskCommandsReportAnUnreadableConfig(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	configDir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", configDir)
	if err := os.MkdirAll(filepath.Join(configDir, "bushi"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(configDir, "bushi", "config.json"), []byte(`{"schema": 1,`), 0o644); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"-c", "user.email=t@e", "-c", "user.name=t", "commit", "-q", "--allow-empty", "-m", "base"}, {"switch", "-q", "-c", "feat/x"}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	t.Chdir(dir)
	warning := "bushi: config is invalid: "
	for _, args := range [][]string{{"task", "new", "x"}, {"task", "check"}, {"task", "check", filepath.Join(".bushi", "tasks", "x.md")}, {"task", "status"}} {
		var stdout, stderr bytes.Buffer
		code := run(args, &stdout, &stderr)
		if code != 0 || strings.Count(stderr.String(), warning) != 1 || !strings.Contains(stderr.String(), filepath.Join(configDir, "bushi", "config.json")+": unexpected end of JSON input; using the default limits") {
			t.Errorf("%v: exit %d, stdout %q, stderr %q", args, code, stdout.String(), stderr.String())
		}
	}
}

func TestRisk(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	dir := t.TempDir()
	gitIn := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@e", "-c", "user.name=t"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	gitIn("init", "-q", "-b", "main")
	gitIn("commit", "-q", "--allow-empty", "-m", "base")
	gitIn("switch", "-q", "-c", "feat/x")
	t.Chdir(dir)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"risk"}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "no high-risk paths") {
		t.Fatalf("clean branch: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
	if err := os.MkdirAll(filepath.Join(dir, "db", "migrations"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "db", "migrations", "001.sql"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	if code := run([]string{"risk"}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "Risk: item 1 (migration: db/migrations/001.sql)") || !strings.Contains(stdout.String(), "Risk: item 5 (dependency manifest: go.mod)") {
		t.Fatalf("migration and manifest: exit %d, stdout %q", code, stdout.String())
	}
	stdout.Reset()
	if code := run([]string{"risk", "--base", "HEAD"}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "item 1") {
		t.Fatalf("--base: exit %d, stdout %q", code, stdout.String())
	}
}

func TestRiskUnverifiedListsTheCommitsAndBaselineAVerifierTakes(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	git("init", "-q", "-b", "main")
	git("config", "user.email", "t@e")
	git("config", "user.name", "t")
	git("commit", "-q", "--allow-empty", "-m", "base")
	base := git("rev-parse", "--short", "HEAD")
	git("switch", "-q", "-c", "feat/x")
	if err := os.WriteFile(filepath.Join(dir, "auth.go"), []byte("package x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	git("add", "auth.go")
	git("commit", "-q", "-m", "feat: check the token")
	head := git("rev-parse", "--short", "HEAD")
	t.Chdir(dir)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"risk", "--unverified"}, &stdout, &stderr); code != 0 || stdout.String() != "baseline "+base+"\n"+head+" feat: check the token (item 2)\n" {
		t.Fatalf("unverified commit: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
	full := git("rev-parse", "HEAD")
	state := filepath.Join(git("rev-parse", "--path-format=absolute", "--git-common-dir"), "bushi", "verifier.json")
	if err := os.MkdirAll(filepath.Dir(state), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(state, []byte(`{"verdicts":[{"head":"`+full+`","pass":true}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	if code := run([]string{"risk", "--unverified"}, &stdout, &stderr); code != 0 || stdout.String() != "no unverified high-risk commits since "+head+"\n" {
		t.Fatalf("after a pass: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
	stdout.Reset()
	if code := run([]string{"risk", "--unverified", "x"}, &stdout, &stderr); code != 2 {
		t.Fatalf("extra argument: exit %d, stdout %q", code, stdout.String())
	}
}

func TestRiskAnswersOnAnOrphanBranch(t *testing.T) {
	dir := t.TempDir()
	gitIn := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@e", "-c", "user.name=t"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	gitIn("init", "-q", "-b", "main")
	gitIn("commit", "-q", "--allow-empty", "-m", "base")
	gitIn("checkout", "-q", "--orphan", "orph")
	if err := os.WriteFile(filepath.Join(dir, "auth.go"), []byte("package x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn("add", "auth.go")
	t.Chdir(dir)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"risk"}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "Risk: item 2 (auth: auth.go)") {
		t.Fatalf("orphan branch: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
}

func TestRiskAnswersBeforeTheFirstCommit(t *testing.T) {
	dir := t.TempDir()
	if out, err := exec.Command("git", "-C", dir, "init", "-q", "-b", "main").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	if err := os.WriteFile(filepath.Join(dir, "auth.go"), []byte("package x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if out, err := exec.Command("git", "-C", dir, "add", "auth.go").CombinedOutput(); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	t.Chdir(dir)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"risk"}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "Risk: item 2 (auth: auth.go)") {
		t.Fatalf("unborn HEAD: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
}

func TestNoArgumentsOpenTheTUIOnlyOnATerminal(t *testing.T) {
	for _, tt := range []struct {
		name             string
		stdinTTY, outTTY bool
		wantTUI          bool
	}{
		{"both terminals", true, true, true},
		{"piped output", true, false, false},
		{"piped input", false, true, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			prevIn, prevOut, prevTUI := stdinIsTerminal, stdoutIsTerminal, runTUI
			t.Cleanup(func() { stdinIsTerminal, stdoutIsTerminal, runTUI = prevIn, prevOut, prevTUI })
			stdinIsTerminal = func() bool { return tt.stdinTTY }
			stdoutIsTerminal = func() bool { return tt.outTTY }
			opened := false
			runTUI = func(stdout, stderr io.Writer) int { opened = true; return 7 }
			var stdout, stderr bytes.Buffer
			code := run(nil, &stdout, &stderr)
			if opened != tt.wantTUI {
				t.Fatalf("TUI opened %v, want %v", opened, tt.wantTUI)
			}
			if tt.wantTUI && code != 7 {
				t.Errorf("exit %d, want the TUI's 7", code)
			}
			if !tt.wantTUI && (code != 0 || !strings.Contains(stdout.String(), "Usage: bushi <command>")) {
				t.Errorf("exit %d, stdout %q, want usage and 0", code, stdout.String())
			}
		})
	}
}

func TestTrialAnalyze(t *testing.T) {
	dir := t.TempDir()
	good := filepath.Join(dir, "good.jsonl")
	bad := filepath.Join(dir, "bad.jsonl")
	if err := os.WriteFile(good, []byte(`{"type":"user","sessionId":"s1","message":{"content":"hi"}}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bad, []byte(`{"type":"assistant","sessionId":"s1","madeBy":"model","message":{}}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	want := "session s1: 0 commits\n  high-risk commits (echo declaration or Risk trailer): 0; not found in git: 0; bushi-verifier launches: 0\n  stops: 0; with open tasks in the task document: 0; before any task document: 0\n  hook blocks: 0; of them commits denied for staging in the same command: 0\n  mem_save calls: 0\n  compactions: 0; followed by an edit: 0; task document read before it: 0; next task named after it: 0, the task document's next task: 0\n  checkpoints logged: 0; turn ended before the next edit or commit: 0\n  contamination: 0\n  spend, main thread: 0 API calls; input 0, cache write 0, cache read 0, output 0 tokens\n  spend, subagents: 0 API calls; input 0, cache write 0, cache read 0, output 0 tokens\n  active time: 0s\n"
	if code := run([]string{"trial", "analyze", good}, &stdout, &stderr); code != 0 || stdout.String() != want {
		t.Errorf("good transcript: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
	stdout.Reset()
	if code := run([]string{"trial", "analyze", bad}, &stdout, &stderr); code != 1 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "message.usage") {
		t.Errorf("unknown field: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
	stdout.Reset()
	if code := run([]string{"trial", "compare", good, good}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "commits                              0    0    +0\n") {
		t.Errorf("compare: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
	stderr.Reset()
	if code := run([]string{"trial", "compare", good, bad}, &stdout, &stderr); code != 1 || !strings.Contains(stderr.String(), "bad.jsonl") {
		t.Errorf("compare with an unknown field: exit %d, stderr %q", code, stderr.String())
	}
	stderr.Reset()
	if code := run([]string{"trial"}, &stdout, &stderr); code != 2 || !strings.Contains(stderr.String(), "trial compare <a.jsonl> <b.jsonl>") {
		t.Errorf("no subcommand: exit %d, stderr %q", code, stderr.String())
	}
}

func TestTrialCompareRuns(t *testing.T) {
	dir := t.TempDir()
	line := []byte(`{"type":"user","sessionId":"s1","message":{"content":"hi"}}` + "\n")
	for _, run := range []string{"a/r1", "a/r2", "b/r1"} {
		if err := os.MkdirAll(filepath.Join(dir, run), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, run, "transcript.jsonl"), line, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(dir, "a", "aborted"), 0o755); err != nil {
		t.Fatal(err)
	}
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"trial", "compare", "--runs", a, b}, &stdout, &stderr); code != 0 || !strings.HasPrefix(stdout.String(), "runs: a 2, b 1\n") || !strings.Contains(stdout.String(), "commits                         0         0      0         0      n/a  n/a           1.000\n") || stderr.String() != "bushi trial compare: skipped "+filepath.Join(a, "aborted")+": no transcript.jsonl\n" {
		t.Errorf("two sets: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"trial", "compare", "--runs", a, filepath.Join(a, "aborted")}, &stdout, &stderr); code != 1 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "no run directory holds transcript.jsonl") {
		t.Errorf("a set without runs: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
	stderr.Reset()
	if code := run([]string{"trial", "compare", "--runs", a, filepath.Join(dir, "missing")}, &stdout, &stderr); code != 2 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "missing") {
		t.Errorf("a missing set: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
	for _, args := range [][]string{{"trial", "compare", "--runs", a}, {"trial", "compare", "--runs", a, b, b}, {"trial"}} {
		stderr.Reset()
		if code := run(args, &stdout, &stderr); code != 2 || !strings.Contains(stderr.String(), "trial compare --runs <dir-a> <dir-b>") {
			t.Errorf("%q: exit %d, stderr %q", args, code, stderr.String())
		}
	}
}

func TestTrialCompareRunsPrices(t *testing.T) {
	dir := t.TempDir()
	// a's run costs 1 * 2 + 1 * 10 = 12 USD; b's 2 * 2 = 4 USD, its output tokens missing.
	transcripts := map[string]string{
		"a/r1": `{"type":"assistant","sessionId":"s1","message":{"id":"x1","model":"m1","usage":{"input_tokens":1000000,"cache_creation_input_tokens":0,"cache_read_input_tokens":0,"output_tokens":1000000},"content":[]}}`,
		"b/r1": `{"type":"assistant","sessionId":"s1","message":{"id":"x1","model":"m1","usage":{"input_tokens":2000000,"cache_creation_input_tokens":0,"cache_read_input_tokens":0},"content":[]}}`,
	}
	for run, line := range transcripts {
		if err := os.MkdirAll(filepath.Join(dir, run), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, run, "transcript.jsonl"), []byte(line+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	files := map[string]string{
		"prices.json":    `{"m1": {"input": 2, "cache_write": 2.5, "cache_read": 0.2, "output": 10}}`,
		"other.json":     `{"m2": {"input": 2, "cache_write": 2.5, "cache_read": 0.2, "output": 10}}`,
		"malformed.json": `{"m1": {"input": 2,`,
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	a, b := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	prices := filepath.Join(dir, "prices.json")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"trial", "compare", "--runs", a, b}, &stdout, &stderr); code != 0 || strings.Contains(stdout.String(), "cost") || stderr.Len() != 0 {
		t.Errorf("without --prices: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
	without := stdout.String()
	stdout.Reset()
	if code := run([]string{"trial", "compare", "--runs", a, b, "--prices", prices}, &stdout, &stderr); code != 0 ||
		stdout.String() != without+"cost (USD)                      12.00     0.00   4.00      0.00   0.33  [0.33, 0.33]  1.000\n"+
			"explorer cost (USD)             0.00      0.00   0.00      0.00   n/a   n/a           1.000\n" ||
		stderr.String() != "bushi trial compare: output tokens missing on 0 calls in a and 1 in b; their cost counts no output\n" {
		t.Errorf("with --prices: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
	for _, c := range []struct{ name, file, want string }{
		{"unknown model", filepath.Join(dir, "other.json"), "m1"},
		{"malformed", filepath.Join(dir, "malformed.json"), ""},
		{"missing", filepath.Join(dir, "missing.json"), ""},
	} {
		stdout.Reset()
		stderr.Reset()
		if code := run([]string{"trial", "compare", "--runs", a, b, "--prices", c.file}, &stdout, &stderr); code != 1 || stdout.Len() != 0 || !strings.Contains(stderr.String(), c.file) || !strings.Contains(stderr.String(), c.want) {
			t.Errorf("%s: exit %d, stdout %q, stderr %q", c.name, code, stdout.String(), stderr.String())
		}
	}
	x := filepath.Join(a, "r1", "transcript.jsonl")
	for _, args := range [][]string{{"trial", "compare", x, x, "--prices", prices}, {"trial", "analyze", x, "--prices", prices}, {"trial", "compare", "--runs", a, b, "--prices"}} {
		stdout.Reset()
		stderr.Reset()
		if code := run(args, &stdout, &stderr); code != 2 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "trial compare --runs <dir-a> <dir-b> [--prices <file>]") {
			t.Errorf("%q: exit %d, stdout %q, stderr %q", args, code, stdout.String(), stderr.String())
		}
	}
}

func TestAnalysisNew(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	dir := t.TempDir()
	for _, args := range [][]string{{"init", "-q", "-b", "main"}, {"-c", "user.email=t@e", "-c", "user.name=t", "commit", "-q", "--allow-empty", "-m", "base"}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	t.Chdir(dir)
	var stdout, stderr bytes.Buffer
	want := filepath.Join(".bushi", "analysis", "export-csv.md")
	if code := run([]string{"analysis", "new", "export-csv"}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "wrote ") || !strings.HasSuffix(strings.TrimSpace(stdout.String()), want) || stderr.Len() != 0 {
		t.Fatalf("first run: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
	stdout.Reset()
	if code := run([]string{"analysis", "new", "export-csv"}, &stdout, &stderr); code != 1 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "bushi analysis new: an analysis with this name already exists") {
		t.Errorf("second run: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
	stderr.Reset()
	if code := run([]string{"analysis", "new", "export"}, &stdout, &stderr); code != 1 || !strings.Contains(stderr.String(), "2-3 lowercase words") {
		t.Errorf("one word: exit %d, stderr %q", code, stderr.String())
	}
	stderr.Reset()
	if code := run([]string{"task", "new", "export-csv"}, &stdout, &stderr); code != 1 || !strings.Contains(stderr.String(), "the current branch is the base branch") {
		t.Errorf("task new on the base branch: exit %d, stderr %q", code, stderr.String())
	}
	sub := filepath.Join(dir, "sub")
	if err := os.Mkdir(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(sub)
	if code := run([]string{"analysis", "new", "from-sub"}, &stdout, &stderr); code != 0 {
		t.Errorf("from a subdirectory: exit %d, stderr %q", code, stderr.String())
	}
	if _, err := os.Stat(filepath.Join(dir, ".bushi", "analysis", "from-sub.md")); err != nil {
		t.Errorf("from a subdirectory: not at the repository root: %v", err)
	}
	if err := os.RemoveAll(filepath.Join(dir, ".bushi", "analysis")); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".bushi", "analysis"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	stderr.Reset()
	if code := run([]string{"analysis", "new", "export-csv"}, &stdout, &stderr); code != 1 || !strings.Contains(stderr.String(), "not a directory") {
		t.Errorf("analysis dir is a file: exit %d, stderr %q", code, stderr.String())
	}
}

func TestHelpAfterACommandPrintsUsage(t *testing.T) {
	for _, args := range [][]string{{"task", "--help"}, {"task", "new", "-h"}, {"analysis", "--help"}, {"config", "--help"}, {"trial", "analyze", "--help"}, {"doctor", "--help"}, {"install", "-h"}, {"upgrade", "--help"}, {"risk", "--help"}} {
		var stdout, stderr strings.Builder
		if code := run(args, &stdout, &stderr); code != 0 || !strings.HasPrefix(stdout.String(), "Usage: bushi") || stderr.Len() != 0 {
			t.Errorf("%v: exit %d, stdout %.40q, stderr %q", args, code, stdout.String(), stderr.String())
		}
	}
}

func TestThreadIsAnUnknownCommand(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Chdir(t.TempDir())
	stubTerminal(t, false, "")
	for _, args := range [][]string{{"thread"}, {"thread", "start", "1"}} {
		var stdout, stderr strings.Builder
		code := run(args, &stdout, &stderr)
		if code != 2 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "bushi: unknown command \"thread\"") {
			t.Errorf("%v: exit %d, stdout %q, stderr %q", args, code, stdout.String(), stderr.String())
		}
		if strings.Contains(stderr.String(), "thread start") {
			t.Errorf("%v: usage still names a thread command: %q", args, stderr.String())
		}
	}
}

func TestEvidencePruneFallsBackWhenGhFails(t *testing.T) {
	dir := t.TempDir()
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"}, {"commit", "-q", "--allow-empty", "-m", "base"},
		{"remote", "add", "origin", "https://example.invalid/r.git"},
		{"checkout", "-q", "-b", "feat/squash"}, {"commit", "-q", "--allow-empty", "-m", "squash"},
		{"checkout", "-q", "main"}, {"merge", "-q", "--squash", "feat/squash"}, {"commit", "-q", "--allow-empty", "-m", "squashed"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@e", "-c", "user.name=t"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	root := filepath.Join(dir, ".git", "bushi", "evidence")
	old := time.Now().Add(-40 * 24 * time.Hour)
	for _, f := range []string{"feat-squash", "gone-old"} {
		shot := filepath.Join(root, f, "abc1234", "shot.png")
		if err := os.MkdirAll(filepath.Dir(shot), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(shot, []byte("png"), 0o644); err != nil {
			t.Fatal(err)
		}
		for _, p := range []string{shot, filepath.Dir(shot), filepath.Join(root, f)} {
			if err := os.Chtimes(p, old, old); err != nil {
				t.Fatal(err)
			}
		}
	}
	for name, script := range map[string]string{
		"exits 1":  "#!/bin/sh\nexit 1\n",
		"not json": "#!/bin/sh\necho 'not json'\n",
	} {
		// A fake gh on PATH, so the test never reaches a forge.
		bin := t.TempDir()
		if err := os.WriteFile(filepath.Join(bin, "gh"), []byte(script), 0o755); err != nil {
			t.Fatal(err)
		}
		t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
		var stdout, stderr bytes.Buffer
		code := run([]string{"evidence", "prune", "--repo", dir}, &stdout, &stderr)
		out := stdout.String()
		for _, want := range []string{
			"Pull request states: not read (", "git and age decide",
			"keep feat-squash (3 B): feat/squash not merged into main\n",
			"prune gone-old (3 B): branch gone, last written 40 days ago (older than 30 days)\n",
		} {
			if code != 0 || !strings.Contains(out, want) {
				t.Errorf("gh %s: exit %d, stdout %q lacks %q, stderr %q", name, code, out, want, stderr.String())
			}
		}
	}
	for _, f := range []string{"feat-squash", "gone-old"} {
		if _, err := os.Stat(filepath.Join(root, f, "abc1234", "shot.png")); err != nil {
			t.Errorf("a dry run deleted %s: %v", f, err)
		}
	}
}

func TestEvidencePruneOnEveryKindOfFolder(t *testing.T) {
	dir := t.TempDir()
	tree := filepath.Join(t.TempDir(), "tree")
	gitIn := func(args ...string) string {
		out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@e", "-c", "user.name=t"}, args...)...).CombinedOutput()
		if err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
		return strings.TrimSpace(string(out))
	}
	for _, args := range [][]string{
		{"init", "-q", "-b", "main"}, {"commit", "-q", "--allow-empty", "-m", "base"},
		{"remote", "add", "origin", "https://example.invalid/r.git"},
		{"checkout", "-q", "-b", "feat/merged"}, {"commit", "-q", "--allow-empty", "-m", "merged"},
		{"checkout", "-q", "-b", "feat/squash", "main"}, {"commit", "-q", "--allow-empty", "-m", "squash"},
		{"checkout", "-q", "-b", "feat/unmerged", "main"}, {"commit", "-q", "--allow-empty", "-m", "unmerged"},
		{"checkout", "-q", "-b", "feat/ff", "main"}, {"commit", "-q", "--allow-empty", "-m", "ff"},
		{"checkout", "-q", "main"}, {"merge", "-q", "--ff-only", "feat/ff"},
		{"merge", "-q", "--no-ff", "-m", "merge feat/merged", "feat/merged"},
		{"merge", "-q", "--squash", "feat/squash"}, {"commit", "-q", "--allow-empty", "-m", "squashed"},
		{"branch", "feat/tree"}, {"worktree", "add", "-q", tree, "feat/tree"},
		{"checkout", "-q", "-b", "feat/cur"},
	} {
		gitIn(args...)
	}
	root := filepath.Join(dir, ".git", "bushi", "evidence")
	folder := func(name string, media bool, days int) {
		files := map[string]string{"abc1234/evidence.md": "# e\n"}
		if media {
			files["abc1234/shot.png"] = "png"
		}
		for f, body := range files {
			p := filepath.Join(root, name, f)
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		when := time.Now().Add(-time.Duration(days) * 24 * time.Hour)
		err := filepath.WalkDir(filepath.Join(root, name), func(p string, _ os.DirEntry, err error) error {
			if err != nil {
				return err
			}
			return os.Chtimes(p, when, when)
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, f := range []string{"feat-merged", "feat-squash", "feat-unmerged", "feat-ff", "feat-tree", "feat-cur", "main", "gone-old", "gone-open"} {
		folder(f, true, 40)
	}
	folder("gone-young", true, 5)
	folder("gone-text", false, 40)
	if err := os.WriteFile(filepath.Join(root, ".DS_Store"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(t.TempDir(), filepath.Join(root, "gone-link")); err != nil {
		t.Fatal(err)
	}
	// A fake gh on PATH, so the test never reaches a forge.
	bin := t.TempDir()
	prs := fmt.Sprintf(`[{"number":1,"state":"MERGED","headRefName":"feat/squash","headRefOid":"%s","isCrossRepository":false},`+
		`{"number":2,"state":"OPEN","headRefName":"gone-open","headRefOid":"abc","isCrossRepository":false},`+
		`{"number":3,"state":"CLOSED","headRefName":"feat/unmerged","headRefOid":"%s","isCrossRepository":false}]`,
		gitIn("rev-parse", "feat/squash"), gitIn("rev-parse", "feat/unmerged"))
	if err := os.WriteFile(filepath.Join(bin, "gh"), []byte("#!/bin/sh\nprintf '%s' '"+prs+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	realRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		t.Fatal(err)
	}
	realTree, err := filepath.EvalSymlinks(tree)
	if err != nil {
		t.Fatal(err)
	}
	listing := func(unmerged, total string) string {
		return "Evidence folders under " + realRoot + ":\n" +
			"Pull request states: read from gh, 3 pull requests.\n" +
			"  keep .DS_Store (0 B): not a folder\n" +
			"  keep feat-cur (7 B): current branch feat/cur\n" +
			"  keep feat-ff (7 B): feat/ff has no commits beyond main\n" +
			"  prune feat-merged (7 B): feat/merged merged into main\n" +
			"      3 B: 1 media file and 0 scratch folders; keeps 4 B of text\n" +
			"  prune feat-squash (7 B): PR #1 merged\n" +
			"      3 B: 1 media file and 0 scratch folders; keeps 4 B of text\n" +
			"  keep feat-tree (7 B): checked out in worktree " + realTree + "\n" +
			unmerged +
			"  refused gone-link (0 B): symlink, not followed\n" +
			"  prune gone-old (7 B): branch gone, last written 40 days ago (older than 30 days)\n" +
			"      3 B: 1 media file and 0 scratch folders; keeps 4 B of text\n" +
			"  keep gone-open (7 B): PR #2 open\n" +
			"  keep gone-text (4 B): branch gone, last written 40 days ago (older than 30 days); no media or scratch left\n" +
			"  keep gone-young (7 B): branch gone, last written 5 days ago (not older than 30 days)\n" +
			"  keep main (7 B): default branch main\n" +
			"Would delete the media and scratch of " + total + "; run with --yes to delete.\n"
	}
	for _, c := range []struct {
		args           []string
		code           int
		stdout, stderr string
	}{
		{nil, 0, listing("  keep feat-unmerged (7 B): PR #3 closed without merging; --closed removes it\n", "3 folders, 9 B"), ""},
		{[]string{"--closed"}, 0, listing("  prune feat-unmerged (7 B): PR #3 closed without merging\n      3 B: 1 media file and 0 scratch folders; keeps 4 B of text\n", "4 folders, 12 B"), ""},
		{[]string{"--older-than", "x"}, 2, "", "bushi evidence prune: --older-than takes a whole number of days, not \"x\"\nusage: bushi evidence prune [--yes] [--all] [--older-than <days>] [--closed] [--repo <dir>]\n"},
	} {
		var stdout, stderr bytes.Buffer
		code := run(append([]string{"evidence", "prune", "--repo", dir}, c.args...), &stdout, &stderr)
		if code != c.code || stdout.String() != c.stdout || stderr.String() != c.stderr {
			t.Errorf("%v: exit %d, want %d\nstdout:\n%s\nwant:\n%s\nstderr %q, want %q", c.args, code, c.code, stdout.String(), c.stdout, stderr.String(), c.stderr)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "feat-merged", "abc1234", "shot.png")); err != nil {
		t.Errorf("a dry run deleted media: %v", err)
	}
}

func TestTaskCommandsAndRiskInALinkedWorktreeUseTheMainCheckoutsDocument(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	dir := t.TempDir()
	gitIn := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@e", "-c", "user.name=t"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	gitIn("init", "-q", "-b", "main")
	gitIn("commit", "-q", "--allow-empty", "-m", "base")
	gitIn("switch", "-q", "-c", "feat/x")
	if err := os.MkdirAll(filepath.Join(dir, "db", "migrations"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "db", "migrations", "001.sql"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	gitIn("add", ".")
	gitIn("commit", "-q", "-m", "migration before the task")
	t.Chdir(dir)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"task", "new", "x"}, &stdout, &stderr); code != 0 {
		t.Fatalf("task new: exit %d, stderr %q", code, stderr.String())
	}
	doc, err := filepath.EvalSymlinks(filepath.Join(dir, ".bushi", "tasks", "x.md"))
	if err != nil {
		t.Fatal(err)
	}
	head, err := exec.Command("git", "-C", dir, "rev-parse", "--short", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	src, err := os.ReadFile(doc)
	if err != nil {
		t.Fatal(err)
	}
	src = regexp.MustCompile(`(?m)^base-commit: .*$`).ReplaceAll(src, []byte("base-commit: "+strings.TrimSpace(string(head))))
	// The plan gate records only a document with slices, and the CLI finds another worktree's through it.
	src = []byte(strings.Replace(strings.Replace(string(src), "slices:\n", "slices:\n  - 1 one T1\n", 1), "## Tasks\n", "## Tasks\n\n- [ ] T1 S1 one: a. Route: inline.\n", 1))
	src = []byte(strings.Replace(string(src), "## Specs\n", "## Specs\n\n- S1 [test]: \"x\"\n", 1))
	if err := os.WriteFile(doc, src, 0o644); err != nil {
		t.Fatal(err)
	}
	raw, _ := json.Marshal(map[string]any{"cwd": dir, "session_id": "s1", "tool_name": "Edit", "tool_input": map[string]any{"file_path": doc}})
	if err := claude.PostToolUse(bytes.NewReader(raw), &bytes.Buffer{}); err != nil {
		t.Fatal(err)
	}
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn("worktree", "add", "-q", "-b", "feat/x-2-two", wt, "feat/x")
	t.Chdir(wt)
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"task", "status"}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "tasks: 0 of 1 done") {
		t.Errorf("task status: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"task", "compact"}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), doc+": nothing to compact") {
		t.Errorf("task compact: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"risk"}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "no high-risk paths since "+strings.TrimSpace(string(head))) {
		t.Errorf("risk measured from before the task's base-commit: exit %d, stdout %q", code, stdout.String())
	}
}

func TestTaskStatusAndCompactInALinkedWorktreeFindASlicelessDocument(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not on PATH")
	}
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	dir := t.TempDir()
	gitIn := func(args ...string) {
		t.Helper()
		if out, err := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@e", "-c", "user.name=t"}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	gitIn("init", "-q", "-b", "main")
	gitIn("commit", "-q", "--allow-empty", "-m", "base")
	gitIn("switch", "-q", "-c", "feat/x")
	t.Chdir(dir)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"task", "new", "x"}, &stdout, &stderr); code != 0 {
		t.Fatalf("task new: exit %d, stderr %q", code, stderr.String())
	}
	doc, err := filepath.EvalSymlinks(filepath.Join(dir, ".bushi", "tasks", "x.md"))
	if err != nil {
		t.Fatal(err)
	}
	wt := filepath.Join(t.TempDir(), "wt")
	gitIn("worktree", "add", "-q", "-b", "feat/x-2-two", wt, "feat/x")
	t.Chdir(wt)
	stdout.Reset()
	if code := run([]string{"task", "status"}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), doc) {
		t.Errorf("task status: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
	stdout.Reset()
	if code := run([]string{"task", "compact"}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), doc+": nothing to compact") {
		t.Errorf("task compact: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
}
