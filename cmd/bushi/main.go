package main

import (
	"fmt"
	"io"
	"os"
	"slices"

	"github.com/pavp/bushi/internal/agents/claude"
	"github.com/pavp/bushi/internal/install"
)

// version is set at build time with -ldflags "-X main.version=<tag>".
var version = "dev"

const usage = `Usage: bushi <command>

Commands:
  install [--dry-run]           Install or converge Bushi in the Claude Code config directory
  uninstall [--dry-run] --yes   Remove what Bushi installed, restoring overwritten values
  help                          Show this help
  version                       Print the Bushi version
`

func main() {
	os.Exit(run(os.Args[1:], os.Stdout, os.Stderr))
}

func run(args []string, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		fmt.Fprint(stdout, usage)
		return 0
	}
	switch args[0] {
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return 0
	case "version":
		fmt.Fprintf(stdout, "bushi %s\n", version)
		return 0
	case "install":
		return runInstall(args[1:], stdout, stderr)
	case "uninstall":
		return runUninstall(args[1:], stdout, stderr)
	case "hook":
		// Hooks fail open: an event this binary does not know, such as one retired after an upgrade, must never break a session.
		return 0
	default:
		fmt.Fprintf(stderr, "bushi: unknown command %q\n\n%s", args[0], usage)
		return 2
	}
}

func runInstall(args []string, stdout, stderr io.Writer) int {
	flags, ok := parseFlags("install", args, stderr, "--dry-run")
	if !ok {
		return 2
	}
	return runOperation("install", install.Install, flags["--dry-run"], stdout, stderr)
}

func runUninstall(args []string, stdout, stderr io.Writer) int {
	flags, ok := parseFlags("uninstall", args, stderr, "--dry-run", "--yes")
	if !ok {
		return 2
	}
	if !flags["--dry-run"] && !flags["--yes"] {
		fmt.Fprintln(stderr, "bushi uninstall: review the plan with --dry-run, then confirm with --yes")
		return 2
	}
	return runOperation("uninstall", install.Uninstall, flags["--dry-run"], stdout, stderr)
}

func parseFlags(cmd string, args []string, stderr io.Writer, allowed ...string) (map[string]bool, bool) {
	flags := map[string]bool{}
	for _, a := range args {
		if !slices.Contains(allowed, a) {
			fmt.Fprintf(stderr, "bushi %s: unknown flag %q\n", cmd, a)
			return nil, false
		}
		flags[a] = true
	}
	return flags, true
}

func runOperation(cmd string, op func(install.Options) error, dryRun bool, stdout, stderr io.Writer) int {
	home, _ := os.UserHomeDir()
	root, err := claude.ResolveRoot(os.Getenv, home)
	if err == nil {
		var self string
		if self, err = os.Executable(); err == nil {
			err = op(install.Options{Root: root, BushiPath: self, DryRun: dryRun, Out: stdout})
		}
	}
	if err != nil {
		fmt.Fprintf(stderr, "bushi %s: %v\n", cmd, err)
		return 1
	}
	return 0
}
