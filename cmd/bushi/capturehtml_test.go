package main

import (
	"bytes"
	"encoding/json"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func evidenceFolder(t *testing.T, block string, junk int) string {
	t.Helper()
	dir := t.TempDir()
	var buf bytes.Buffer
	if err := png.Encode(&buf, image.NewNRGBA(image.Rect(0, 0, 20, 10))); err != nil {
		t.Fatal(err)
	}
	// Bytes after IEND keep the file a PNG to every check while making it as large as a test needs.
	data := append(buf.Bytes(), make([]byte, junk)...)
	if err := os.WriteFile(filepath.Join(dir, "shot.png"), data, 0o644); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "pr-block.md")
	if err := os.WriteFile(path, []byte("<!-- evidence:start -->\n"+block+"\n<!-- evidence:end -->\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCaptureHTMLWritesThePageAndReportsIt(t *testing.T) {
	block := evidenceFolder(t, "### The list shows every tenant\n\n![The tenants list](./shot.png)\n\nCount: tried once.", 0)
	out := filepath.Join(t.TempDir(), "evidence.html")
	var stdout, stderr bytes.Buffer
	code := run([]string{"capture", "html", block, "--out", out}, &stdout, &stderr)
	if code != 0 || stderr.Len() != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr.String())
	}
	page, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.HasPrefix(page, []byte("<!doctype html>")) || !bytes.Contains(page, []byte("<h2>The list shows every tenant</h2>")) {
		t.Errorf("page lacks its card: %.200s", page)
	}
	var got struct {
		File  string `json:"file"`
		Bytes int    `json:"bytes"`
		Cards int    `json:"cards"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil || got.File != out || got.Bytes != len(page) || got.Cards != 1 {
		t.Errorf("stdout %q, want file, bytes %d and cards 1", stdout.String(), len(page))
	}
}

func TestCaptureHTMLRefusesABadBlockWritingNoFile(t *testing.T) {
	for name, tc := range map[string]struct{ block, want string }{
		"line outside the grammar": {"### T\n\n![x](./shot.png)\n\nProven: it works.", "line 6:"},
		"image off the folder":     {"### T\n\n![x](./../shot.png)", "line 4:"},
		"missing image":            {"### T\n\n![x](./gone.png)", "gone.png: no such image"},
	} {
		block := evidenceFolder(t, tc.block, 0)
		out := filepath.Join(t.TempDir(), "evidence.html")
		var stdout, stderr bytes.Buffer
		code := run([]string{"capture", "html", block, "--out", out}, &stdout, &stderr)
		if code != 1 || !strings.Contains(stderr.String(), tc.want) || stdout.Len() != 0 {
			t.Errorf("%s: exit %d, stdout %q, stderr %q, want 1 naming %q", name, code, stdout.String(), stderr.String(), tc.want)
		}
		if _, err := os.Stat(out); !os.IsNotExist(err) {
			t.Errorf("%s: wrote %s", name, out)
		}
	}
}

func TestCaptureHTMLRefusesAPageOverTheCap(t *testing.T) {
	block := evidenceFolder(t, "### T\n\n![x](./shot.png)", 7<<20)
	out := filepath.Join(t.TempDir(), "evidence.html")
	var stdout, stderr bytes.Buffer
	code := run([]string{"capture", "html", block, "--out", out}, &stdout, &stderr)
	if code != 1 || !strings.Contains(stderr.String(), "MiB over 8.0 MiB") {
		t.Errorf("exit %d, stderr %q, want 1 and the size over the cap", code, stderr.String())
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Errorf("wrote %s", out)
	}
}

func TestCaptureHTMLUsageErrors(t *testing.T) {
	for _, args := range [][]string{
		{"capture", "html"},
		{"capture", "html", "pr-block.md"},
		{"capture", "html", "--out", "x.html"},
		{"capture", "html", "a.md", "b.md", "--out", "x.html"},
		{"capture", "html", "a.md", "--out", "x.html", "--title", "t"},
	} {
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != 2 || !strings.Contains(stderr.String(), "bushi capture html <pr-block.md> --out <file.html>") {
			t.Errorf("%v: exit %d, stderr %q, want 2 and the usage", args, code, stderr.String())
		}
	}
	if !strings.Contains(usage, "capture html <pr-block.md> --out <file.html>") {
		t.Errorf("usage lacks capture html")
	}
}
