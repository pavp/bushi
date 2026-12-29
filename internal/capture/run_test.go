package capture

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"
)

// runLimited fails the test instead of hanging when the command waits for ever.
func runLimited(t *testing.T, script string) (out []byte, exit int, err error) {
	t.Helper()
	done := make(chan struct{})
	go func() {
		out, exit, err = Run([]string{"sh", "-c", script})
		close(done)
	}()
	select {
	case <-done:
		return out, exit, err
	case <-time.After(10 * time.Second):
		t.Fatalf("%q still waits after 10 s", script)
		return nil, 0, nil
	}
}

func runShell(t *testing.T, script string) (string, int) {
	t.Helper()
	out, exit, err := runLimited(t, script)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Join(texts(Parse(out).Lines), "\n"), exit
}

func TestRunShowsWhatTheCommandPrintsInATerminal(t *testing.T) {
	out, exit := runShell(t, `[ -t 1 ] && [ -t 2 ] && echo terminal; stty size <&1; echo err >&2; exit 3`)
	if want := "terminal\n50 88\nerr"; out != want || exit != 3 {
		t.Errorf("output %q, exit %d, want %q and 3", out, exit, want)
	}
}

func TestRunNeverWaitsForInputOrAPager(t *testing.T) {
	t.Setenv("PAGER", "less")
	t.Setenv("TERM", "dumb")
	out, _ := runShell(t, `[ -t 0 ] && echo input; cat; echo "$PAGER $GIT_PAGER $TERM"`)
	if want := "cat cat xterm-256color"; out != want {
		t.Errorf("output %q, want %q", out, want)
	}
}

func TestRunTurnsOffEveryToolsPager(t *testing.T) {
	for _, name := range []string{"MANPAGER", "BAT_PAGER", "GH_PAGER", "DELTA_PAGER", "AWS_PAGER", "SYSTEMD_PAGER"} {
		t.Setenv(name, "less")
		if out, _ := runShell(t, `echo "$`+name+`"`); out != "cat" {
			t.Errorf("%s = %q, want cat", name, out)
		}
	}
}

func TestRunGivesNoInputThroughTheTerminal(t *testing.T) {
	if out, exit := runShell(t, `read x <&2; read x </dev/tty; echo after; exit 4`); !strings.HasSuffix(out, "after") || exit != 4 {
		t.Errorf("output %q, exit %d, want it to go on after both reads", out, exit)
	}
}

func TestRunStopsACommandThatWaitsForAKey(t *testing.T) {
	out, _, err := runLimited(t, `echo page | { cat; stty -icanon min 1 <&2; read x <&2; }`)
	if err == nil || !strings.Contains(err.Error(), "waits for a key") || out != nil {
		t.Errorf("output %q, error %v, want none and the reason", out, err)
	}
}

func TestRunKeepsPlainLineEnds(t *testing.T) {
	if out, _, _ := runLimited(t, `printf 'a\r\r\nb\n'`); string(out) != "a\nb\n" {
		t.Errorf("output %q, want plain line ends", out)
	}
}

func TestRunLeavesColorsToTheTerminal(t *testing.T) {
	t.Setenv("NO_COLOR", "1")
	for _, name := range []string{"FORCE_COLOR", "CLICOLOR_FORCE"} {
		t.Setenv(name, "")
		os.Unsetenv(name)
	}
	const script = `echo "${NO_COLOR-unset} ${FORCE_COLOR-unset} ${CLICOLOR_FORCE-unset}"`
	if out, _ := runShell(t, script); out != "unset unset unset" {
		t.Errorf("color variables = %q, want none set", out)
	}
	t.Setenv("FORCE_COLOR", "3")
	if out, _ := runShell(t, script); out != "unset 3 unset" {
		t.Errorf("color variables = %q, want the user's own value kept", out)
	}
}

func TestRunKeepsLongOutput(t *testing.T) {
	out, _ := runShell(t, `i=0; while [ $i -lt 3000 ]; do echo "line $i"; i=$((i+1)); done`)
	if lines := strings.Split(out, "\n"); len(lines) != 3000 || lines[2999] != "line 2999" {
		t.Errorf("%d lines, last %q, want 3000 ending in line 2999", len(lines), lines[len(lines)-1])
	}
}

func TestRunDoesNotWaitForWhatTheCommandLeavesRunning(t *testing.T) {
	for _, tc := range []struct {
		name, script, want string
	}{
		{"a silent process", `echo one; sleep 12 & echo two; exit 3`, "one\ntwo"},
		{"one that keeps printing", `(for i in $(seq 120); do echo later 2>/dev/null; sleep 0.1; done) & echo two; exit 3`, "two"},
	} {
		start := time.Now()
		out, exit := runShell(t, tc.script)
		if took := time.Since(start); took > 5*time.Second {
			t.Errorf("%s: it took %v", tc.name, took)
		}
		if got := strings.TrimSpace(strings.ReplaceAll(out, "later", "")); got != tc.want || exit != 3 {
			t.Errorf("%s: output %q, exit %d, want %q and 3", tc.name, out, exit, tc.want)
		}
	}
	if out, _ := runShell(t, `seq 200000`); !strings.HasSuffix(out, "\n200000") || strings.Count(out, "\n") != 199999 {
		t.Errorf("a long output lost lines: %d", strings.Count(out, "\n")+1)
	}
}

func TestRunOverAPipeDoesNotWaitForWhatTheCommandLeavesRunning(t *testing.T) {
	start := time.Now()
	out, err := piped(exec.Command("sh", "-c", `echo one; sleep 12 & echo two`))
	if took := time.Since(start); string(out) != "one\ntwo\n" || err != nil || took > 5*time.Second {
		t.Errorf("output %q, %v, after %v", out, err, took)
	}
	var exit *exec.ExitError
	if _, err := piped(exec.Command("sh", "-c", `sleep 12 & exit 3`)); !errors.As(err, &exit) || exit.ExitCode() != 3 {
		t.Errorf("error %v, want exit 3", err)
	}
}
