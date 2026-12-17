package main

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/pavp/bushi/internal/engram"
)

func stalePlan() engram.Plan {
	return engram.Plan{Server: engram.Server{URL: "http://127.0.0.1:7437"}, Port: "7437", ServerVersion: "3.7.2", CLIVersion: "3.8.0",
		PID: 7552, Executable: "/opt/homebrew/Cellar/engram/3.7.2/bin/engram", Engram: "/opt/homebrew/bin/engram", InstanceID: "abc"}
}

// stubRestart replaces the plan and the restart, so no test reads or signals a real Engram server.
func stubRestart(t *testing.T, p engram.Plan, restartErr error) *int {
	t.Helper()
	prevPlan, prevRestart := planEngramRestart, restartEngram
	restarts := 0
	planEngramRestart = func(context.Context) engram.Plan { return p }
	restartEngram = func(context.Context, engram.Plan) error { restarts++; return restartErr }
	t.Cleanup(func() { planEngramRestart, restartEngram = prevPlan, prevRestart })
	return &restarts
}

func runRestart(args ...string) (int, string, string) {
	var out, errOut bytes.Buffer
	code := run(append([]string{"engram", "restart"}, args...), &out, &errOut)
	return code, out.String(), errOut.String()
}

func TestEngramRestartRestartsAfterConfirmation(t *testing.T) {
	restarts := stubRestart(t, stalePlan(), nil)
	stubTerminal(t, true, "y\n")
	code, out, _ := runRestart()
	if code != 0 || *restarts != 1 || !strings.Contains(out, "would stop the Engram server 3.7.2 (pid 7552") ||
		!strings.Contains(out, "Restart the Engram server? [y/N]") || !strings.Contains(out, "restarted the Engram server: 3.7.2 -> 3.8.0 on port 7437") {
		t.Errorf("exit %d, restarts %d, output:\n%s", code, *restarts, out)
	}
}

func TestEngramRestartChangesNothingWhenDeclined(t *testing.T) {
	restarts := stubRestart(t, stalePlan(), nil)
	stubTerminal(t, true, "n\n")
	if code, out, _ := runRestart(); code != 0 || *restarts != 0 || !strings.Contains(out, "changed nothing") {
		t.Errorf("exit %d, restarts %d, output:\n%s", code, *restarts, out)
	}
}

func TestEngramRestartDryRunOnlyShowsThePlan(t *testing.T) {
	restarts := stubRestart(t, stalePlan(), nil)
	stubTerminal(t, false, "")
	code, out, _ := runRestart("--dry-run")
	if code != 0 || *restarts != 0 || !strings.Contains(out, "ENGRAM_CLOUD_AUTOSYNC=1 /opt/homebrew/bin/engram run -d -p 7437") || !strings.Contains(out, "cannot save memory") {
		t.Errorf("exit %d, restarts %d, output:\n%s", code, *restarts, out)
	}
}

func TestEngramRestartWithoutATerminalNeedsYes(t *testing.T) {
	restarts := stubRestart(t, stalePlan(), nil)
	stubTerminal(t, false, "")
	code, _, errOut := runRestart()
	if code != 2 || *restarts != 0 || !strings.Contains(errOut, "review the plan with --dry-run, then confirm with --yes") {
		t.Errorf("exit %d, restarts %d, stderr:\n%s", code, *restarts, errOut)
	}
	if code, _, _ := runRestart("--yes"); code != 0 || *restarts != 1 {
		t.Errorf("--yes: exit %d, restarts %d", code, *restarts)
	}
}

func TestEngramRestartWithNothingToRestartExitsZero(t *testing.T) {
	restarts := stubRestart(t, engram.Plan{Nothing: "the Engram server already runs 3.8.0, the installed version"}, nil)
	if code, out, _ := runRestart("--yes"); code != 0 || *restarts != 0 || !strings.Contains(out, "already runs 3.8.0") {
		t.Errorf("exit %d, restarts %d, output:\n%s", code, *restarts, out)
	}
}

func TestEngramRestartRefusalPrintsTheManualSteps(t *testing.T) {
	p := stalePlan()
	p.Refusal = "lsof is not on PATH, so the server's process cannot be confirmed"
	restarts := stubRestart(t, p, nil)
	code, _, errOut := runRestart("--yes")
	if code != 1 || *restarts != 0 || !strings.Contains(errOut, "lsof is not on PATH") || !strings.Contains(errOut, "changed nothing") || !strings.Contains(errOut, "kill $(lsof -tiTCP:7437 -sTCP:LISTEN)") {
		t.Errorf("exit %d, restarts %d, stderr:\n%s", code, *restarts, errOut)
	}
}

func TestEngramRestartReportsAFailedRestart(t *testing.T) {
	restarts := stubRestart(t, stalePlan(), errors.New("the new Engram server did not start: start it with X"))
	code, _, errOut := runRestart("--yes")
	if code != 1 || *restarts != 1 || !strings.Contains(errOut, "did not start: start it with X") {
		t.Errorf("exit %d, restarts %d, stderr:\n%s", code, *restarts, errOut)
	}
}

func TestEngramNeedsASubcommand(t *testing.T) {
	var out, errOut bytes.Buffer
	if code := run([]string{"engram"}, &out, &errOut); code != 2 || !strings.Contains(errOut.String(), "engram restart") {
		t.Errorf("exit %d, stderr %q", code, errOut.String())
	}
}
