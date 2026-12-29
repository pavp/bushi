package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestCaptureDrawsASession(t *testing.T) {
	dir := t.TempDir()
	short, long := filepath.Join(dir, "short"), filepath.Join(dir, "long")
	os.WriteFile(short, []byte("It is **done**."), 0o644)
	os.WriteFile(long, []byte("Before I start:\n\n- one question\n- another"), 0o644)
	capture := func(args ...string) string {
		t.Helper()
		var stdout, stderr bytes.Buffer
		if code := run(append([]string{"capture"}, args...), &stdout, &stderr); code != 0 {
			t.Fatalf("%q: exit %d, stderr %q", args, code, stderr.String())
		}
		return stdout.String()
	}

	var one captureFile
	json.Unmarshal([]byte(capture("term", "--out", filepath.Join(dir, "x.png"), "--file", short, "--session", "Add it,\nmy token: abc")), &one)
	if w, h := decodePNG(t, filepath.Join(dir, "x.png")); one.Width != w || one.Height != h || w != 1520 || one.Alt != "Answer to “Add it, my token: ‹redacted›”, 3 words" {
		t.Errorf("one answer reports %+v, drawn %dx%d", one, w, h)
	}

	var pair requestPair
	json.Unmarshal([]byte(capture("diff", "--out", filepath.Join(dir, "p"), "--session", strings.Repeat("x", 100), short, long)), &pair)
	asked := strings.Repeat("x", 79) + "…"
	if pair.Layout != "stacked" || pair.Before.Alt != "Before: answer to “"+asked+"”, 3 words" || pair.After.Alt != "After: answer to “"+asked+"”, 6 words" {
		t.Errorf("a pair reports %+v", pair)
	}
	_, before := decodePNG(t, filepath.Join(dir, "p-before.png"))
	if _, after := decodePNG(t, filepath.Join(dir, "p-after.png")); before >= after {
		t.Errorf("the short answer is %d high, the long one %d", before, after)
	}
}

func TestCaptureSessionRefusals(t *testing.T) {
	dir := t.TempDir()
	saved, empty, out := filepath.Join(dir, "saved"), filepath.Join(dir, "empty"), filepath.Join(dir, "x.png")
	os.WriteFile(saved, []byte("done"), 0o644)
	os.WriteFile(empty, []byte("\n"), 0o644)
	for _, tc := range []struct {
		name string
		args []string
		code int
	}{
		{"no answer", []string{"term", "--out", out, "--file", empty, "--session", "x"}, 1},
		{"no file", []string{"term", "--out", out, "--session", "x"}, 2},
		{"with a command", []string{"term", "--out", out, "--file", saved, "--session", "x", "--command", "y"}, 2},
		{"with a role", []string{"term", "--out", out, "--file", saved, "--session", "x", "--as", "y"}, 2},
		{"one side", []string{"diff", "--out", out, "--session", "x", saved}, 2},
	} {
		var stdout, stderr bytes.Buffer
		if code := run(append([]string{"capture"}, tc.args...), &stdout, &stderr); code != tc.code || stdout.Len() != 0 || stderr.Len() == 0 {
			t.Errorf("%s: exit %d, stdout %q, stderr %q", tc.name, code, stdout.String(), stderr.String())
		}
		if _, err := os.Stat(out); err == nil {
			t.Errorf("%s: an image was written", tc.name)
		}
	}
}
