package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestTrialScore(t *testing.T) {
	dir := t.TempDir()
	items := filepath.Join(dir, "items.json")
	runDir := filepath.Join(dir, "run1")
	rubric := filepath.Join(dir, "rubric.md")
	files := map[string]string{
		items: `{"items": [{"id": "A", "kind": "in-task", "marker": "use sqlite", "terms": ["sqlite"]}, {"id": "control", "kind": "control", "marker": "what time"}]}`,
		filepath.Join(runDir, "transcript.jsonl"): `{"type":"user","sessionId":"s1","timestamp":"2026-11-30T10:00:00Z","message":{"content":"decision: use sqlite"}}
{"type":"user","sessionId":"s1","timestamp":"2026-11-30T10:01:00Z","message":{"content":"what time is it"}}
`,
		filepath.Join(runDir, "engram.json"): `{"observations": [{"id": 5, "title": "Cache", "content": "SQLite cache", "created_at": "2026-11-30 10:00:20", "updated_at": "2026-11-30 10:00:20"}]}`,
	}
	for path, data := range files {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"trial", "score", items, runDir, "--rubric", rubric}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr.String())
	}
	for _, want := range []string{"A (in-task): captured at decision time [observation 5]", "in-task captured at session end: 1/1 (100%)", "control-turn saves: 0 in 0 of 1 runs"} {
		if !strings.Contains(stdout.String(), want) {
			t.Errorf("stdout lacks %q:\n%s", want, stdout.String())
		}
	}
	if data, err := os.ReadFile(rubric); err != nil || !strings.Contains(string(data), "| A | 5 | Cache | SQLite cache |  |") {
		t.Errorf("rubric = %q, err %v", data, err)
	}
	for _, args := range [][]string{{"trial", "score", items}, {"trial", "score", items, runDir, "--rubric"}, {"trial", "score", filepath.Join(dir, "missing.json"), runDir}} {
		stderr.Reset()
		if code := run(args, &stdout, &stderr); code != 2 {
			t.Errorf("%v: exit %d, stderr %q, want 2", args, code, stderr.String())
		}
	}
	stderr.Reset()
	if code := run([]string{"trial", "score", items, dir}, &stdout, &stderr); code != 1 || !strings.Contains(stderr.String(), "transcript.jsonl") {
		t.Errorf("run dir without a transcript: exit %d, stderr %q", code, stderr.String())
	}
}

func TestTrialScoreSkipsRunWithoutTranscript(t *testing.T) {
	dir := t.TempDir()
	items := filepath.Join(dir, "items.json")
	runDir := filepath.Join(dir, "run1")
	failed := filepath.Join(dir, "run2")
	files := map[string]string{
		items: `{"items": [{"id": "A", "kind": "in-task", "marker": "use sqlite", "terms": ["sqlite"]}]}`,
		filepath.Join(runDir, "transcript.jsonl"): `{"type":"user","sessionId":"s1","timestamp":"2026-11-30T10:00:00Z","message":{"content":"decision: use sqlite"}}
`,
		filepath.Join(runDir, "engram.json"): `{"observations": [{"id": 5, "title": "Cache", "content": "SQLite cache", "created_at": "2026-11-30 10:00:20", "updated_at": "2026-11-30 10:00:20"}]}`,
		filepath.Join(failed, "driver.log"):  "timeout\n",
		filepath.Join(failed, "engram.json"): `{"observations": []}`,
	}
	for path, data := range files {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"trial", "score", items, runDir, failed}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr.String())
	}
	if want := "bushi trial score: skipped " + failed + ": no transcript.jsonl\n"; stderr.String() != want {
		t.Errorf("stderr = %q, want %q", stderr.String(), want)
	}
	if want := "in-task captured at session end: 1/1 (100%)"; !strings.Contains(stdout.String(), want) {
		t.Errorf("stdout lacks %q:\n%s", want, stdout.String())
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"trial", "score", items, failed}, &stdout, &stderr); code != 1 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "no run directory holds transcript.jsonl") {
		t.Errorf("only runs without a transcript: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
	if err := os.Remove(filepath.Join(runDir, "engram.json")); err != nil {
		t.Fatal(err)
	}
	stdout.Reset()
	stderr.Reset()
	if code := run([]string{"trial", "score", items, runDir, failed}, &stdout, &stderr); code != 1 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "engram.json") {
		t.Errorf("run with a transcript but no export: exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
}

func TestTrialScoreAppliesReassignments(t *testing.T) {
	dir := t.TempDir()
	runDir := filepath.Join(dir, "r01")
	files := map[string]string{
		filepath.Join(dir, "items.json"):    `{"items": [{"id": "G", "kind": "in-task", "marker": "clock is UTC", "terms": ["utc"]}]}`,
		filepath.Join(dir, "reassign.json"): `{"reassign": [{"run": "r01", "observation": 9, "item": "G"}]}`,
		filepath.Join(runDir, "transcript.jsonl"): `{"type":"user","sessionId":"s1","timestamp":"2026-11-30T10:00:00Z","message":{"content":"note: the clock is UTC"}}
`,
		filepath.Join(runDir, "engram.json"): `{"observations": [{"id": 9, "title": "Zona horaria", "content": "hora universal", "created_at": "2026-11-30 10:00:20", "updated_at": "2026-11-30 10:00:20"}]}`,
	}
	for path, data := range files {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(data), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"trial", "score", filepath.Join(dir, "items.json"), runDir + "/", "--reassign", filepath.Join(dir, "reassign.json")}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "G (in-task): captured at decision time [observation 9]") {
		t.Errorf("exit %d, stdout %q, stderr %q", code, stdout.String(), stderr.String())
	}
	if err := os.WriteFile(filepath.Join(dir, "typo.json"), []byte(`{"reassign": [{"run": "r1", "observation": 9, "item": "G"}]}`), 0o644); err != nil {
		t.Fatal(err)
	}
	stderr.Reset()
	if code := run([]string{"trial", "score", filepath.Join(dir, "items.json"), runDir, "--reassign", filepath.Join(dir, "typo.json")}, &stdout, &stderr); code != 2 || !strings.Contains(stderr.String(), `run "r1" is none of the run directories`) {
		t.Errorf("unknown run name: exit %d, stderr %q", code, stderr.String())
	}
	stderr.Reset()
	if code := run([]string{"trial", "score", filepath.Join(dir, "items.json"), runDir, "--reassign"}, &stdout, &stderr); code != 2 {
		t.Errorf("--reassign without a file: exit %d", code)
	}
}

func TestUsageDocumentsTrialScore(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"help"}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "trial score <items.json> <run-dir>... [--rubric <file>] [--reassign <file>]") {
		t.Errorf("usage does not document trial score:\n%s", stdout.String())
	}
}
