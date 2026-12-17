package engram

import (
	"context"
	"fmt"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Plan is what bushi engram restart would stop and start, or why it changes nothing.
type Plan struct {
	Server                    Server
	Port                      string
	ServerVersion, CLIVersion string
	PID                       int
	Executable                string
	// Engram is the installed engram that starts the new server; InstanceID the data directory both share.
	Engram, InstanceID string
	// Nothing says why there is nothing to restart; Refusal why a restart is not safe. Either means no change.
	Nothing, Refusal string
}

const probeTimeout = 5 * time.Second

var stopWait, startWait, pollEvery = 10 * time.Second, 10 * time.Second, 200 * time.Millisecond

// startTimeout covers engram run -d waiting for its child's readiness; the child runs in its own
// session, so a timeout that kills run's process group never reaches the new server.
const startTimeout = 30 * time.Second

// Terminate asks pid to shut down; Engram's server drains for up to 5 seconds on SIGTERM.
func Terminate(pid int) error { return syscall.Kill(pid, syscall.SIGTERM) }

type health struct {
	Service    string `json:"service"`
	Version    string `json:"version"`
	InstanceID string `json:"instance_id"`
}

func (s Server) health(ctx context.Context) (health, error) {
	ctx, cancel := context.WithTimeout(ctx, responseBudget)
	defer cancel()
	var h health
	err := s.get(ctx, s.client(), "/health", &h)
	h.Version = strings.TrimPrefix(strings.TrimSpace(h.Version), "v")
	return h, err
}

// PlanRestart checks, without changing anything, whether the running server can be restarted safely:
// it must be this data directory's Engram server on a local port, with one listener the user owns
// whose executable is engram. Engram itself never stops a server it did not start, so every doubt
// is a refusal rather than a guess.
func PlanRestart(ctx context.Context, d Deps, getenv func(string) string, uid int) Plan {
	var p Plan
	if d.Server != nil {
		p.Server = *d.Server
	}
	for _, v := range []string{"ENGRAM_SOCKET", "ENGRAM_URL"} {
		if strings.TrimSpace(getenv(v)) != "" {
			p.Refusal = v + " points Engram at a server the Engram plugin treats as external; restart it with the tool that started it"
			return p
		}
	}
	u, err := url.Parse(p.Server.URL)
	if d.Server == nil || err != nil || u.Port() == "" {
		p.Refusal = "the Engram server address is unknown"
		return p
	}
	p.Port = u.Port()
	cli := Detect(ctx, d.Run, d.LookPath)
	if cli.Status != Current && cli.Status != BelowFloor {
		p.Refusal = "could not read the installed engram version"
		return p
	}
	p.CLIVersion, p.Engram = cli.Version, cli.Path
	h, err := p.Server.health(ctx)
	if err != nil {
		p.Nothing = "no Engram server answered at " + p.Server.URL + "; the next Claude Code session starts one"
		return p
	}
	p.ServerVersion = h.Version
	switch {
	case h.Service != "engram":
		p.Refusal = "the server at " + p.Server.URL + " is not an Engram server"
		return p
	case h.Version == cli.Version:
		p.Nothing = "the Engram server already runs " + h.Version + ", the installed version"
		return p
	}
	res, err := d.Run(ctx, []string{cli.Path, "instance-id"}, probeTimeout)
	if err != nil {
		p.Refusal = fmt.Sprintf("could not read the engram instance id (%v)", err)
		return p
	}
	if id := strings.TrimSpace(string(res.Stdout)); id == "" || id != h.InstanceID {
		p.Refusal = "the server at " + p.Server.URL + " serves another data directory than this engram"
		return p
	}
	p.InstanceID = h.InstanceID
	lsof, err := d.LookPath("lsof")
	if err != nil {
		p.Refusal = "lsof is not on PATH, so the server's process cannot be confirmed"
		return p
	}
	res, err = d.Run(ctx, []string{lsof, "-nP", "-iTCP:" + p.Port, "-sTCP:LISTEN", "-Fpu"}, probeTimeout)
	procs := lsofFields(string(res.Stdout))
	if err != nil || len(procs) != 1 {
		p.Refusal = fmt.Sprintf("expected one listener on port %s, found %d", p.Port, len(procs))
		return p
	}
	p.PID = procs[0].pid
	if procs[0].uid != uid {
		p.Refusal = fmt.Sprintf("the listener on port %s (pid %d) is owned by another user", p.Port, p.PID)
		return p
	}
	p.Executable = executable(ctx, d, lsof, p.PID)
	switch {
	case p.Executable == "":
		p.Refusal = fmt.Sprintf("could not read the executable of pid %d", p.PID)
	case filepath.Base(p.Executable) != "engram":
		p.Refusal = fmt.Sprintf("pid %d runs %s, not engram", p.PID, p.Executable)
	}
	return p
}

// executable is the program file pid runs, the first txt entry lsof lists for it; it stays the file the
// process started from even after brew removed it, so only its base name is compared.
func executable(ctx context.Context, d Deps, lsof string, pid int) string {
	res, err := d.Run(ctx, []string{lsof, "-nP", "-p", strconv.Itoa(pid), "-a", "-d", "txt", "-Fn"}, probeTimeout)
	if err != nil {
		return ""
	}
	for _, line := range strings.Split(string(res.Stdout), "\n") {
		if strings.HasPrefix(line, "n") {
			// On Linux an upgrade that removed the running binary leaves lsof naming it "<path> (deleted)".
			return strings.TrimSuffix(strings.TrimPrefix(line, "n"), " (deleted)")
		}
	}
	return ""
}

// Restart stops the planned server with signal (SIGTERM, never a kill) and starts the installed engram on
// its port. It counts as done once health shows the installed version for the same data directory,
// whoever started that server: a session's Engram hook may win the port first.
func Restart(ctx context.Context, d Deps, p Plan, signal func(pid int) error) error {
	if p.Nothing != "" || p.Refusal != "" || p.PID == 0 {
		return fmt.Errorf("nothing to restart: %s%s", p.Nothing, p.Refusal)
	}
	lsof, err := d.LookPath("lsof")
	if err != nil {
		return fmt.Errorf("lsof is not on PATH; changed nothing")
	}
	listeners := func() []listener {
		res, err := d.Run(ctx, []string{lsof, "-nP", "-iTCP:" + p.Port, "-sTCP:LISTEN", "-Fpu"}, probeTimeout)
		if err != nil && len(res.Stdout) == 0 {
			return nil
		}
		return lsofFields(string(res.Stdout))
	}
	// The plan may be minutes old: a PID reused since then must not be signalled.
	if procs := listeners(); len(procs) != 1 || procs[0].pid != p.PID || executable(ctx, d, lsof, p.PID) != p.Executable {
		return fmt.Errorf("the listener on port %s changed since the plan; changed nothing", p.Port)
	}
	if err := signal(p.PID); err != nil {
		return fmt.Errorf("could not stop pid %d (%v); changed nothing", p.PID, err)
	}
	// A health error alone is not a stop: a draining or hung server can miss a health call and still hold the port.
	if !p.waitFor(ctx, stopWait, func(h health, err error) bool { return p.current(h) || err != nil && len(listeners()) == 0 }) {
		return fmt.Errorf("the Engram server (pid %d) did not stop within %s; it still runs %s", p.PID, stopWait, p.ServerVersion)
	}
	if p.answers(ctx) {
		return nil
	}
	start := p.StartCommand()
	_, startErr := d.Run(ctx, start, startTimeout)
	if p.waitFor(ctx, startWait, func(h health, err error) bool { return err == nil && p.current(h) }) {
		return nil
	}
	why := ""
	if startErr != nil {
		why = fmt.Sprintf(" (%v)", startErr)
	}
	return fmt.Errorf("the new Engram server did not start%s: start it with %s; until a server runs, open sessions cannot save memory",
		why, strings.Join(start[1:], " "))
}

// Describe says what a restart of p would do, for a dry run or a confirmation.
func (p Plan) Describe() string {
	return fmt.Sprintf("would stop the Engram server %s (pid %d, %s) on port %s with SIGTERM and start engram %s with %s\nopen Claude Code sessions cannot save memory until the new server answers, usually a few seconds\n",
		p.ServerVersion, p.PID, p.Executable, p.Port, p.CLIVersion, strings.Join(p.StartCommand()[1:], " "))
}

// StartCommand starts the installed engram as a daemon on the plan's port, with cloud autosync as the
// Engram plugin starts its server.
func (p Plan) StartCommand() []string {
	return []string{"/usr/bin/env", "ENGRAM_CLOUD_AUTOSYNC=1", p.Engram, "run", "-d", "-p", p.Port}
}

func (p Plan) current(h health) bool {
	return h.Service == "engram" && h.Version == p.CLIVersion && h.InstanceID == p.InstanceID
}

func (p Plan) answers(ctx context.Context) bool {
	h, err := p.Server.health(ctx)
	return err == nil && p.current(h)
}

func (p Plan) waitFor(ctx context.Context, limit time.Duration, done func(health, error) bool) bool {
	deadline := time.Now().Add(limit)
	for {
		if done(p.Server.health(ctx)) {
			return true
		}
		if !time.Now().Before(deadline) {
			return false
		}
		select {
		case <-ctx.Done():
			return false
		case <-time.After(pollEvery):
		}
	}
}

type listener struct{ pid, uid int }

// lsofFields reads lsof -F output: a p line starts a process, its u line names the owner.
func lsofFields(out string) []listener {
	var ls []listener
	for _, line := range strings.Split(out, "\n") {
		if line == "" {
			continue
		}
		n, err := strconv.Atoi(line[1:])
		switch {
		case line[0] == 'p' && err == nil:
			ls = append(ls, listener{pid: n, uid: -1})
		case line[0] == 'u' && err == nil && len(ls) > 0:
			ls[len(ls)-1].uid = n
		}
	}
	return ls
}
