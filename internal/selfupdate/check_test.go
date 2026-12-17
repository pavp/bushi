package selfupdate

import (
	"bytes"
	"context"
	"net/http"
	"strings"
	"testing"
)

func checkDeps(t *testing.T, version, resolved string, latestStatus int, brewStable string) Deps {
	srv := fakeGitHub(t, "v1.4.0", nil, latestStatus)
	f := &fakeRun{out: map[string]string{"info --json=v2 " + Formula: `{"formulae":[{"versions":{"stable":"` + brewStable + `"}}]}`}}
	return Deps{HTTP: srv.Client(), Run: f.run, LookPath: noBrew, Writable: writable, Repo: srv.URL, Version: version, Resolved: resolved}
}

func TestCheckReportsAnAvailableUpgrade(t *testing.T) {
	r, err := Check(context.Background(), checkDeps(t, "1.3.0", "/home/u/.local/bin/bushi", http.StatusFound, ""))
	var out bytes.Buffer
	code := WriteCheck(&out, r, err)
	if code != ExitOK || !strings.Contains(out.String(), "bushi 1.3.0 (release download at /home/u/.local/bin/bushi)") || !strings.Contains(out.String(), "1.4.0 is available: run bushi upgrade") {
		t.Errorf("exit %d, output:\n%s", code, out.String())
	}
}

func TestWriteCheckReportsANewerEngramAndKeepsTheExitCode(t *testing.T) {
	r, err := Check(context.Background(), checkDeps(t, "1.4.0", "/home/u/.local/bin/bushi", http.StatusFound, ""))
	r.Engram = &EngramUpdate{From: "3.8.0", To: "3.9.0"}
	var out bytes.Buffer
	if code := WriteCheck(&out, r, err); code != ExitOK || !strings.Contains(out.String(), "bushi 1.4.0 is the latest release") || !strings.Contains(out.String(), "engram 3.9.0 is available (installed 3.8.0): run bushi upgrade") {
		t.Errorf("exit %d, output:\n%s", code, out.String())
	}
}

func TestCheckReportsUpToDate(t *testing.T) {
	r, err := Check(context.Background(), checkDeps(t, "1.4.0", "/home/u/.local/bin/bushi", http.StatusFound, ""))
	var out bytes.Buffer
	if code := WriteCheck(&out, r, err); code != ExitOK || !strings.Contains(out.String(), "bushi 1.4.0 is the latest release") {
		t.Errorf("exit %d, output:\n%s", code, out.String())
	}
}

func TestCheckIsUnknownOfflineAndChangesNothing(t *testing.T) {
	r, err := Check(context.Background(), checkDeps(t, "1.3.0", "/home/u/.local/bin/bushi", http.StatusTooManyRequests, ""))
	var out bytes.Buffer
	code := WriteCheck(&out, r, err)
	if code != ExitUnknown || !strings.Contains(out.String(), "could not verify the latest release") || !strings.Contains(out.String(), "nothing changed") {
		t.Errorf("exit %d, output:\n%s", code, out.String())
	}
	if ExitUnknown == ExitOK || ExitUnknown == ExitFailed {
		t.Error("unknown shares an exit code with another outcome")
	}
}

func TestCheckSaysWhenBrewLagsTheRelease(t *testing.T) {
	d := checkDeps(t, "1.3.0", "/opt/homebrew/Cellar/bushi/1.3.0/bin/bushi", http.StatusFound, "1.3.0")
	d.LookPath = func(string) (string, error) { return "/opt/homebrew/bin/brew", nil }
	r, err := Check(context.Background(), d)
	var out bytes.Buffer
	WriteCheck(&out, r, err)
	if !strings.Contains(out.String(), "brew offers 1.3.0") {
		t.Errorf("output:\n%s", out.String())
	}
}

func TestCheckReportsManualApartFromFailed(t *testing.T) {
	r, err := Check(context.Background(), checkDeps(t, "dev", "/home/u/go/bin/bushi", http.StatusFound, ""))
	var out bytes.Buffer
	WriteCheck(&out, r, err)
	if !strings.Contains(out.String(), "bushi upgrade cannot replace this bushi: this is a development build") || !strings.Contains(out.String(), "run: brew install "+Formula) {
		t.Errorf("output:\n%s", out.String())
	}
}

func TestCheckReportsManualEvenWhenOffline(t *testing.T) {
	r, err := Check(context.Background(), checkDeps(t, "dev", "/home/u/go/bin/bushi", http.StatusTooManyRequests, ""))
	var out bytes.Buffer
	if code := WriteCheck(&out, r, err); code != ExitUnknown || !strings.Contains(out.String(), "development build") {
		t.Errorf("exit %d, output:\n%s", code, out.String())
	}
}

func TestDryRunListsTheStepsWithoutDoingThem(t *testing.T) {
	r, err := Check(context.Background(), checkDeps(t, "1.3.0", "/home/u/.local/bin/bushi", http.StatusFound, ""))
	var out bytes.Buffer
	code := WriteDryRun(&out, r, err, []string{"/home/u/.claude", "/home/u/.claude-work"}, nil)
	want := []string{"would replace bushi 1.3.0 with 1.4.0 from the release download", "would converge /home/u/.claude", "would converge /home/u/.claude-work", "nothing changed"}
	for _, w := range want {
		if !strings.Contains(out.String(), w) {
			t.Errorf("missing %q in:\n%s", w, out.String())
		}
	}
	if code != ExitOK {
		t.Errorf("exit %d", code)
	}
}

func TestDryRunNamesTheInstallsOfAnotherBushiItWouldSkip(t *testing.T) {
	r, err := Check(context.Background(), checkDeps(t, "1.3.0", "/home/u/.local/bin/bushi", http.StatusFound, ""))
	var out bytes.Buffer
	WriteDryRun(&out, r, err, []string{"/home/u/.claude"}, []Skipped{{Dir: "/home/u/.claude-dev", Binary: "/home/u/dev/bushi"}})
	if !strings.Contains(out.String(), "would converge /home/u/.claude\n") || !strings.Contains(out.String(), "would skip /home/u/.claude-dev: hooks run /home/u/dev/bushi\n") || strings.Contains(out.String(), "would converge /home/u/.claude-dev") {
		t.Errorf("output:\n%s", out.String())
	}
}

func TestCheckSaysWhenTheRunningReleaseIsNewerThanTheLatest(t *testing.T) {
	r, err := Check(context.Background(), checkDeps(t, "1.5.0", "/home/u/.local/bin/bushi", http.StatusFound, ""))
	var out bytes.Buffer
	if code := WriteCheck(&out, r, err); code != ExitOK || !strings.Contains(out.String(), "bushi 1.5.0 is newer than the latest release 1.4.0") || strings.Contains(out.String(), "is the latest release") {
		t.Errorf("exit %d, output:\n%s", code, out.String())
	}
	out.Reset()
	WriteDryRun(&out, r, err, nil, nil)
	if !strings.Contains(out.String(), "bushi 1.5.0 is newer than the latest release 1.4.0; would not replace it") {
		t.Errorf("dry run output:\n%s", out.String())
	}
}

func TestCheckTellsAManualInstallToUpgradeByHand(t *testing.T) {
	d := checkDeps(t, "1.3.0", "/usr/local/bin/bushi", http.StatusFound, "")
	d.Writable = func(string) bool { return false }
	r, err := Check(context.Background(), d)
	var out bytes.Buffer
	WriteCheck(&out, r, err)
	if !strings.Contains(out.String(), "1.4.0 is available; upgrade by hand with the command above") || strings.Contains(out.String(), "run bushi upgrade") {
		t.Errorf("output:\n%s", out.String())
	}
}

func TestCheckPrintsTheUnknownReasonOnce(t *testing.T) {
	r, err := Check(context.Background(), checkDeps(t, "1.3.0", "/home/u/.local/bin/bushi", http.StatusTooManyRequests, ""))
	var out bytes.Buffer
	WriteCheck(&out, r, err)
	if n := strings.Count(out.String(), "could not verify the latest release"); n != 1 || !strings.Contains(out.String(), "429 Too Many Requests; nothing changed") {
		t.Errorf("%d times, output:\n%s", n, out.String())
	}
}

func TestCheckAndDryRunExitManualOnAnInstallBushiCannotReplace(t *testing.T) {
	for _, version := range []string{"dev", "0.1.0-dirty", ""} {
		d := checkDeps(t, version, "/home/u/go/bin/bushi", http.StatusFound, "")
		r, err := Check(context.Background(), d)
		if code := WriteCheck(&bytes.Buffer{}, r, err); code != ExitManual {
			t.Errorf("%q --check exit %d, want %d", version, code, ExitManual)
		}
		if code := WriteDryRun(&bytes.Buffer{}, r, err, nil, nil); code != ExitManual {
			t.Errorf("%q --dry-run exit %d, want %d", version, code, ExitManual)
		}
		if o := Apply(context.Background(), d, &bytes.Buffer{}); o.Code != ExitManual {
			t.Errorf("%q upgrade exit %d, want %d", version, o.Code, ExitManual)
		}
	}
}

func TestCheckAndDryRunExitOKOnAReplaceableInstall(t *testing.T) {
	for _, version := range []string{"1.3.0", "1.4.0", "1.5.0"} {
		r, err := Check(context.Background(), checkDeps(t, version, "/home/u/.local/bin/bushi", http.StatusFound, ""))
		if code := WriteCheck(&bytes.Buffer{}, r, err); code != ExitOK {
			t.Errorf("%s --check exit %d, want 0", version, code)
		}
		if code := WriteDryRun(&bytes.Buffer{}, r, err, nil, nil); code != ExitOK {
			t.Errorf("%s --dry-run exit %d, want 0", version, code)
		}
	}
}
