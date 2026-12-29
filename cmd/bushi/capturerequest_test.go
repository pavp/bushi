package main

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type requestPair struct {
	Before, After captureFile
	Layout        string
	Changed       struct{ Before, After int }
}

func saveResponses(t *testing.T) (ok, denied, dir string) {
	t.Helper()
	dir = t.TempDir()
	ok, denied = filepath.Join(dir, "ok"), filepath.Join(dir, "denied")
	os.WriteFile(ok, []byte("HTTP/1.1 200 OK\nEtag: 7\n\n{\"deleted\":true}\n"), 0o644)
	os.WriteFile(denied, []byte("HTTP/1.1 403 Forbidden\nDate: x\n\n{\"error\":\"needs admin\"}\n"), 0o644)
	return ok, denied, dir
}

func TestCaptureTermDrawsARequest(t *testing.T) {
	_, denied, dir := saveResponses(t)
	out := filepath.Join(dir, "x.png")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"capture", "term", "--out", out, "--file", denied, "--request", "DELETE /projects/42?token=abc", "--as", "viewer"}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr.String())
	}
	var got captureFile
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	w, h := decodePNG(t, out)
	if got.Width != w || got.Height != h || got.Alt != "DELETE /projects/42?token=‹redacted› as viewer, 403 Forbidden" {
		t.Errorf("JSON = %+v, want %dx%d and an alt with the request, role and status", got, w, h)
	}
}

func TestCaptureDiffDrawsARequestPair(t *testing.T) {
	ok, denied, dir := saveResponses(t)
	for _, tc := range []struct {
		name          string
		args          []string
		before, after string
		changed       int
	}{
		{"one role", []string{"--as", "viewer"}, "Before: DELETE /a as viewer, 200 OK, 1 line changed", "After: DELETE /a as viewer, 403 Forbidden, 1 line changed", 1},
		{"no role", nil, "Before: DELETE /a, 200 OK, 1 line changed", "After: DELETE /a, 403 Forbidden, 1 line changed", 1},
		{"two roles", []string{"--as", "admin", "--as", "viewer"}, "DELETE /a as admin, 200 OK", "DELETE /a as viewer, 403 Forbidden", 0},
	} {
		var stdout, stderr bytes.Buffer
		args := append([]string{"capture", "diff", "--out", filepath.Join(dir, "p"), "--request", "DELETE /a"}, tc.args...)
		if code := run(append(args, ok, denied), &stdout, &stderr); code != 0 {
			t.Fatalf("%s: exit %d, stderr %q", tc.name, code, stderr.String())
		}
		var got requestPair
		if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if got.Before.Alt != tc.before || got.After.Alt != tc.after || got.Changed.After != tc.changed || got.Layout != "side-by-side" {
			t.Errorf("%s: %+v", tc.name, got)
		}
	}
}

func TestCaptureRequestFailures(t *testing.T) {
	ok, denied, dir := saveResponses(t)
	plain := filepath.Join(dir, "plain")
	os.WriteFile(plain, []byte("{}\n"), 0o644)
	out := filepath.Join(dir, "x")
	for _, tc := range []struct {
		args []string
		code int
		want string
	}{
		{[]string{"term", "--file", plain, "--request", "GET /a"}, 1, "curl -i"},
		{[]string{"term", "--file", ok, "--request", "/a"}, 1, "method and path"},
		{[]string{"diff", "--request", "GET /a", ok, plain}, 1, "curl -i"},
		{[]string{"diff", "--request", "GET /a", "--header", "Location", ok, denied}, 1, "no saved response has a Location header"},
		{[]string{"term", "--file", ok, "--request", "GET /a", "--command", "c"}, 2, "usage:"},
		{[]string{"term", "--file", ok, "--request", "GET /a", "--as", "x", "--as", "y"}, 2, "usage:"},
		{[]string{"term", "--file", ok, "--command", "c", "--as", "x"}, 2, "usage:"},
		{[]string{"term", "--request", "GET /a", "--", "true"}, 2, "usage:"},
		{[]string{"diff", "--title", "c", "--header", "x", ok, denied}, 2, "usage:"},
		{[]string{"run", "--request", "GET /a", "--", "true"}, 2, "usage:"},
	} {
		var stdout, stderr bytes.Buffer
		if code := run(append([]string{"capture", tc.args[0], "--out", out}, tc.args[1:]...), &stdout, &stderr); code != tc.code || !strings.Contains(stderr.String(), tc.want) {
			t.Errorf("%v: exit %d, stderr %q, want %d and %q", tc.args, code, stderr.String(), tc.code, tc.want)
		}
	}
	if files, _ := filepath.Glob(out + "*"); len(files) != 0 {
		t.Errorf("a refused request wrote %v", files)
	}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"capture", "diff", "--out", out, "--request", "GET /a", "--header", "etag", ok, denied}, &stdout, &stderr); code != 0 {
		t.Errorf("a header only one side has: exit %d, stderr %q", code, stderr.String())
	}
}
