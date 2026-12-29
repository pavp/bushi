package main

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func captureOK(t *testing.T, args ...string) string {
	t.Helper()
	var stdout, stderr bytes.Buffer
	if code := run(append([]string{"capture"}, args...), &stdout, &stderr); code != 0 {
		t.Fatalf("capture %q: exit %d, stderr %q", args, code, stderr.String())
	}
	return stdout.String()
}

func TestCaptureRunSavesColorsAndExitCode(t *testing.T) {
	dir := t.TempDir()
	saved, live, drawn := filepath.Join(dir, "saved"), filepath.Join(dir, "live.png"), filepath.Join(dir, "drawn.png")
	script := []string{"sh", "-c", `[ -t 1 ] && printf '\033[31mno\033[0m\n'; exit 3`}
	out := captureOK(t, append([]string{"run", "--out", saved, "--"}, script...)...)
	if want := `{"file":"` + saved + `","lines":1,"exit":3}` + "\n"; out != want {
		t.Errorf("stdout = %q, want %q", out, want)
	}
	b, err := os.ReadFile(saved)
	if err != nil || !strings.HasPrefix(string(b), "\x1b[31mno\x1b[0m\n") {
		t.Fatalf("saved %q, %v, want the colored output with plain line ends", b, err)
	}
	captureOK(t, append([]string{"term", "--out", live, "--"}, script...)...)
	captureOK(t, "term", "--out", drawn, "--file", saved, "--command", strings.Join(script, " "))
	a, _ := os.ReadFile(live)
	d, _ := os.ReadFile(drawn)
	if len(a) == 0 || !bytes.Equal(a, d) {
		t.Errorf("the image drawn from the saved output differs from the one of the live run")
	}
}

func TestCaptureDiffShowsEachSidesExitCode(t *testing.T) {
	dir := t.TempDir()
	before, after, plain := filepath.Join(dir, "b"), filepath.Join(dir, "a"), filepath.Join(dir, "plain")
	captureOK(t, "run", "--out", before, "--", "sh", "-c", "echo same; exit 1")
	captureOK(t, "run", "--out", after, "--", "echo", "same")
	os.WriteFile(plain, []byte("same\n"), 0o644)
	image := func(prefix, b, a, side string) []byte {
		out := captureOK(t, "diff", "--out", filepath.Join(dir, prefix), "--command", "x", b, a)
		if !strings.Contains(out, `"changed":{"before":0,"after":0}`) {
			t.Errorf("%s: %s, want no changed lines", prefix, out)
		}
		png, _ := os.ReadFile(filepath.Join(dir, prefix+"-"+side+".png"))
		return png
	}
	failed, passed, unknown := image("p", before, after, "before"), image("p", before, after, "after"), image("q", plain, plain, "after")
	if bytes.Equal(failed[100:], passed[100:]) || bytes.Equal(passed[100:], unknown[100:]) {
		t.Errorf("the pair does not show exit 1, exit 0 and no code apart")
	}
}

func TestCaptureRunFailures(t *testing.T) {
	saved := filepath.Join(t.TempDir(), "saved")
	for name, tc := range map[string]struct {
		args []string
		code int
	}{
		"no command":      {[]string{"run", "--out", saved}, 2},
		"no out":          {[]string{"run", "--", "echo"}, 2},
		"with a title":    {[]string{"run", "--out", saved, "--title", "x", "--", "echo"}, 2},
		"unknown command": {[]string{"run", "--out", saved, "--", "bushi-no-such-command"}, 1},
	} {
		var stdout, stderr bytes.Buffer
		if code := run(append([]string{"capture"}, tc.args...), &stdout, &stderr); code != tc.code || stderr.Len() == 0 || stdout.Len() != 0 {
			t.Errorf("%s: exit %d, stdout %q, stderr %q, want exit %d and a reason", name, code, stdout.String(), stderr.String(), tc.code)
		}
	}
	if _, err := os.Stat(saved); err == nil {
		t.Errorf("a refused run left a saved file")
	}
}
