package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"

	"github.com/pavp/bushi/internal/engram"
)

// planEngramRestart and restartEngram are replaced in tests, which must not read or signal a real Engram server.
var planEngramRestart = func(ctx context.Context) engram.Plan {
	home, _ := os.UserHomeDir()
	return engram.PlanRestart(ctx, engramDeps(home), os.Getenv, os.Getuid())
}

var restartEngram = func(ctx context.Context, p engram.Plan) error {
	home, _ := os.UserHomeDir()
	return engram.Restart(ctx, engramDeps(home), p, engram.Terminate)
}

func runEngram(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 || args[0] != "restart" {
		fmt.Fprintln(stderr, "bushi engram: usage: bushi engram restart [--dry-run] [--yes]")
		return 2
	}
	flags, ok := parseFlags("engram restart", args[1:], stderr, "--dry-run", "--yes")
	if !ok {
		return 2
	}
	ctx := context.Background()
	p := planEngramRestart(ctx)
	switch {
	case p.Nothing != "":
		fmt.Fprintln(stdout, p.Nothing+"; nothing to restart")
		return 0
	case p.Refusal != "":
		fmt.Fprintf(stderr, "bushi engram restart: %s; changed nothing\nto restart it by hand: %s\n", p.Refusal, engram.ManualSteps(p.Server))
		return 1
	}
	fmt.Fprint(stdout, p.Describe())
	if flags["--dry-run"] {
		return 0
	}
	if !flags["--yes"] {
		if !stdinIsTerminal() {
			fmt.Fprintln(stderr, "bushi engram restart: no terminal to ask on; review the plan with --dry-run, then confirm with --yes")
			return 2
		}
		yes, err := confirmTo(stdin, stdout, "Restart the Engram server?")
		if err != nil || !yes {
			fmt.Fprintln(stdout, "changed nothing")
			return 0
		}
	}
	if err := restartEngram(ctx, p); err != nil {
		fmt.Fprintf(stderr, "bushi engram restart: %v\n", err)
		return 1
	}
	fmt.Fprintf(stdout, "restarted the Engram server: %s -> %s on port %s\n", p.ServerVersion, p.CLIVersion, strings.TrimSpace(p.Port))
	return 0
}
