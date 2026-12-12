package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// compareRunsNoGrade is trial compare --runs on two runs in a and one in b, none holding grade.json, as
// printed before grade.json was read.
const compareRunsNoGrade = `runs: a 2, b 1
metric                          a median  a IQR  b median  b IQR  b/a  95% interval  p
API calls                       0         0      0         0      n/a  n/a           1.000
input tokens                    0         0      0         0      n/a  n/a           1.000
cache write tokens              0         0      0         0      n/a  n/a           1.000
cache read tokens               0         0      0         0      n/a  n/a           1.000
output tokens                   0         0      0         0      n/a  n/a           1.000
subagent API calls              0         0      0         0      n/a  n/a           1.000
active minutes                  0         0      0         0      n/a  n/a           1.000
commits                         0         0      0         0      n/a  n/a           1.000
hook blocks                     0         0      0         0      n/a  n/a           1.000
explorer launches               0         0      0         0      n/a  n/a           1.000
explorer requests               n/a       n/a    n/a       n/a    n/a  n/a           n/a
explorer multi-call share (%)   n/a       n/a    n/a       n/a    n/a  n/a           n/a
explorer ranged-read share (%)  n/a       n/a    n/a       n/a    n/a  n/a           n/a
explorer peak context           n/a       n/a    n/a       n/a    n/a  n/a           n/a
explorer handoff tokens         n/a       n/a    n/a       n/a    n/a  n/a           n/a
explorer breadth-word launches  n/a       n/a    n/a       n/a    n/a  n/a           n/a
explorer resumes                n/a       n/a    n/a       n/a    n/a  n/a           n/a
explorer partial handoffs       n/a       n/a    n/a       n/a    n/a  n/a           n/a
parent re-read tokens           n/a       n/a    n/a       n/a    n/a  n/a           n/a
`

// outcomeRuns makes a/r1, a/r2 and b/r1, each with a one-line transcript and the grade.json given for it.
func outcomeRuns(t *testing.T, grades map[string]string) (a, b string) {
	t.Helper()
	dir := t.TempDir()
	for _, run := range []string{"a/r1", "a/r2", "b/r1"} {
		files := map[string]string{"transcript.jsonl": `{"type":"user","sessionId":"s1","message":{"content":"hi"}}` + "\n"}
		if g, ok := grades[run]; ok {
			files["grade.json"] = g
		}
		if err := os.MkdirAll(filepath.Join(dir, run), 0o755); err != nil {
			t.Fatal(err)
		}
		for f, body := range files {
			if err := os.WriteFile(filepath.Join(dir, run, f), []byte(body), 0o644); err != nil {
				t.Fatal(err)
			}
		}
	}
	return filepath.Join(dir, "a"), filepath.Join(dir, "b")
}

func TestTrialCompareRunsWithoutGrades(t *testing.T) {
	a, b := outcomeRuns(t, nil)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"trial", "compare", "--runs", a, b}, &stdout, &stderr); code != 0 || stdout.String() != compareRunsNoGrade || stderr.Len() != 0 {
		t.Errorf("exit %d, stderr %q, stdout:\n%s", code, stderr.String(), stdout.String())
	}
}

func TestTrialCompareRunsOutcome(t *testing.T) {
	a, b := outcomeRuns(t, map[string]string{
		"a/r1": `{"run": "r1", "feature_passed": 1, "feature_total": 2, "regressions_failed": 0, "regression_total": 1, "complete": true, "comment_density": 50}`,
		"a/r2": `{"run": "r2", "ungradable": "hidden runner failed: exit status 3", "comment_density": 20}`,
		"b/r1": `{"run": "r1", "feature_passed": 2, "feature_total": 2, "regressions_failed": 1, "regression_total": 1, "complete": false, "comment_density": null}`,
	})
	var stdout, stderr bytes.Buffer
	if code := run([]string{"trial", "compare", "--runs", a, b}, &stdout, &stderr); code != 0 || stderr.Len() != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr.String())
	}
	rows := map[string]string{}
	for _, line := range strings.Split(stdout.String(), "\n") {
		if name, rest, ok := strings.Cut(line, "  "); ok {
			rows[name] = strings.Join(strings.Fields(rest), " ")
		}
	}
	for name, want := range map[string]string{
		"API calls":                "0 0 0 0 n/a n/a 1.000",
		"feature tests passed (%)": "50 0 100 0 2.00 [2.00, 2.00] 1.000",
		"regressions escaped":      "0 0 1 0 n/a n/a 1.000",
		"complete":                 "1 0 0 0 0.00 [0.00, 0.00] 1.000",
		"comment density (%)":      "35 15 n/a n/a n/a n/a n/a",
	} {
		if rows[name] != want {
			t.Errorf("row %q = %q, want %q; stdout:\n%s", name, rows[name], want, stdout.String())
		}
	}
}

func TestTrialCompareRunsSomeGrades(t *testing.T) {
	a, b := outcomeRuns(t, map[string]string{"a/r1": `{"run": "r1", "feature_total": 1, "complete": true}`, "b/r1": `{"run": "r1", "feature_total": 1}`})
	var stdout, stderr bytes.Buffer
	if code := run([]string{"trial", "compare", "--runs", a, b}, &stdout, &stderr); code != 0 || stdout.String() != compareRunsNoGrade || stderr.String() != "bushi trial compare: 1 of 3 runs lack grade.json; outcome rows left out\n" {
		t.Errorf("exit %d, stderr %q, stdout:\n%s", code, stderr.String(), stdout.String())
	}
}

func TestTrialCompareRunsBadGrade(t *testing.T) {
	a, b := outcomeRuns(t, map[string]string{"a/r1": "{", "a/r2": "{}", "b/r1": "{}"})
	var stdout, stderr bytes.Buffer
	if code := run([]string{"trial", "compare", "--runs", a, b}, &stdout, &stderr); code != 1 || stdout.Len() != 0 || !strings.Contains(stderr.String(), filepath.Join(a, "r1", "grade.json")) {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
}

// A run is isolated when its run.json lists the memory files the driver excluded and names none that still
// loaded; a run.json from before the driver excluded them lacks memory_excludes. Runs without run.json are not judged.
func TestTrialCompareRunsNotIsolated(t *testing.T) {
	a, b := outcomeRuns(t, nil)
	for run, body := range map[string]string{
		"r1": `{"memory_excludes": []}`,
		"r2": `{"scenario": "s"}`,
	} {
		if err := os.WriteFile(filepath.Join(a, run, "run.json"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(b, "r1", "run.json"), []byte(`{"memory_excludes": ["/h/CLAUDE.md"], "ancestor_memory": ["/h/.claude/CLAUDE.md"]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	want := "bushi trial compare: 2 of 3 runs not isolated from memory files above the work copy: " + filepath.Join(a, "r2") + ", " + filepath.Join(b, "r1") + "\n"
	if code := run([]string{"trial", "compare", "--runs", a, b}, &stdout, &stderr); code != 0 || stdout.String() != compareRunsNoGrade || stderr.String() != want {
		t.Errorf("exit %d, stderr %q, want %q; stdout:\n%s", code, stderr.String(), want, stdout.String())
	}
}

func TestTrialAnalyzeNotIsolated(t *testing.T) {
	for _, c := range []struct{ name, runJSON, stderr string }{
		{"no run.json", "", ""},
		{"isolated", `{"memory_excludes": ["/h/CLAUDE.md"], "ancestor_memory": []}`, ""},
		{"before isolation", `{"scenario": "s"}`, "not isolated"},
		{"memory loaded", `{"memory_excludes": [], "ancestor_memory": ["/h/CLAUDE.md"]}`, "not isolated"},
		{"unparsed transcript lines", `{"memory_excludes": [], "ancestor_memory": [], "memory_scan_unparsed": 2}`, "not isolated"},
		{"unreadable", "{", "not judged"},
	} {
		dir := t.TempDir()
		transcript := filepath.Join(dir, "transcript.jsonl")
		if err := os.WriteFile(transcript, []byte(`{"type":"user","sessionId":"s1","message":{"content":"hi"}}`+"\n"), 0o644); err != nil {
			t.Fatal(err)
		}
		if c.runJSON != "" {
			if err := os.WriteFile(filepath.Join(dir, "run.json"), []byte(c.runJSON), 0o644); err != nil {
				t.Fatal(err)
			}
		}
		want := ""
		switch c.stderr {
		case "not isolated":
			want = "bushi trial analyze: " + filepath.Join(dir, "run.json") + ": not isolated from memory files above the work copy\n"
		case "not judged":
			want = "bushi trial analyze: " + filepath.Join(dir, "run.json") + ": unexpected end of JSON input; isolation not judged\n"
		}
		var stdout, stderr bytes.Buffer
		if code := run([]string{"trial", "analyze", transcript}, &stdout, &stderr); code != 0 || !strings.HasPrefix(stdout.String(), "session s1: 0 commits\n") || stderr.String() != want {
			t.Errorf("%s: exit %d, stderr %q, want %q", c.name, code, stderr.String(), want)
		}
	}
}

func TestTrialCompareRunsUnreadableRunJSON(t *testing.T) {
	a, b := outcomeRuns(t, nil)
	if err := os.WriteFile(filepath.Join(a, "r1", "run.json"), []byte("{"), 0o644); err != nil {
		t.Fatal(err)
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"trial", "compare", "--runs", a, b}, &stdout, &stderr); code != 0 || stdout.String() != compareRunsNoGrade ||
		!strings.HasPrefix(stderr.String(), "bushi trial compare: "+filepath.Join(a, "r1", "run.json")+": ") || !strings.HasSuffix(stderr.String(), "; isolation not judged\n") {
		t.Errorf("exit %d, stderr %q, stdout:\n%s", code, stderr.String(), stdout.String())
	}
}
