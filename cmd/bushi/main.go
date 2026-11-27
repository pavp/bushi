package main

import (
	"fmt"
	"io"
	"os"

	"github.com/pavp/bushi/internal/agents/claude"
	"github.com/pavp/bushi/internal/install"
)

// version is set at build time with -ldflags "-X main.version=<tag>".
var version = "dev"

const usage = `Usage: bushi <command>

Commands:
  install [--dry-run]   Install or converge Bushi in the Claude Code config directory
  help                  Show this help
  version               Print the Bushi version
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
	default:
		fmt.Fprintf(stderr, "bushi: unknown command %q\n\n%s", args[0], usage)
		return 2
	}
}

func runInstall(args []string, stdout, stderr io.Writer) int {
	dryRun := false
	for _, a := range args {
		if a != "--dry-run" {
			fmt.Fprintf(stderr, "bushi install: unknown flag %q\n", a)
			return 2
		}
		dryRun = true
	}
	home, _ := os.UserHomeDir()
	root, err := claude.ResolveRoot(os.Getenv, home)
	if err != nil {
		fmt.Fprintf(stderr, "bushi install: %v\n", err)
		return 1
	}
	self, err := os.Executable()
	if err != nil {
		fmt.Fprintf(stderr, "bushi install: %v\n", err)
		return 1
	}
	if err := install.Install(install.Options{Root: root, BushiPath: self, DryRun: dryRun, Out: stdout}); err != nil {
		fmt.Fprintf(stderr, "bushi install: %v\n", err)
		return 1
	}
	return 0
}
