package capture

import (
	"os"
	"strings"
	"testing"
)

func runShell(t *testing.T, script string) (string, int) {
	t.Helper()
	out, exit, err := Run([]string{"sh", "-c", script})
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
