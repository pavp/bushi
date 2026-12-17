package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"github.com/pavp/bushi/internal/capture"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/content"
)

type captureFile struct {
	File   string `json:"file"`
	Width  int    `json:"width"`
	Height int    `json:"height"`
	Alt    string `json:"alt"`
}

func decodePNG(t *testing.T, path string) (w, h int) {
	t.Helper()
	f, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	img, err := png.Decode(f)
	if err != nil {
		t.Fatalf("%s is not a PNG: %v", path, err)
	}
	return img.Bounds().Dx(), img.Bounds().Dy()
}

func TestCaptureTermWritesCardAndJSON(t *testing.T) {
	out := filepath.Join(t.TempDir(), "status.png")
	var stdout, stderr bytes.Buffer
	code := run([]string{"capture", "term", "--out", out, "--", "sh", "-c", "printf '\\033[32mok\\033[0m one\\ntwo\\n'; exit 3"}, &stdout, &stderr)
	if code != 0 || stderr.Len() != 0 {
		t.Fatalf("exit %d, stderr %q, want 0 and nothing: a failing command still gives a card", code, stderr.String())
	}
	var got struct {
		captureFile
		Exit int `json:"exit"`
	}
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil || strings.Count(stdout.String(), "\n") != 1 {
		t.Fatalf("stdout %q is not one JSON line: %v", stdout.String(), err)
	}
	w, h := decodePNG(t, out)
	if got.File != out || got.Width != w || got.Height != h || got.Exit != 3 {
		t.Errorf("JSON = %+v, want file %s, size %dx%d, exit 3", got, out, w, h)
	}
	if want := "Terminal output of sh -c"; !strings.HasPrefix(got.Alt, want) || !strings.Contains(got.Alt, "2 lines") {
		t.Errorf("alt = %q, want it to name the command and 2 lines", got.Alt)
	}
}

func TestCaptureTermUnknownCommand(t *testing.T) {
	out := filepath.Join(t.TempDir(), "x.png")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"capture", "term", "--out", out, "--", "bushi-no-such-command"}, &stdout, &stderr); code != 1 {
		t.Errorf("exit %d, want 1", code)
	}
	if stdout.Len() != 0 || !strings.Contains(stderr.String(), "bushi capture term:") {
		t.Errorf("stdout %q stderr %q, want only an error", stdout.String(), stderr.String())
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Errorf("%s written for a command that did not start", out)
	}
}

func TestCaptureTermFromSavedFile(t *testing.T) {
	dir := t.TempDir()
	saved := filepath.Join(dir, "answer.txt")
	os.WriteFile(saved, []byte("Plan: 2 slices\nForecast 180 lines\n"), 0o644)
	for _, tc := range []struct {
		flag, value, alt string
	}{
		{"--title", "Plan the export", "Plan the export, 2 lines"},
		{"--title", "¿Exportar el plan?", "¿Exportar el plan?, 2 lines"},
		{"--command", "bushi task status", "Terminal output of bushi task status, 2 lines"},
	} {
		out := filepath.Join(dir, tc.value+".png")
		var stdout, stderr bytes.Buffer
		if code := run([]string{"capture", "term", "--out", out, "--file", saved, tc.flag, tc.value}, &stdout, &stderr); code != 0 || stderr.Len() != 0 {
			t.Fatalf("%s: exit %d, stderr %q, want 0 and nothing", tc.flag, code, stderr.String())
		}
		var got map[string]any
		if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
			t.Fatalf("%s: stdout %q: %v", tc.flag, stdout.String(), err)
		}
		w, h := decodePNG(t, out)
		if got["file"] != out || got["width"] != float64(w) || got["height"] != float64(h) || got["alt"] != tc.alt {
			t.Errorf("%s: JSON = %v, want file %s, size %dx%d, alt %q", tc.flag, got, out, w, h, tc.alt)
		}
		if _, ok := got["exit"]; ok {
			t.Errorf("%s: JSON has an exit, but no command ran", tc.flag)
		}
	}
}

func TestCaptureRefusesSavedOutputStartingWithACommandLine(t *testing.T) {
	dir := t.TempDir()
	echoed := filepath.Join(dir, "echoed.txt")
	plain := filepath.Join(dir, "plain.txt")
	os.WriteFile(echoed, []byte("$ curl -i -X POST /invites/OLDCODE9/accept\nHTTP/1.1 410 Gone\n"), 0o644)
	os.WriteFile(plain, []byte("HTTP/1.1 200 OK\n"), 0o644)
	for _, tc := range []struct {
		name string
		args []string
		bad  string
	}{
		{"term", []string{"term", "--out", filepath.Join(dir, "t.png"), "--file", echoed, "--command", "curl -i -X POST /invites/OLDCODE9/accept"}, echoed},
		{"diff before", []string{"diff", "--out", filepath.Join(dir, "b"), "--command", "curl -i", echoed, plain}, echoed},
		{"diff after", []string{"diff", "--out", filepath.Join(dir, "a"), "--command", "curl -i", plain, echoed}, echoed},
	} {
		var stdout, stderr bytes.Buffer
		code := run(append([]string{"capture"}, tc.args...), &stdout, &stderr)
		want := "bushi capture " + tc.args[0] + ": " + tc.bad + " starts with a command line; save only the output of one request or command, --command draws the command\n"
		if code != 1 || stdout.Len() != 0 || stderr.String() != want {
			t.Errorf("%s: exit %d, stdout %q, stderr %q, want 1, nothing and %q", tc.name, code, stdout.String(), stderr.String(), want)
		}
		if pngs, _ := filepath.Glob(filepath.Join(dir, "*.png")); len(pngs) != 0 {
			t.Errorf("%s: wrote %v for a refused file", tc.name, pngs)
		}
	}
}

func TestCaptureTitleKeepsSavedOutputStartingWithADollar(t *testing.T) {
	dir := t.TempDir()
	saved := filepath.Join(dir, "answer.txt")
	os.WriteFile(saved, []byte("$ git status\nnothing to commit\n"), 0o644)
	for _, args := range [][]string{
		{"term", "--out", filepath.Join(dir, "t.png"), "--file", saved, "--title", "Show the status"},
		{"diff", "--out", filepath.Join(dir, "d"), "--title", "Show the status", saved, saved},
	} {
		var stdout, stderr bytes.Buffer
		if code := run(append([]string{"capture"}, args...), &stdout, &stderr); code != 0 || stderr.Len() != 0 || stdout.Len() == 0 {
			t.Errorf("%s --title: exit %d, stderr %q, stdout %q, want 0, nothing and the JSON", args[0], code, stderr.String(), stdout.String())
		}
	}
}

func TestCaptureTermMissingFile(t *testing.T) {
	out := filepath.Join(t.TempDir(), "x.png")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"capture", "term", "--out", out, "--file", "/no/such/answer", "--title", "t"}, &stdout, &stderr); code != 1 || stdout.Len() != 0 || !strings.Contains(stderr.String(), "bushi capture term:") {
		t.Errorf("exit %d, stdout %q, stderr %q, want 1 and only an error", code, stdout.String(), stderr.String())
	}
	if _, err := os.Stat(out); !os.IsNotExist(err) {
		t.Errorf("%s written for a missing file", out)
	}
}

func TestCaptureDiffWithTitle(t *testing.T) {
	dir := t.TempDir()
	before, after := filepath.Join(dir, "before.txt"), filepath.Join(dir, "after.txt")
	os.WriteFile(before, []byte("a\n"), 0o644)
	os.WriteFile(after, []byte("a\nb\n"), 0o644)
	prefix := filepath.Join(dir, "answer")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"capture", "diff", "--out", prefix, "--title", "Plan the export", before, after}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr.String())
	}
	var got struct{ Before, After captureFile }
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
		t.Fatalf("stdout %q: %v", stdout.String(), err)
	}
	if got.Before.Alt != "Before: Plan the export, 2 lines, 0 changed" || got.After.Alt != "After: Plan the export, 2 lines, 1 changed" {
		t.Errorf("alts = %q / %q, want the title, not terminal output", got.Before.Alt, got.After.Alt)
	}
	decodePNG(t, prefix+"-before.png")
	decodePNG(t, prefix+"-after.png")
}

func TestCaptureUsageErrors(t *testing.T) {
	for _, args := range [][]string{
		{"capture"},
		{"capture", "term", "--", "true"},
		{"capture", "term", "--out", "x.png"},
		{"capture", "term", "--out", "x.png", "--file", "a"},
		{"capture", "term", "--out", "x.png", "--file", "a", "--title", "t", "--command", "c"},
		{"capture", "term", "--out", "x.png", "--title", "t", "--", "true"},
		{"capture", "term", "--out", "x.png", "--command", "c", "--", "true"},
		{"capture", "term", "--out", "x.png", "--file", "a", "--title", "t", "--", "true"},
		{"capture", "diff", "--out", "x", "--title", "t", "--command", "c", "a", "b"},
		{"capture", "diff", "--out", "x", "--command", "c", "a", "b", "--"},
		{"capture", "diff", "--out", "x", "--title", "t", "a", "b", "--"},
		{"capture", "term", "--out", "x.png", "--file", "a", "--title", "t", "--"},
		{"capture", "term", "--out", "x.png", "--file", "a", "--title", "t", "--", "echo", "hi"},
		{"capture", "diff", "--out", "x", "--command", "c", "a", "b", "--", "echo"},
		{"capture", "term", "--out", "x.png", "--file", "a", "--title", ""},
		{"capture", "term", "--out", "x.png", "--file", "a", "--title", "t", "extra"},
		{"capture", "diff", "--out", "x", "a", "b"},
		{"capture", "diff", "--command", "c", "a", "b"},
		{"capture", "diff", "--out", "x", "--command", "c", "a"},
		{"capture", "film"},
		{"capture", "check"},
		{"capture", "check", "a.md", "b.md"},
		{"capture", "check", "--out", "x.png"},
	} {
		var stdout, stderr bytes.Buffer
		if code := run(args, &stdout, &stderr); code != 2 || !strings.Contains(stderr.String(), "bushi capture term --out <file.png> -- <command>") {
			t.Errorf("%v: exit %d, stderr %q, want 2 and the usage", args, code, stderr.String())
		}
	}
}

func TestCaptureDiffWritesPairAndLayout(t *testing.T) {
	dir := t.TempDir()
	before, after := filepath.Join(dir, "before.txt"), filepath.Join(dir, "after.txt")
	os.WriteFile(before, []byte("a\nb\n"), 0o644)
	os.WriteFile(after, []byte("a\nB\nc\n"), 0o644)
	prefix := filepath.Join(dir, "status")
	var stdout, stderr bytes.Buffer
	if code := run([]string{"capture", "diff", "--out", prefix, "--command", "bushi task status", before, after}, &stdout, &stderr); code != 0 {
		t.Fatalf("exit %d, stderr %q", code, stderr.String())
	}
	var got struct {
		Before, After captureFile
		Layout        string
		Changed       struct{ Before, After int }
	}
	if err := json.Unmarshal(stdout.Bytes(), &got); err != nil {
		t.Fatalf("stdout %q: %v", stdout.String(), err)
	}
	bw, bh := decodePNG(t, prefix+"-before.png")
	aw, ah := decodePNG(t, prefix+"-after.png")
	if bw != aw || bh != ah {
		t.Errorf("before %dx%d, after %dx%d, want equal", bw, bh, aw, ah)
	}
	if got.Before.File != prefix+"-before.png" || got.After.File != prefix+"-after.png" || got.Before.Width != bw || got.After.Height != ah {
		t.Errorf("JSON files = %+v %+v", got.Before, got.After)
	}
	if got.Layout != "side-by-side" || got.Changed.Before != 1 || got.Changed.After != 2 {
		t.Errorf("layout %q, changed %+v, want side-by-side, 1 and 2", got.Layout, got.Changed)
	}
	if !strings.HasPrefix(got.Before.Alt, "Before: ") || !strings.HasPrefix(got.After.Alt, "After: ") || !strings.Contains(got.After.Alt, "2 changed") {
		t.Errorf("alts = %q / %q, want each to name its side and the changed lines", got.Before.Alt, got.After.Alt)
	}

	os.WriteFile(after, []byte(strings.Repeat("w", 60)+"\n"), 0o644)
	stdout.Reset()
	if code := run([]string{"capture", "diff", "--out", prefix, "--command", "c", before, after}, &stdout, &stderr); code != 0 || !strings.Contains(stdout.String(), `"layout":"stacked"`) {
		t.Errorf("wide output: exit %d, stdout %q, want stacked", code, stdout.String())
	}
}

// TestCaptureOldFormsUnchanged pins the images the command forms that predate --file and --title drew
// before those flags existed, apart from the alt text chunk.
func TestCaptureOldFormsUnchanged(t *testing.T) {
	dir := t.TempDir()
	before, after := filepath.Join(dir, "before"), filepath.Join(dir, "after")
	os.WriteFile(before, []byte("a\nb\n"), 0o644)
	os.WriteFile(after, []byte("a\nB\nc\n\x1b[31merror: x\x1b[0m\n"), 0o644)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"capture", "term", "--out", filepath.Join(dir, "o.png"), "--", "printf", `hello\n`}, &stdout, &stderr); code != 0 {
		t.Fatalf("term: exit %d, stderr %q", code, stderr.String())
	}
	if code := run([]string{"capture", "diff", "--out", filepath.Join(dir, "p"), "--command", "bushi x", before, after}, &stdout, &stderr); code != 0 {
		t.Fatalf("diff: exit %d, stderr %q", code, stderr.String())
	}
	for name, want := range map[string]string{
		"o.png":        "290bc097a9946244cbffef3df6f25913217ccde4d001cfb2b1d9e3536657014d",
		"p-before.png": "792bfb40ff82e7ccf972e6cebbfbe00dcbf703e3cd08f77aab6edd78e23567fd",
		"p-after.png":  "c619b08a9f036b5a284ec2c672b166559c59718a1526067d9708be661d74a4a5",
	} {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		// The alt text chunk after IHDR is the only addition: without it the bytes are the old ones.
		if len(b) < 41 || string(b[37:41]) != "iTXt" || !bytes.HasPrefix(b[41:], []byte(capture.AltKeyword+"\x00")) {
			t.Fatalf("%s has no alt text chunk after IHDR", name)
		}
		b = append(b[:33:33], b[33+12+int(binary.BigEndian.Uint32(b[33:37])):]...)
		if sum := sha256.Sum256(b); hex.EncodeToString(sum[:]) != want {
			t.Errorf("%s changed: sha256 %x, want %s", name, sum, want)
		}
	}
}

func TestCaptureDiffMissingFile(t *testing.T) {
	var stdout, stderr bytes.Buffer
	if code := run([]string{"capture", "diff", "--out", filepath.Join(t.TempDir(), "p"), "--command", "c", "/no/such/before", "/no/such/after"}, &stdout, &stderr); code != 1 || !strings.Contains(stderr.String(), "bushi capture diff:") {
		t.Errorf("exit %d, stderr %q, want 1 and an error", code, stderr.String())
	}
}

func TestUsageListsCapture(t *testing.T) {
	for _, want := range []string{"capture term --out <file.png> -- <command>", "capture term --out <file.png> --file <saved> (--command <text> | --title <text>)", "capture diff --out <prefix> (--command <text> | --title <text>) <before> <after>", "capture check <pr-block.md>"} {
		if !strings.Contains(usage, want) {
			t.Errorf("usage lacks %q", want)
		}
	}
}

func TestEvidenceSkillNamesTheLayoutsCaptureDiffReports(t *testing.T) {
	skills, err := content.Skills(content.DefaultThresholds)
	if err != nil {
		t.Fatal(err)
	}
	var text strings.Builder
	for _, s := range skills {
		if s.Name == "bushi-evidence" {
			for _, f := range s.Files {
				text.WriteString(f.Content)
			}
		}
	}
	for _, layout := range []string{layoutSideBySide, layoutStacked} {
		if !strings.Contains(text.String(), "`"+layout+"`") {
			t.Errorf("bushi-evidence never names the layout %q that bushi capture diff reports", layout)
		}
	}
}

// captured draws a saved-output card and a titled pair in dir and returns the alt text bushi capture printed for
// each file name.
func captured(t *testing.T, dir string) map[string]string {
	t.Helper()
	saved, after := filepath.Join(dir, "saved.txt"), filepath.Join(dir, "after.txt")
	os.WriteFile(saved, []byte("ok\n"), 0o644)
	os.WriteFile(after, []byte("ok\nmore\n"), 0o644)
	alts := map[string]string{}
	var stdout, stderr bytes.Buffer
	if code := run([]string{"capture", "term", "--out", filepath.Join(dir, "status.png"), "--file", saved, "--command", "make status"}, &stdout, &stderr); code != 0 {
		t.Fatalf("capture term: exit %d, %s", code, stderr.String())
	}
	var one captureFile
	json.Unmarshal(stdout.Bytes(), &one)
	alts["status.png"] = one.Alt
	stdout.Reset()
	if code := run([]string{"capture", "diff", "--out", filepath.Join(dir, "answer"), "--title", "Plan a | b", saved, after}, &stdout, &stderr); code != 0 {
		t.Fatalf("capture diff: exit %d, %s", code, stderr.String())
	}
	var pair struct{ Before, After captureFile }
	json.Unmarshal(stdout.Bytes(), &pair)
	alts["answer-before.png"], alts["answer-after.png"] = pair.Before.Alt, pair.After.Alt
	return alts
}

func writeBlock(t *testing.T, dir, statusAlt string, alts map[string]string) string {
	t.Helper()
	esc := func(s string) string { return strings.ReplaceAll(s, "|", "\\|") }
	block := "<!-- evidence:start -->\n### Status\n\n![" + statusAlt + "](./status.png)\n\n### Answer\n\n| Before | After |\n| --- | --- |\n| ![" +
		esc(alts["answer-before.png"]) + "](./answer-before.png) | ![" + esc(alts["answer-after.png"]) + "](./answer-after.png) |\n<!-- evidence:end -->\n"
	path := filepath.Join(dir, "pr-block.md")
	if err := os.WriteFile(path, []byte(block), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestCaptureCheckPassesWhenEveryAltIsTheOnePrinted(t *testing.T) {
	dir := t.TempDir()
	alts := captured(t, dir)
	var stdout, stderr bytes.Buffer
	code := run([]string{"capture", "check", writeBlock(t, dir, alts["status.png"], alts)}, &stdout, &stderr)
	if code != 0 || stderr.Len() != 0 || stdout.String() != "alt text unchanged in 3 images bushi capture drew\n" {
		t.Errorf("exit %d, stdout %q, stderr %q, want 0 and the count of 3 images", code, stdout.String(), stderr.String())
	}
}

func TestCaptureCheckNamesAChangedAlt(t *testing.T) {
	dir := t.TempDir()
	alts := captured(t, dir)
	var stdout, stderr bytes.Buffer
	code := run([]string{"capture", "check", writeBlock(t, dir, "The status after the fix", alts)}, &stdout, &stderr)
	want := "status.png: alt text \"The status after the fix\" is not the one bushi capture printed: \"" + alts["status.png"] + "\"\n"
	if code != 1 || stdout.String() != want || stderr.Len() != 0 {
		t.Errorf("exit %d, stdout %q, stderr %q, want 1 and %q", code, stdout.String(), stderr.String(), want)
	}
}

func TestCaptureCheckSkipsImagesBushiDidNotDraw(t *testing.T) {
	dir := t.TempDir()
	f, err := os.Create(filepath.Join(dir, "screen.png"))
	if err != nil {
		t.Fatal(err)
	}
	png.Encode(f, image.NewRGBA(image.Rect(0, 0, 2, 2)))
	f.Close()
	block := filepath.Join(dir, "pr-block.md")
	os.WriteFile(block, []byte("![After: the settings screen](./screen.png)\n"), 0o644)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"capture", "check", block}, &stdout, &stderr); code != 0 || stdout.String() != "alt text unchanged in 0 images bushi capture drew\n" {
		t.Errorf("exit %d, stdout %q, stderr %q, want 0 and 0 images", code, stdout.String(), stderr.String())
	}
}

func TestCaptureCheckFailsOnAMissingImage(t *testing.T) {
	dir := t.TempDir()
	block := filepath.Join(dir, "pr-block.md")
	os.WriteFile(block, []byte("![After: x](./gone.png)\n"), 0o644)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"capture", "check", block}, &stdout, &stderr); code != 1 || !strings.Contains(stderr.String(), "gone.png") {
		t.Errorf("exit %d, stderr %q, want 1 naming gone.png", code, stderr.String())
	}
}

func TestCaptureCheckReadsAltTextsWithBrackets(t *testing.T) {
	dir := t.TempDir()
	saved := filepath.Join(dir, "saved.txt")
	os.WriteFile(saved, []byte("ok\n"), 0o644)
	var stdout, stderr bytes.Buffer
	if code := run([]string{"capture", "term", "--out", filepath.Join(dir, "title.png"), "--file", saved, "--title", "Plan a | b [x]"}, &stdout, &stderr); code != 0 {
		t.Fatalf("capture term: exit %d, %s", code, stderr.String())
	}
	var got captureFile
	json.Unmarshal(stdout.Bytes(), &got)
	block := filepath.Join(dir, "pr-block.md")
	for alt, want := range map[string]string{
		got.Alt:            "alt text unchanged in 1 image bushi capture drew\n",
		"Plan [y] changed": "title.png: alt text \"Plan [y] changed\" is not the one bushi capture printed: \"" + got.Alt + "\"\n",
	} {
		os.WriteFile(block, []byte("[a link](https://x) !["+alt+"](./title.png)\n"), 0o644)
		stdout.Reset()
		code := run([]string{"capture", "check", block}, &stdout, &stderr)
		if stdout.String() != want || (code == 0) != strings.HasPrefix(want, "alt text unchanged") {
			t.Errorf("alt %q: exit %d, stdout %q, want %q", alt, code, stdout.String(), want)
		}
	}
}
