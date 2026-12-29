package main

import (
	"bytes"
	"encoding/json"
	"image"
	"image/jpeg"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func saveShot(t *testing.T, dir string, w, h int) string {
	t.Helper()
	path := filepath.Join(dir, "shot.png")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err := png.Encode(f, image.NewGray(image.Rect(0, 0, w, h))); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCaptureWebFramesAScreenshot(t *testing.T) {
	dir := t.TempDir()
	shot, out := saveShot(t, dir, 1440, 300), filepath.Join(dir, "team-after.png")
	widths := map[string]int{}
	for _, perRow := range []string{"", "1", "2", "3"} {
		args := []string{"capture", "web", "--out", out, "--path", "/teams", "--size", "1440x300", shot}
		if perRow != "" {
			args = append(args, "--per-row", perRow)
		}
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != 0 {
			t.Fatalf("per row %q: exit %d, stderr %q", perRow, code, stderr.String())
		}
		var got captureFile
		if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
			t.Fatal(err)
		}
		if w, h := decodePNG(t, out); got.File != out || got.Width != w || got.Height != h || strings.Contains(stdout.String(), "alt") {
			t.Errorf("per row %q: JSON %s, want %s at %dx%d and no alt", perRow, stdout.String(), out, w, h)
		}
		widths[perRow] = got.Width
	}
	if widths[""] != widths["1"] || widths["1"] >= widths["2"] || widths["2"] >= widths["3"] {
		t.Errorf("widths %v, want a frame that grows as the image is shown smaller, and one per row by default", widths)
	}
	// The alt text is the author's, so the check has nothing to compare it with.
	block := filepath.Join(dir, "pr-block.md")
	os.WriteFile(block, []byte("![After: the team list](./team-after.png)\n"), 0o644)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"capture", "check", block}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), "in 0 images") {
		t.Errorf("check: exit %d, %q %q, want the framed image skipped", code, stdout.String(), stderr.String())
	}
}

func TestCaptureWebFramesAJPEGReference(t *testing.T) {
	dir := t.TempDir()
	ref := filepath.Join(dir, "mock.jpg")
	f, _ := os.Create(ref)
	jpeg.Encode(f, image.NewGray(image.Rect(0, 0, 800, 100)), nil)
	f.Close()
	var stdout, stderr bytes.Buffer
	out := filepath.Join(dir, "x-reference.png")
	if code := run([]string{"capture", "web", "--out", out, "--path", "Reference", "--per-row", "3", ref}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr.String())
	}
	decodePNG(t, out)
}

func TestCaptureWebFailures(t *testing.T) {
	dir := t.TempDir()
	shot, out, text := saveShot(t, dir, 100, 50), filepath.Join(dir, "out.png"), filepath.Join(dir, "text")
	os.WriteFile(text, []byte("hi"), 0o644)
	for _, tc := range []struct {
		args []string
		code int
		want string
	}{
		{[]string{"--out", out, "--path", "/a", text}, 1, "not a PNG or JPEG image"},
		{[]string{"--out", out, "--path", "/a", filepath.Join(dir, "none")}, 1, "no such file"},
		{[]string{"--out", out, shot}, 2, "usage:"},
		{[]string{"--path", "/a", shot}, 2, "usage:"},
		{[]string{"--out", out, "--path", "/a"}, 2, "usage:"},
		{[]string{"--out", out, "--path", "/a", shot, shot}, 2, "usage:"},
		{[]string{"--out", out, "--path", "/a", "--per-row", "4", shot}, 2, "usage:"},
		{[]string{"--out", out, "--path", "/a", "--size", "1440", shot}, 2, "usage:"},
		{[]string{"--out", out, "--path", "/a", "--size", "0x9", shot}, 2, "usage:"},
		{[]string{"--out", out, "--path", "/a", "--size", "10x9px", shot}, 2, "usage:"},
		{[]string{"--out", out, "--path", "/a", "--title", "x", shot}, 2, "usage:"},
	} {
		var stdout, stderr bytes.Buffer
		if code := run(append([]string{"capture", "web"}, tc.args...), &stdout, &stderr); code != tc.code || !strings.Contains(stderr.String(), tc.want) {
			t.Errorf("%v: exit %d, stderr %q, want %d and %q", tc.args, code, stderr.String(), tc.code, tc.want)
		}
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Errorf("a refused screenshot wrote %s", out)
	}
}
