package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func TestCaptureDrawsACall(t *testing.T) {
	dir := t.TempDir()
	file := func(name, text string) string {
		os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644)
		return filepath.Join(dir, name)
	}
	driver, before, after, empty := file("driver.ts", "parse(\"1\")\n"), file("before", "NaN\n"), file("after", "1\n"), file("empty", "\n")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"capture", "term", "--out", filepath.Join(dir, "x.png"), "--file", after, "--code", driver}, &stdout, &stderr); code != 0 {
		t.Fatalf("term: exit %d, stderr %q", code, stderr.String())
	}
	var one captureFile
	json.Unmarshal(stdout.Bytes(), &one)
	if w, h := decodePNG(t, filepath.Join(dir, "x.png")); one.Width != w || one.Height != h || w != 1520 || one.Alt != "driver.ts prints 1" {
		t.Errorf("one call reports %+v, drawn %dx%d", one, w, h)
	}

	stdout.Reset()
	if code := run([]string{"capture", "diff", "--out", filepath.Join(dir, "p"), "--code", driver, before, after}, &stdout, &stderr); code != 0 {
		t.Fatalf("diff: exit %d, stderr %q", code, stderr.String())
	}
	var pair requestPair
	json.Unmarshal(stdout.Bytes(), &pair)
	if pair.Layout != "side-by-side" || pair.Changed.Before != 1 || pair.Changed.After != 1 || pair.Before.Alt != "Before: driver.ts prints NaN" || pair.After.Alt != "After: driver.ts prints 1" {
		t.Errorf("a pair reports %+v", pair)
	}

	out := filepath.Join(dir, "no.png")
	for name, tc := range map[string]struct {
		args []string
		code int
	}{
		"empty program": {[]string{"--file", after, "--code", empty}, 1},
		"no program":    {[]string{"--file", after, "--code", filepath.Join(dir, "gone")}, 1},
		"with a table":  {[]string{"--file", after, "--code", driver, "--table", "x"}, 2},
	} {
		stdout.Reset()
		if code := run(append([]string{"capture", "term", "--out", out}, tc.args...), &stdout, &stderr); code != tc.code || stdout.Len() != 0 {
			t.Errorf("%s: exit %d, stdout %q", name, code, stdout.String())
		}
	}
	if _, err := os.Stat(out); err == nil {
		t.Error("refused, yet wrote an image")
	}
}
