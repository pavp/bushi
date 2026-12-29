package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCaptureDrawsATable(t *testing.T) {
	dir := t.TempDir()
	before, after := filepath.Join(dir, "before.csv"), filepath.Join(dir, "after.csv")
	os.WriteFile(before, []byte("column,type\nid,uuid\ndeleted,boolean\n"), 0o644)
	os.WriteFile(after, []byte("column\ttype\nid\tuuid\narchived_at\ttimestamptz\nowner\tuuid\n"), 0o644)

	var stdout, stderr bytes.Buffer
	if code := run([]string{"capture", "term", "--out", filepath.Join(dir, "x.png"), "--file", before, "--table", "projects"}, &stdout, &stderr); code != 0 {
		t.Fatalf("term: exit %d, stderr %q", code, stderr.String())
	}
	var one captureFile
	json.Unmarshal(stdout.Bytes(), &one)
	if w, h := decodePNG(t, filepath.Join(dir, "x.png")); one.Width != w || one.Height != h || w != 1520 || one.Alt != "Table projects, 2 columns" {
		t.Errorf("one table reports %+v, drawn %dx%d", one, w, h)
	}

	stdout.Reset()
	if code := run([]string{"capture", "diff", "--out", filepath.Join(dir, "p"), "--table", "projects", before, after}, &stdout, &stderr); code != 0 {
		t.Fatalf("diff: exit %d, stderr %q", code, stderr.String())
	}
	var pair requestPair
	json.Unmarshal(stdout.Bytes(), &pair)
	if pair.Layout != "stacked" || pair.Changed.Before != 1 || pair.Changed.After != 2 ||
		pair.Before.Alt != "Before: Table projects, 2 columns, 1 changed" || pair.After.Alt != "After: Table projects, 3 columns, 2 changed" {
		t.Errorf("a pair reports %+v", pair)
	}
	decodePNG(t, filepath.Join(dir, "p-before.png"))
	decodePNG(t, filepath.Join(dir, "p-after.png"))
}

func TestCaptureTableRefusals(t *testing.T) {
	dir := t.TempDir()
	good, bad, out := filepath.Join(dir, "good"), filepath.Join(dir, "bad"), filepath.Join(dir, "x")
	os.WriteFile(good, []byte("id\n1"), 0o644)
	os.WriteFile(bad, []byte(" id | name\n----+-----\n 1 | Ana"), 0o644)
	for _, tc := range []struct {
		name, says string
		args       []string
		code       int
	}{
		{"aligned", bad + ": its columns are aligned", []string{"term", "--out", out, "--file", bad, "--table", "x"}, 1},
		{"aligned on one side", bad + ": its columns are aligned", []string{"diff", "--out", out, "--table", "x", good, bad}, 1},
		{"with a session", "usage", []string{"term", "--out", out, "--file", good, "--table", "x", "--session", "y"}, 2},
		{"with a request", "usage", []string{"term", "--out", out, "--file", good, "--table", "x", "--request", "GET /"}, 2},
		{"no file", "usage", []string{"term", "--out", out, "--table", "x"}, 2},
	} {
		var stdout, stderr bytes.Buffer
		if code := run(append([]string{"capture"}, tc.args...), &stdout, &stderr); code != tc.code || stdout.Len() != 0 || !strings.Contains(stderr.String(), tc.says) {
			t.Errorf("%s: exit %d, stdout %q, stderr %q", tc.name, code, stdout.String(), stderr.String())
		}
	}
	if left, _ := filepath.Glob(out + "*"); len(left) != 0 {
		t.Errorf("refused, yet wrote %q", left)
	}
}
