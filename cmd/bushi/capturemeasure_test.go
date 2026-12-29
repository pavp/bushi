package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCaptureMeasureDrawsOneImage(t *testing.T) {
	dir := t.TempDir()
	before, after, once := filepath.Join(dir, "before"), filepath.Join(dir, "after"), filepath.Join(dir, "once")
	os.WriteFile(before, []byte("812 ms\n840 ms\n901 ms\n"), 0o644)
	os.WriteFile(after, []byte("377 ms\n390 ms\n420 ms\n"), 0o644)
	os.WriteFile(once, []byte("390 ms\n"), 0o644)
	out := filepath.Join(dir, "x.png")
	for _, tc := range []struct {
		name, says string
		args       []string
		code       int
	}{
		{"one run", once + ": it has 1 of the 3 runs a side needs", []string{"--out", out, "--title", "report", before, once}, 1},
		{"no title", "usage", []string{"--out", out, before, after}, 2},
		{"one side", "usage", []string{"--out", out, "--title", "report", before}, 2},
	} {
		var stdout, stderr bytes.Buffer
		if code := run(append([]string{"capture", "measure"}, tc.args...), &stdout, &stderr); code != tc.code || stdout.Len() != 0 || !strings.Contains(stderr.String(), tc.says) {
			t.Errorf("%s: exit %d, stdout %q, stderr %q", tc.name, code, stdout.String(), stderr.String())
		}
		if _, err := os.Stat(out); err == nil {
			t.Errorf("%s: an image was written", tc.name)
		}
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"capture", "measure", "--out", out, "--title", "report", before, after}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr.String())
	}
	var got captureFile
	json.Unmarshal(stdout.Bytes(), &got)
	if w, h := decodePNG(t, out); got.Width != w || got.Height != h || w != 1520 || got.Alt != "report: median 840 ms before in 3 runs, 390 ms after in 3 runs" {
		t.Errorf("reports %+v, drawn %dx%d", got, w, h)
	}
}
