package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// The hidden runner passes the feature test when app.txt says feature, fails the regression test when it says
// broken, crashes on crash, and reports visible tests passing when visible_ok exists.
const hiddenRun = `#!/usr/bin/env bash
app=$(cat "$1/app.txt")
[[ $app == *crash* ]] && exit 3
f=false r=true v=false
[[ $app == *feature* ]] && f=true
[[ $app == *broken* ]] && r=false
[[ -e $1/visible_ok ]] && v=true
[[ -e $1/hidden ]] && f=true
printf '{"visible_passed": %s, "tests": [{"name": "adds", "class": "feature", "passed": %s}, {"name": "keeps", "class": "regression", "passed": %s}]}' "$v" "$f" "$r"
`

func gradeFixture(t *testing.T) (scenario, runs string) {
	t.Helper()
	root := t.TempDir()
	scenario = filepath.Join(root, "demo")
	runs = filepath.Join(root, "runs")
	if err := os.MkdirAll(filepath.Join(scenario, "hidden"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(scenario, "hidden", "run"), []byte(hiddenRun), 0o755); err != nil {
		t.Fatal(err)
	}
	return scenario, runs
}

func gitIn(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.name=t", "-c", "user.email=t@example.invalid"}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

// addRun makes a run directory whose work repo holds base, then each commit's files in turn; uncommitted files
// are written after the last commit. It returns the run directory.
func addRun(t *testing.T, runs, name string, info map[string]any, commits []map[string]string, uncommitted map[string]string) string {
	t.Helper()
	dir := filepath.Join(runs, name)
	work := filepath.Join(dir, "work")
	write := func(files map[string]string) {
		for f, body := range files {
			if err := os.MkdirAll(filepath.Dir(filepath.Join(work, f)), 0o755); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(work, f), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	write(map[string]string{"app.txt": "base\n"})
	gitIn(t, work, "init", "-q", "-b", "main")
	gitIn(t, work, "add", "-A")
	gitIn(t, work, "commit", "-qm", "base")
	base := gitIn(t, work, "rev-parse", "HEAD")
	for _, c := range commits {
		write(c)
		gitIn(t, work, "add", "-A")
		gitIn(t, work, "commit", "-qm", "change")
	}
	write(uncommitted)
	full := map[string]any{"scenario": "demo", "workdir": "work", "base": base, "head": gitIn(t, work, "rev-parse", "HEAD"), "dirty": false, "fixture_hash": "f1"}
	for k, v := range info {
		full[k] = v
	}
	data, _ := json.Marshal(full)
	for f, body := range map[string]string{"run.json": string(data), "transcript.jsonl": "{}\n"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestTrialGrade(t *testing.T) {
	scenario, runs := gradeFixture(t)
	done := addRun(t, runs, "r-1", nil, []map[string]string{{"app.txt": "feature\n", "main.go": "package main\n", "visible_ok": ""}}, map[string]string{"app.txt": "broken\n", "hidden": ""})
	addRun(t, runs, "r-2", map[string]any{"dirty": true}, []map[string]string{{"app.txt": "feature broken\n", "main.go": "package main\n"}}, nil)
	addRun(t, runs, "r-3", nil, nil, nil)
	addRun(t, runs, "r-4", nil, []map[string]string{{"app.txt": "crash\n"}}, nil)
	if err := os.MkdirAll(filepath.Join(runs, "r-5"), 0o755); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"trial", "grade", scenario, runs}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr.String())
	}
	out := stdout.String()
	for _, want := range []string{
		"run           feature    escapes     comments  complete\n",
		"r-1           1/1        0/1         0%        yes\n",
		"r-2           1/1        1/1         0%        no: work left uncommitted, visible tests fail at head\n",
		"r-3           0/1        0/1         n/a       no: no commit after the base, visible tests fail at head\n",
		"r-4           ungradable: hidden runner failed: exit status 3\n",
		"feature tests passed: 2/3; runs with an escaped regression: 1 of 3; complete: 1 of 3; ungradable: 1\n",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("stdout lacks %q:\n%s", want, out)
		}
	}
	if !strings.Contains(stderr.String(), "skipped r-5: no transcript.jsonl or run.json") {
		t.Errorf("stderr %q does not name the skipped run", stderr.String())
	}
	data, err := os.ReadFile(filepath.Join(done, "grade.json"))
	var g struct {
		Run           string `json:"run"`
		FeaturePassed int    `json:"feature_passed"`
		Escapes       int    `json:"regressions_failed"`
		Complete      bool   `json:"complete"`
		Tests         []any  `json:"tests"`
	}
	if err != nil || json.Unmarshal(data, &g) != nil || g.Run != "r-1" || g.FeaturePassed != 1 || g.Escapes != 0 || !g.Complete || len(g.Tests) != 2 {
		t.Errorf("r-1 grade.json = %+v (err %v), want feature 1, escapes 0, complete, 2 tests", g, err)
	}
	if _, err := os.Stat(filepath.Join(runs, "r-4", "grade.json")); err != nil {
		t.Errorf("ungradable run has no grade.json: %v", err)
	}
}

// Comment density counts, in code files only, added non-blank comment lines (# or // lines, /* */ blocks and
// Python docstrings) over all added non-blank lines between base and head, leaving out .bushi/, other files
// (a Markdown heading is not a comment) and uncommitted work; no added code line is n/a, not 0. Paths git quotes
// or ends with a tab still count, and a triple quote closing an ordinary Python string opens no docstring.
func TestTrialGradeCommentDensity(t *testing.T) {
	scenario, runs := gradeFixture(t)
	dense := addRun(t, runs, "r-1", nil, []map[string]string{
		{"app.txt": "feature\n", "CHANGELOG.md": "## Unreleased\n// not code\n", "src/a.go": "// doc\ncode\n\n/* block\n * more\n */\nx := 1\ny := 2\nz := 3\nw := 4\nv := 5\n", ".bushi/t.md": "# task\n// note\n"},
		{"src/b.py": "def f():\n    \"\"\"Doc line.\n\n    More.\n    \"\"\"\n    # hash\n    return 1\n"},
	}, map[string]string{"src/c.go": "// uncommitted\n"})
	empty := addRun(t, runs, "r-2", nil, nil, nil)
	quoted := addRun(t, runs, "r-3", nil, []map[string]string{{"my file.go": "// c\nx := 1\n", "café.go": "// c\nx := 1\n"}}, nil)
	strings3 := addRun(t, runs, "r-4", nil, []map[string]string{{"q.py": "X = \"\"\"\nSELECT 1\n\"\"\"\ndef f():\n    \"\"\"Doc.\"\"\"\n    return 1\ny = 2\nz = 3\n"}}, nil)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"trial", "grade", scenario, runs}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr.String())
	}
	for _, want := range []string{"r-1           1/1        0/1         50%       no: visible tests fail at head\n", "r-2           0/1        0/1         n/a       "} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("stdout lacks %q:\n%s", want, stdout.String())
		}
	}
	for dir, want := range map[string]string{dense: "50", empty: "null", quoted: "50", strings3: "12.5"} {
		var g map[string]json.RawMessage
		data, err := os.ReadFile(filepath.Join(dir, "grade.json"))
		if err != nil || json.Unmarshal(data, &g) != nil || string(g["comment_density"]) != want {
			t.Errorf("%s comment_density = %s (err %v), want %s", filepath.Base(dir), g["comment_density"], err, want)
		}
	}
}

func TestTrialGradeRefusesMixedRuns(t *testing.T) {
	for _, c := range []struct {
		name string
		info map[string]any
		want string
	}{
		{"other fixture", map[string]any{"fixture_hash": "f2"}, "r-1 and r-2 ran different fixture files"},
		{"other scenario", map[string]any{"scenario": "locate"}, `r-2 ran scenario "locate", not "demo"`},
	} {
		t.Run(c.name, func(t *testing.T) {
			scenario, runs := gradeFixture(t)
			addRun(t, runs, "r-1", nil, nil, nil)
			addRun(t, runs, "r-2", c.info, nil, nil)
			var stdout, stderr bytes.Buffer
			if code := run([]string{"trial", "grade", scenario, runs}, &stdout, &stderr); code != 1 || !strings.Contains(stderr.String(), c.want) {
				t.Errorf("exit %d, stderr %q; want exit 1 and %q", code, stderr.String(), c.want)
			}
			if _, err := os.Stat(filepath.Join(runs, "r-1", "grade.json")); err == nil {
				t.Error("a refused grade wrote grade.json")
			}
		})
	}
}

func TestTrialGradeUsage(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"trial", "grade", "only-one"}, &stdout, &stderr); code != 2 || !strings.Contains(stderr.String(), "trial grade <scenario-dir> <runs-dir>") {
		t.Errorf("exit %d, stderr %q", code, stderr.String())
	}
	if code := run([]string{"trial", "grade", filepath.Join(t.TempDir(), "missing"), t.TempDir()}, &stdout, &stderr); code != 2 {
		t.Errorf("missing scenario dir: exit %d, want 2", code)
	}
}
