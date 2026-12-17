package engram

import (
	"context"
	"fmt"
	"net/url"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Plan is what bushi engram restart would stop and start, or why it changes nothing.
type Plan struct {
	Server                    Server
	Port                      string
	ServerVersion, CLIVersion string
	PID                       int
	Executable                string
	// Nothing says why there is nothing to restart; Refusal why a restart is not safe. Either means no change.
	Nothing, Refusal string
}

const probeTimeout = 5 * time.Second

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
	p.CLIVersion = cli.Version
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
			return strings.TrimPrefix(line, "n")
		}
	}
	return ""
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
